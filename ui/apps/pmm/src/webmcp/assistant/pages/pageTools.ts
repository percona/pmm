import { createPage, getPage, updatePage } from 'api/assistant';
import { getMetricsDatasourceUid } from 'api/metrics';
import { HttpStatusCode } from 'axios';
import type { AssistantPage } from 'types/assistant.types';
import { z } from 'zod';
import type { BlockSnapshot } from '../blocks/blocks.types';
import {
  BLOCK_INPUT_SCHEMA,
  givenFields,
  localeError,
} from '../blocks/parseBlock';
import { TYPES_DESCRIPTION } from '../blocks/showBlockTool';
import { describeBlock } from '../blocks/summarizeBlock';
import { statusOf } from '../history/createChatSaver';
import { loadPageBlock } from './loadPageBlock';
import {
  DEFAULT_PAGE_RANGE,
  isPageText,
  MAX_PAGE_BLOCKS,
  MAX_PAGE_TEXT,
  PAGE_RANGES,
  type PageBlock,
  type PageContent,
  type PageRange,
} from './pageContent';
import {
  MAX_PAGE_TITLE,
  newBlockId,
  newText,
  type PageItem,
  withoutPageRange,
} from './pageEdits';
import { pagePath, pageVersion } from './pageResult';
import { readPageContent } from './readPageContent';
import { isConflict, saveReason } from './saveError';
import { CREATE_PAGE_TOOL, EDIT_PAGE_TOOL } from './toolNames';

const ID_PATTERN = /^[a-z0-9][a-z0-9_-]{0,31}$/;
const BLOCK_TYPES = ['text', ...BLOCK_INPUT_SCHEMA.properties.type.enum];

const TITLE_SCHEMA = {
  type: 'string',
  description: `What the page answers, in the user's language: 1 to ${MAX_PAGE_TITLE} characters.`,
};
const RANGE_SCHEMA = { type: 'string', enum: PAGE_RANGES };

// The input of pmm_ui_show_block, and that of a text.
const PAGE_BLOCK_SCHEMA = {
  type: 'object',
  properties: {
    ...BLOCK_INPUT_SCHEMA.properties,
    type: { type: 'string', enum: BLOCK_TYPES, description: 'What to show.' },
    title: {
      type: 'string',
      description: `Every type but text. ${BLOCK_INPUT_SCHEMA.properties.title.description}`,
    },
    text: {
      type: 'string',
      description: `Type text: Markdown, 1 to ${MAX_PAGE_TEXT} characters. PMM shows when it was written, because its numbers don't follow the data.`,
    },
    width: {
      type: 'string',
      enum: ['full', 'half'],
      description:
        'A whole row by default. Two halves in a row go next to each other.',
    },
    period_from: {
      type: 'string',
      description: `Leave it out, so that the block follows the range of the page. ${BLOCK_INPUT_SCHEMA.properties.period_from.description}`,
    },
  },
  required: ['type'],
};

const TEXT_EXAMPLE = JSON.stringify({
  type: 'text',
  text: '**Nothing is exhausted.** It runs 3 threads.',
});

const OTHER_VERSION =
  'nothing was changed: the open page is another one, or it changed since you read it. Call pmm_ui_current_view, and try again with its version if the change still fits.';

const block = z.record(z.string(), z.unknown());
const title = z
  .string()
  .trim()
  .min(1)
  .transform((text) => text.slice(0, MAX_PAGE_TITLE));
const range = z.enum(PAGE_RANGES);

const createInput = z.object({
  title,
  range: range.default(DEFAULT_PAGE_RANGE),
  blocks: z.array(block).min(1),
});
const editInput = z.object({
  version: z.string().trim(),
  title: title.optional(),
  range: range.optional(),
  put: z.array(z.object({ block, after: z.string().nullish() })).default([]),
  remove: z.array(z.string()).default([]),
});

const parseInput = <T extends z.ZodType>(
  schema: T,
  input: object
): z.output<T> => {
  const result = schema.safeParse(givenFields(input), { error: localeError });
  if (!result.success) {
    throw new Error(
      result.error.issues
        .map(({ path, message }) => `${path.join('.')}: ${message}`)
        .join('; ')
    );
  }
  return result.data;
};

export interface PageTool {
  name: string;
  title: string;
  description: string;
  inputSchema: object;
  execute: (
    input: object,
    options: { signal: AbortSignal }
  ) => Promise<PageResult>;
}

