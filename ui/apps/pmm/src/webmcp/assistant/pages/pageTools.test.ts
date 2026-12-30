import { createPage, getPage, updatePage } from 'api/assistant';
import { getMetricsDatasourceUid, queryInstant, queryRange } from 'api/metrics';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { PageContent } from './pageContent';
import { createPageTools, type PageToolsContext } from './pageTools';
import { CONTENT, failure, PAGE, pageWith } from './testPage';

vi.mock('api/assistant');
vi.mock('api/metrics');

const create = vi.mocked(createPage);
const update = vi.mocked(updatePage);

const context = {
  getOpenPageId: vi.fn<() => string | undefined>(),
  getConversationId: () => 'c1',
  openPath: vi.fn(),
  storePage: vi.fn(),
  storeBlock: vi.fn(),
  onEdited: vi.fn(),
} satisfies PageToolsContext;

const [createTool, editTool] = createPageTools(context);
const run = (tool: typeof createTool, input: object) =>
  tool.execute(input, { signal: new AbortController().signal });
const createWith = (blocks: object[], input: object = {}) =>
  run(createTool, { title: 'Overview', blocks, ...input });
const edit = (input: object) => run(editTool, { version: 'p1-3', ...input });

const contentOf = (json?: string) => JSON.parse(json ?? '') as PageContent;
const created = () => contentOf(create.mock.lastCall?.[0].content);
const updated = () => contentOf(update.mock.lastCall?.[0].content);
const ids = ({ blocks }: PageContent) => blocks.map(({ id }) => id);

const UP = { type: 'stat', title: 'Uptime', query: 'up' };
const EMPTY = { type: 'stat', title: 'Gone', query: 'empty' };

beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(getMetricsDatasourceUid).mockResolvedValue('uid1');
  vi.mocked(queryRange).mockResolvedValue([]);
  vi.mocked(queryInstant).mockImplementation(async (_, expr) =>
    expr.includes('empty') ? [] : [{ labels: {}, value: 42 }]
  );
  context.getOpenPageId.mockReturnValue('p1');
  vi.mocked(getPage).mockResolvedValue(PAGE);
  create.mockImplementation(async ({ title, content }) => ({
    ...PAGE,
    title,
    content,
    revision: 1,
  }));
  update.mockImplementation(async ({ title, content, revision }) => ({
    ...PAGE,
    title: title ?? PAGE.title,
    content: content ?? PAGE.content,
    revision: revision + 1,
  }));
});