export interface PageToolsContext {
  // The page that is open in the tab, if any.
  getOpenPageId: () => string | undefined;
  // The chat that a page comes from. PMM Server compares the permissions of that chat with those of now.
  getConversationId?: () => string;
  openPath: (path: string) => void;
  storePage: (page: AssistantPage) => void;
  // Keeps the data that was read to check a block, so that the page shows it at once.
  storeBlock: (
    item: PageBlock,
    range: PageRange,
    snapshot: BlockSnapshot
  ) => void;
  onEdited: (previous: AssistantPage, saved: AssistantPage) => void;
}

interface LeftOut {
  type?: unknown;
  title?: unknown;
  reason: string;
}

// What a page tool answers: the page as it is now, what its new blocks show, and what is missing.
export interface PageResult {
  page_id: string;
  version: string;
  title: string;
  path: string;
  range: PageRange;
  blocks: { id: string; type: string; title?: unknown; shows?: string[] }[];
  left_out: LeftOut[];
  note: string;
}

interface CheckedItem {
  item: PageItem;
  snapshot?: BlockSnapshot;
}

type Checked = CheckedItem | LeftOut;

const isLeftOut = (checked: Checked): checked is LeftOut => 'reason' in checked;

const toResult = (
  page: AssistantPage,
  { range, blocks }: PageContent,
  checked: Checked[],
  note: string
): PageResult => {
  const shows = new Map(
    checked.flatMap((entry) =>
      !isLeftOut(entry) && entry.snapshot
        ? [[entry.item.id, describeBlock(entry.snapshot)] as const]
        : []
    )
  );
  return {
    page_id: page.pageId,
    version: pageVersion(page),
    title: page.title,
    path: pagePath(page.pageId),
    range,
    blocks: blocks.map((item) => ({
      id: item.id,
      type: item.type,
      ...(!isPageText(item) && { title: item.title }),
      ...(shows.has(item.id) && { shows: shows.get(item.id) }),
    })),
    left_out: checked.filter(isLeftOut),
    note,
  };
};

const leftOut = (input: Record<string, unknown>, reason: string): LeftOut => ({
  ...(input.type !== undefined && { type: input.type }),
  ...(input.title !== undefined && { title: input.title }),
  reason,
});

const reasons = (checked: Checked[]) =>
  checked
    .filter(isLeftOut)
    .map(({ type, title, reason }) => `${title ?? type ?? 'block'}: ${reason}`)
    .join('; ');

// Checks a block, and loads its data once as the signed-in user.
const checkItem = async (
  input: Record<string, unknown>,
  { id, width }: Pick<PageItem, 'id' | 'width'>,
  range: PageRange,
  options: { signal: AbortSignal; getDatasourceUid: () => Promise<string> }
): Promise<Checked> => {
  const { id: _, width: givenWidth, ...fields } = givenFields(input);
  const isHalf = (givenWidth ?? width) === 'half';
  const place = { id, ...(isHalf && { width: 'half' as const }) };
  if (!BLOCK_TYPES.includes(String(fields.type))) {
    return leftOut(fields, `type must be one of ${BLOCK_TYPES.join(', ')}`);
  }
  if (fields.type === 'text') {
    const text = String(fields.text ?? '').trim();
    return text && text.length <= MAX_PAGE_TEXT
      ? { item: newText(place, text, new Date().toISOString()) }
      : leftOut(
          fields,
          `text must have 1 to ${MAX_PAGE_TEXT} characters. Send the whole block, like this one: ${TEXT_EXAMPLE}`
        );
  }
  const item = {
    ...withoutPageRange(fields, range),
    ...place,
  } as PageBlock;
  try {
    return { item, snapshot: await loadPageBlock(item, range, options) };
  } catch (err) {
    options.signal.throwIfAborted();
    return leftOut(fields, saveReason(err));
  }
};

// Looks the data source up once for all blocks of a call.
const loadOptions = (signal: AbortSignal) => {
  let uid: Promise<string> | undefined;
  return {
    signal,
    getDatasourceUid: () => (uid ??= getMetricsDatasourceUid()),
  };
};

type Edit = z.output<typeof editInput>;

// Refuses the whole change when an ID in it can't be right.
const checkIds = ({ blocks }: PageContent, { put, remove }: Edit) => {
  const onPage = new Set(blocks.map(({ id }) => id));
  const known = new Set(onPage);
  const placed = new Set<string>();
  const problems = remove
    .filter((id) => !onPage.has(id))
    .map((id) => `remove: the page has no block ${id}`);
  for (const { block, after } of put) {
    if (after && !known.has(after)) {
      problems.push(`after: the page has no block ${after}`);
    }
    const { id } = givenFields(block);
    if (id === undefined) {
      continue;
    }
    if (typeof id !== 'string' || !ID_PATTERN.test(id)) {
      problems.push(
        `id: '${String(id)}' is not 1 to 32 characters of a-z, 0-9, _ and -`
      );
      continue;
    }
    if (placed.has(id)) {
      problems.push(`id: ${id} is there twice`);
    }
    placed.add(id);
    known.add(id);
  }
  if (problems.length > 0) {
    throw new Error(`nothing was changed: ${problems.join('; ')}`);
  }
};

const applyEdit = async (
  content: PageContent,
  { range = content.range, put, remove }: Edit,
  signal: AbortSignal
): Promise<{ content: PageContent; checked: Checked[] }> => {
  const current = new Map(content.blocks.map((item) => [item.id, item]));
  const removed = new Set(remove);
  const taken = new Set([
    ...current.keys(),
    ...put.flatMap(({ block: { id } }) => (id ? [String(id)] : [])),
  ]);
  const options = loadOptions(signal);
  const checked = await Promise.all(
    put.map(({ block }) => {
      const id = block.id ? String(block.id) : newBlockId(taken);
      taken.add(id);
      return checkItem(
        block,
        { id, width: current.get(id)?.width },
        range,
        options
      );
    })
  );

  const blocks = [...content.blocks];
  const count = () => blocks.filter(({ id }) => !removed.has(id)).length;
  const placed = checked.map((entry, i): Checked => {
    if (isLeftOut(entry)) {
      return entry;
    }
    const { item } = entry;
    const at = blocks.findIndex(({ id }) => id === item.id);
    const { block, after } = put[i];
    if (at < 0 && count() >= MAX_PAGE_BLOCKS) {
      return leftOut(
        block,
        `the page has ${MAX_PAGE_BLOCKS} blocks, the most it can have; replace or remove one`
      );
    }
    if (at >= 0) {
      blocks.splice(at, 1, item);
      return entry;
    }
    // The block to go after can be one of this call that was left out.
    const anchor = blocks.findIndex(({ id }) => id === after);
    blocks.splice(anchor < 0 ? blocks.length : anchor + 1, 0, item);
    return entry;
  });
  return {
    content: { range, blocks: blocks.filter(({ id }) => !removed.has(id)) },
    checked: placed,
  };
};