describe('pmm_ui_create_page', () => {
  it('saves a page with the blocks that work, opens it, and tells the model about each', async () => {
    const result = await createWith(
      [
        { type: 'text', text: 'All good.' },
        { ...UP, width: 'half', period_from: null },
        EMPTY,
      ],
      { range: '6h' }
    );

    expect(create).toHaveBeenCalledWith({
      title: 'Overview',
      content: expect.any(String),
      conversationId: 'c1',
    });
    expect(created()).toEqual({
      range: '6h',
      blocks: [
        {
          id: 'b1',
          type: 'text',
          text: 'All good.',
          written_at: expect.any(String),
        },
        { ...UP, id: 'b2', width: 'half' },
      ],
    });
    expect(context.openPath).toHaveBeenCalledWith('/assistant/pages/p1');
    expect(result).toMatchObject({
      page_id: 'p1',
      title: 'Overview',
      range: '6h',
      blocks: [
        { id: 'b1', type: 'text' },
        { id: 'b2', title: 'Uptime', shows: ['Value at the end: 42'] },
      ],
      left_out: [
        { type: 'stat', title: 'Gone', reason: expect.stringContaining('no') },
      ],
    });
  });

  it('keeps the data that it read for the page, over the range of the page', async () => {
    await createWith([UP], { range: '24h' });

    const [item, range, snapshot] = context.storeBlock.mock.calls[0];
    expect(item).toMatchObject({ id: 'b1', title: 'Uptime' });
    expect(range).toBe('24h');
    expect(Date.parse(snapshot.to) - Date.parse(snapshot.from)).toBe(86400000);
  });

  it('looks the data source up once for all blocks', async () => {
    await createWith([UP, UP, UP]);

    expect(getMetricsDatasourceUid).toHaveBeenCalledOnce();
  });

  it('lets a block follow the page unless it asks for another period', async () => {
    await createWith(
      [
        { ...UP, period_from: 'now-60m', period_to: 'now' },
        { ...UP, period_from: 'now-7d' },
      ],
      { range: '1h' }
    );

    expect(created().blocks).toEqual([
      { ...UP, id: 'b1' },
      { ...UP, id: 'b2', period_from: 'now-7d' },
    ]);
  });

  it('saves nothing when no block works, also with a text', async () => {
    await expect(
      createWith([{ type: 'text', text: 'All good.' }, EMPTY])
    ).rejects.toThrow(/^nothing was saved: Gone: /);

    expect(create).not.toHaveBeenCalled();
    expect(context.openPath).not.toHaveBeenCalled();
  });

  it('gives an example to a model that garbled a text', async () => {
    await expect(
      createWith([{ type: 'text', text_text: 'All good.' }])
    ).rejects.toThrow(
      new Error(
        'nothing was saved: text: text must have 1 to 4000 characters. Send the whole block, like this one: {"type":"text","text":"**Nothing is exhausted.** It runs 3 threads."}'
      )
    );
  });

  it('leaves out what does not fit on a page, and a block that it does not know', async () => {
    const { left_out: leftOut } = await createWith([
      { type: 'pie', title: 'Pie' },
      ...Array.from({ length: 12 }, () => UP),
    ]);

    expect(created().blocks).toHaveLength(11);
    expect(leftOut.map(({ reason }) => reason)).toEqual([
      'type must be one of text, timeseries, stat, bars, top_queries, query, problems',
      'a page has at most 12 blocks',
    ]);
  });

  it('says what is wrong with the input', async () => {
    await expect(run(createTool, { blocks: [UP] })).rejects.toThrow(/^title: /);
    await expect(createWith([UP], { range: '2h' })).rejects.toThrow(/^range: /);
  });

  it('tells the model why PMM Server refused the page', async () => {
    create.mockRejectedValue(failure(400, 'You have 100 pages.'));

    await expect(createWith([UP])).rejects.toThrow(
      'nothing was saved: You have 100 pages.'
    );
  });
});