// The tools that make and change pages, for the chat panel and for any agent in the tab. They change only pages of the user.
export const createPageTools = ({
  getOpenPageId,
  getConversationId,
  openPath,
  storePage,
  storeBlock,
  onEdited,
}: PageToolsContext): PageTool[] => {
  const store = (page: AssistantPage, range: PageRange, checked: Checked[]) => {
    for (const entry of checked) {
      if (!isLeftOut(entry) && entry.snapshot && !isPageText(entry.item)) {
        storeBlock(entry.item, range, entry.snapshot);
      }
    }
    storePage(page);
  };

  return [
    {
      name: CREATE_PAGE_TOOL,
      title: 'Make a page',
      description: `Make a page of the user in PMM from texts and blocks, save it and open it in their tab. Send all of the page in one call: PMM runs the queries of every block once with the user's permissions, saves the page with the blocks that work, and says for each block what it shows or why it was left out. When no block works, nothing is saved. The page loads its data again each time it opens.
Types of blocks: text (Markdown), ${TYPES_DESCRIPTION}
At most ${MAX_PAGE_BLOCKS} blocks.`,
      inputSchema: {
        type: 'object',
        properties: {
          title: TITLE_SCHEMA,
          range: {
            ...RANGE_SCHEMA,
            description: `The page shows the last time of this length; ${DEFAULT_PAGE_RANGE} by default.`,
          },
          blocks: {
            type: 'array',
            minItems: 1,
            maxItems: MAX_PAGE_BLOCKS,
            description: 'From top to bottom.',
            items: PAGE_BLOCK_SCHEMA,
          },
        },
        required: ['title', 'blocks'],
      },
      execute: async (input, { signal }) => {
        const { title, range, blocks } = parseInput(createInput, input);
        const options = loadOptions(signal);
        const checked: Checked[] = [
          ...(await Promise.all(
            blocks
              .slice(0, MAX_PAGE_BLOCKS)
              .map((block, i) =>
                checkItem(block, { id: `b${i + 1}` }, range, options)
              )
          )),
          ...blocks
            .slice(MAX_PAGE_BLOCKS)
            .map((block) =>
              leftOut(block, `a page has at most ${MAX_PAGE_BLOCKS} blocks`)
            ),
        ];
        const items = checked.flatMap((entry) =>
          isLeftOut(entry) ? [] : [entry.item]
        );
        const onlyTexts = items.every(isPageText);
        // A text alone proves nothing, unless it was all that was asked for.
        if (onlyTexts && items.length < checked.length) {
          throw new Error(`nothing was saved: ${reasons(checked)}`);
        }
        signal.throwIfAborted();
        const content: PageContent = { range, blocks: items };
        let page: AssistantPage;
        try {
          page = await createPage({
            title,
            content: JSON.stringify(content),
            conversationId: getConversationId?.(),
          });
        } catch (err) {
          throw new Error(`nothing was saved: ${saveReason(err)}`);
        }
        store(page, range, checked);
        openPath(pagePath(page.pageId));
        return toResult(
          page,
          content,
          checked,
          'The page is saved and open in the tab. The user sees it: say what it shows in one or two sentences, and what was left out if it matters.'
        );
      },
    },
    {
      name: EDIT_PAGE_TOOL,
      title: 'Change the open page',
      description: `Change the page that is open in the user's tab, one that ${CREATE_PAGE_TOOL} made: its title, its range and its blocks. Call pmm_ui_current_view first for the version of the page and the IDs and queries of its blocks, and send only what changes. PMM loads new blocks once and leaves out those without data, with the reason; when an ID is wrong, nothing changes. The user can undo the change.`,
      inputSchema: {
        type: 'object',
        properties: {
          version: {
            type: 'string',
            description:
              'The version of the page, as the last tool that read or changed it gave it. When the page is another one or changed since, nothing changes.',
          },
          title: TITLE_SCHEMA,
          range: {
            ...RANGE_SCHEMA,
            description: 'The new length of time that the page shows.',
          },
          put: {
            type: 'array',
            description:
              'Blocks to add or replace. A block with the ID of one on the page takes its place; any other is new.',
            items: {
              type: 'object',
              properties: {
                block: {
                  ...PAGE_BLOCK_SCHEMA,
                  properties: {
                    id: {
                      type: 'string',
                      description:
                        'ID of the block to replace; leave it out for a new one.',
                    },
                    ...PAGE_BLOCK_SCHEMA.properties,
                  },
                },
                after: {
                  type: 'string',
                  description:
                    'ID of the block that a new one goes after; at the end by default.',
                },
              },
              required: ['block'],
            },
          },
          remove: {
            type: 'array',
            description: 'IDs of blocks to take away.',
            items: { type: 'string' },
          },
        },
        required: ['version'],
      },
      execute: async (input, { signal }) => {
        const edit = parseInput(editInput, input);
        const pageId = getOpenPageId();
        if (!pageId) {
          throw new Error(
            `no page is open. Open one with pmm_ui_navigate, or make one with ${CREATE_PAGE_TOOL}.`
          );
        }
        const { version, title, range, put, remove } = edit;
        if (!title && !range && put.length === 0 && remove.length === 0) {
          throw new Error(
            'nothing to change: give title, range, put or remove'
          );
        }
        let previous: AssistantPage;
        try {
          previous = await getPage(pageId, signal);
        } catch (err) {
          throw statusOf(err) === HttpStatusCode.NotFound
            ? new Error('the open page is deleted')
            : new Error(saveReason(err));
        }
        if (version !== pageVersion(previous)) {
          storePage(previous);
          throw new Error(OTHER_VERSION);
        }
        const before = readPageContent(previous.content);
        if (!before) {
          throw new Error("this version of PMM can't read the open page");
        }
        checkIds(before, edit);
        const { content, checked } = await applyEdit(before, edit, signal);
        if (!title && !range && !remove.length && checked.every(isLeftOut)) {
          throw new Error(`nothing was changed: ${reasons(checked)}`);
        }
        signal.throwIfAborted();
        let saved: AssistantPage;
        try {
          saved = await updatePage({
            pageId,
            revision: previous.revision,
            title,
            content: JSON.stringify(content),
            conversationId: getConversationId?.(),
          });
        } catch (err) {
          if (!isConflict(err)) {
            throw new Error(`nothing was changed: ${saveReason(err)}`);
          }
          storePage(await getPage(pageId, signal));
          throw new Error(OTHER_VERSION);
        }
        store(saved, content.range, checked);
        onEdited(previous, saved);
        return toResult(
          saved,
          content,
          checked,
          'The page is changed, and the user sees it: say what is new in one or two sentences.'
        );
      },
    },
  ];
};