describe('pmm_ui_edit_page', () => {
  it('replaces a block in place, adds one after another, and removes one', async () => {
    const result = await edit({
      put: [
        { block: { ...UP, id: 'b2', title: 'Uptime of db1' } },
        { block: UP, after: 'b1' },
      ],
      remove: ['b3'],
    });

    expect(update).toHaveBeenCalledWith({
      pageId: 'p1',
      revision: 3,
      title: undefined,
      content: expect.any(String),
      conversationId: 'c1',
    });
    expect(updated().blocks).toEqual([
      CONTENT.blocks[0],
      { ...UP, id: 'b4' },
      // Keeps its width.
      { ...UP, id: 'b2', title: 'Uptime of db1', width: 'half' },
    ]);
    expect(result).toMatchObject({ page_id: 'p1', version: 'p1-4' });
    expect(result.blocks.map(({ id }) => id)).toEqual(['b1', 'b4', 'b2']);
    expect(context.onEdited).toHaveBeenCalledWith(
      PAGE,
      expect.objectContaining({ revision: 4 })
    );
  });

  it('changes the title and the range alone', async () => {
    await edit({ title: 'New', range: '7d' });

    expect(update).toHaveBeenCalledWith(
      expect.objectContaining({ title: 'New' })
    );
    expect(updated()).toEqual({ ...CONTENT, range: '7d' });
  });

  it('makes a block of its own from an ID that the page does not have', async () => {
    await edit({
      put: [
        { block: { ...UP, id: 'new-one' } },
        { block: UP, after: 'new-one' },
      ],
    });

    expect(ids(updated())).toEqual(['b1', 'b2', 'b3', 'new-one', 'b4']);
  });

  it('writes the time on a new text', async () => {
    await edit({
      put: [{ block: { type: 'text', id: 'b1', text: 'Fixed.' } }],
    });

    const [text] = updated().blocks;
    expect(text).toMatchObject({ id: 'b1', text: 'Fixed.' });
    expect(text.written_at).not.toBe(CONTENT.blocks[0].written_at);
  });

  it.each([
    [{ remove: ['b9'] }, 'remove: the page has no block b9'],
    [{ put: [{ block: UP, after: 'b9' }] }, 'after: the page has no block b9'],
    [
      { put: [{ block: { ...UP, id: 'B 1' } }] },
      "id: 'B 1' is not 1 to 32 characters of a-z, 0-9, _ and -",
    ],
    [
      { put: ['b2', 'b2'].map((id) => ({ block: { ...UP, id } })) },
      'id: b2 is there twice',
    ],
  ])('changes nothing when an ID is wrong: %j', async (input, reason) => {
    await expect(edit({ title: 'New', ...input } as object)).rejects.toThrow(
      `nothing was changed: ${reason}`
    );

    expect(queryInstant).not.toHaveBeenCalled();
    expect(update).not.toHaveBeenCalled();
  });

  it('refuses a block without data, and applies the rest', async () => {
    const { left_out: leftOut } = await edit({
      put: [{ block: { ...EMPTY, id: 'b2' } }],
      remove: ['b3'],
    });

    expect(updated().blocks).toEqual(CONTENT.blocks.slice(0, 2));
    expect(leftOut).toMatchObject([{ title: 'Gone' }]);
  });

  it('saves nothing when all it was asked for has no data', async () => {
    await expect(edit({ put: [{ block: EMPTY }] })).rejects.toThrow(
      /^nothing was changed: Gone: /
    );

    expect(update).not.toHaveBeenCalled();
  });

  it('adds no more blocks than a page can have, counting those that go', async () => {
    const blocks = Array.from({ length: 12 }, (_, i) => ({
      ...UP,
      id: `b${i + 1}`,
    }));
    vi.mocked(getPage).mockResolvedValue(pageWith({ blocks }));

    const { left_out: leftOut } = await edit({
      put: [{ block: UP }, { block: UP }],
      remove: ['b1'],
    });

    expect(updated().blocks).toHaveLength(12);
    expect(leftOut).toEqual([
      {
        type: 'stat',
        title: 'Uptime',
        reason:
          'the page has 12 blocks, the most it can have; replace or remove one',
      },
    ]);
  });

  it('reads the page again when it changed in the meantime, and says so', async () => {
    const changed = { ...PAGE, revision: 4 };
    vi.mocked(getPage)
      .mockResolvedValueOnce(PAGE)
      .mockResolvedValueOnce(changed);
    update.mockRejectedValue(failure(409));

    await expect(edit({ title: 'New' })).rejects.toThrow(
      /^nothing was changed: the open page is another one, or it changed since you read it\. /
    );

    expect(context.storePage).toHaveBeenCalledWith(changed);
    expect(context.onEdited).not.toHaveBeenCalled();
  });

  it.each(['p1-2', 'p2-3'])(
    'changes nothing for the version %s, which is not the open page as it is now',
    async (version) => {
      await expect(edit({ version, title: 'New' })).rejects.toThrow(
        /^nothing was changed: the open page is another one, or it changed since you read it\. /
      );

      expect(update).not.toHaveBeenCalled();
      expect(context.storePage).toHaveBeenCalledWith(PAGE);
    }
  );

  it('does not go on without a version', async () => {
    await expect(edit({ version: undefined, title: 'New' })).rejects.toThrow(
      /^version: /
    );

    expect(getPage).not.toHaveBeenCalled();
  });

  it('needs an open page that exists, and a change', async () => {
    await expect(edit({})).rejects.toThrow(
      'nothing to change: give title, range, put or remove'
    );

    vi.mocked(getPage).mockRejectedValue(failure(404));
    await expect(edit({ title: 'New' })).rejects.toThrow(
      'the open page is deleted'
    );

    context.getOpenPageId.mockReturnValue(undefined);
    await expect(edit({ title: 'New' })).rejects.toThrow('no page is open.');
  });
});

it('has input schemas without a union at any level', () => {
  for (const { inputSchema } of [createTool, editTool]) {
    expect(JSON.stringify(inputSchema)).not.toMatch(/"(anyOf|oneOf|allOf)"/);
  }
});
