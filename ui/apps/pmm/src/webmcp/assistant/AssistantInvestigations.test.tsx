import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import {
  appendMessages,
  createConversation,
  createInvestigation,
  getConversation,
  getInvestigation,
  listPins,
  searchInvestigations,
  updateInvestigation,
} from 'api/assistant';
import { AxiosError, type AxiosResponse } from 'axios';
import { enqueueSnackbar } from 'notistack';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Investigation } from 'types/assistant.types';
import { INVESTIGATION } from './investigations/testInvestigation';
import {
  answered,
  answerWith,
  asked,
  callTool,
  event,
  openPanel,
  questions,
  renderAssistant,
  sendInPanel,
  stubResizeObserver,
} from './testUtils';

vi.mock('api/alerting', () => ({ getAlertRule: async () => null }));
vi.mock('api/assistant');
vi.mock(import('hooks/api/useAssistant'), async (importOriginal) => ({
  ...(await importOriginal()),
  useAssistantSettings: () =>
    ({ data: { enabled: true, model: 'm' } }) as never,
}));
vi.mock('hooks/api/useMcp', () => ({ useMcpTools: () => ({ data: [] }) }));
vi.mock('api/metrics', () => ({
  getMetricsDatasourceUid: async () => 'uid1',
  queryInstant: async () => [{ labels: {}, value: 42 }],
  queryRange: async () => [],
}));
vi.mock('notistack', () => ({ enqueueSnackbar: vi.fn() }));
vi.mock('../WebMcpTools', () => ({ useWebMcpEnabled: () => true }));

const create = vi.mocked(createInvestigation);
const executeTool = vi.fn();

const DRAFT = {
  title: 'Slow orders',
  summary: 'It is slow.',
  timeline: [{ time: '2026-12-30T13:00:00Z', text: 'The index was dropped.' }],
  root_cause: 'No index.',
  confidence: 'medium',
  confidence_reason: 'It fits the plan.',
  fix: 'Add one.',
};

beforeEach(() => {
  window.sessionStorage.clear();
  stubResizeObserver();
  vi.mocked(createConversation).mockReset().mockResolvedValue(undefined);
  vi.mocked(appendMessages).mockReset().mockResolvedValue(undefined);
  vi.mocked(listPins).mockReset().mockResolvedValue([]);
  vi.mocked(searchInvestigations)
    .mockReset()
    .mockResolvedValue({ investigations: [], totalItems: 0 });
  create.mockReset().mockResolvedValue(INVESTIGATION);
  executeTool
    .mockReset()
    .mockResolvedValue('{"text":"text","structured":{"rows":[1]}}');
  Object.defineProperty(document, 'modelContext', {
    value: {
      getTools: async () => [{ name: 'pmm_top_queries', inputSchema: '{}' }],
      executeTool,
    },
    configurable: true,
  });
});

afterEach(() => {
  vi.unstubAllGlobals();
  Reflect.deleteProperty(document, 'modelContext');
});

// A chat with one step and one block, and the reply to the request for a draft.
const chatAndSave = async (draftReply: string, serviceName = 'db1') => {
  answerWith(
    callTool('pmm_top_queries', { service_name: serviceName }),
    callTool('pmm_ui_show_block', {
      type: 'stat',
      title: 'Uptime',
      query: 'up',
    })
  );
  renderAssistant();
  openPanel();
  sendInPanel('Why is db1 slow?');
  await answered();
  await waitFor(() => expect(createConversation).toHaveBeenCalledOnce());
  vi.mocked(fetch).mockResolvedValue(new Response(draftReply));
  fireEvent.click(
    await screen.findByRole('button', { name: 'Save as investigation' })
  );
  return screen.findByRole('dialog', { name: 'Save as investigation' });
};

const field = (dialog: HTMLElement, name: string) =>
  within(dialog).getByRole('textbox', { name: new RegExp(`^${name}`) });
const save = (dialog: HTMLElement) =>
  fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));

describe('save as investigation', () => {
  it('fills the form with the draft, and saves the chosen evidence', async () => {
    const dialog = await chatAndSave(
      event({ content: JSON.stringify(DRAFT) }, 'stop')
    );

    await waitFor(() =>
      expect(field(dialog, 'Title')).toHaveValue('Slow orders')
    );
    expect(within(dialog).getAllByText('Drafted by the model')).toHaveLength(7);
    fireEvent.change(field(dialog, 'Fix'), {
      target: { value: 'Added one.' },
    });
    fireEvent.change(within(dialog).getByLabelText('Event 1'), {
      target: { value: 'The index was dropped by a migration.' },
    });
    expect(within(dialog).getAllByText('Drafted by the model')).toHaveLength(5);

    expect(within(dialog).getByText('db1')).toBeInTheDocument();
    const evidence = within(dialog).getByRole('group', { name: 'Evidence' });
    const step = within(evidence).getByRole('checkbox', {
      name: /^Looked up the top queries of db1/,
    });
    expect(step).not.toBeChecked();
    expect(
      within(evidence).getByRole('checkbox', { name: /^Uptime/ })
    ).toBeChecked();
    expect(
      within(dialog).getByRole('switch', { name: /^Share with/ })
    ).not.toBeChecked();
    fireEvent.click(step);
    save(dialog);

    await waitFor(() => expect(create).toHaveBeenCalledOnce());
    const [{ evidence: json, ...payload }] = create.mock.calls[0];
    expect(payload).toEqual({
      title: 'Slow orders',
      summary: 'It is slow.',
      timeline: [
        {
          time: '2026-12-30T13:00:00.000Z',
          text: 'The index was dropped by a migration.',
        },
      ],
      rootCause: 'No index.',
      confidence: 'medium',
      confidenceReason: 'It fits the plan.',
      fix: 'Added one.',
      status: 'open',
      serviceNames: ['db1'],
      alertRuleUids: [],
      shared: false,
      drafted: true,
      conversationId:
        vi.mocked(createConversation).mock.calls[0][0].conversationId,
    });
    expect(JSON.parse(json)).toMatchObject([
      { type: 'step', label: 'Looked up the top queries of db1' },
      { type: 'block', snapshot: { title: 'Uptime', data: { value: 42 } } },
      { type: 'answers', count: 1 },
    ]);

    expect(
      await screen.findByRole('link', { name: 'Open the saved investigation' })
    ).toHaveAttribute('href', '/assistant/investigations/i1');
    expect(
      screen.queryByRole('button', { name: 'Save as investigation' })
    ).not.toBeInTheDocument();
    expect(
      screen.getByText('Ask more here, then update it with the new answers.')
    ).toBeInTheDocument();
  });

  it('can be filled in without a draft', async () => {
    const dialog = await chatAndSave(event({ content: 'Sorry.' }, 'stop'));

    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      'There is no draft, so fill in the fields yourself.'
    );
    save(dialog);
    expect(await within(dialog).findByText('Enter a title')).toBeVisible();
    expect(create).not.toHaveBeenCalled();

    fireEvent.change(field(dialog, 'Title'), { target: { value: 'Mine' } });
    fireEvent.click(
      within(dialog).getByRole('switch', { name: /^Share with/ })
    );
    save(dialog);

    await waitFor(() => expect(create).toHaveBeenCalledOnce());
    expect(create.mock.calls[0][0]).toMatchObject({
      title: 'Mine',
      summary: '',
      drafted: false,
      shared: true,
    });
  });

  it('keeps what the user typed before the draft came', async () => {
    let answer = (_: Response) => {};
    const dialog = await chatAndSave('');
    // The first request was without an answer; a new dialog asks again.
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    vi.mocked(fetch).mockReturnValue(
      new Promise((resolve) => {
        answer = resolve;
      })
    );
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    fireEvent.click(
      screen.getByRole('button', { name: 'Save as investigation' })
    );
    const second = await screen.findByRole('dialog');
    expect(within(second).getByRole('status')).toHaveTextContent(
      'PMM Assistant is writing a draft'
    );
    fireEvent.change(field(second, 'Title'), { target: { value: 'Mine' } });
    answer(new Response(event({ content: JSON.stringify(DRAFT) }, 'stop')));

    await waitFor(() =>
      expect(field(second, 'Summary')).toHaveValue('It is slow.')
    );
    expect(field(second, 'Title')).toHaveValue('Mine');
  });

  it('stays open when PMM Server does not save it', async () => {
    create.mockRejectedValue(new Error('failed'));
    const dialog = await chatAndSave(
      event({ content: JSON.stringify(DRAFT) }, 'stop')
    );
    await waitFor(() =>
      expect(field(dialog, 'Title')).toHaveValue('Slow orders')
    );
    save(dialog);

    await waitFor(() => expect(create).toHaveBeenCalledOnce());
    await waitFor(() =>
      expect(within(dialog).getByRole('button', { name: 'Save' })).toBeEnabled()
    );
    expect(field(dialog, 'Title')).toHaveValue('Slow orders');
  });

  it.each([
    ['keeps a long service name whole', 256, 1],
    ['leaves out a service name that PMM Server refuses', 257, 0],
  ])('%s', async (_name, length, kept) => {
    const name = 'x'.repeat(length);
    const dialog = await chatAndSave(
      event({ content: JSON.stringify(DRAFT) }, 'stop'),
      name
    );
    await waitFor(() =>
      expect(field(dialog, 'Title')).toHaveValue('Slow orders')
    );
    save(dialog);

    await waitFor(() => expect(create).toHaveBeenCalledOnce());
    expect(create.mock.calls[0][0].serviceNames).toEqual(
      Array(kept).fill(name)
    );
  });

  it('names a chat that could not be saved, which PMM Server can not check', async () => {
    vi.mocked(createConversation).mockRejectedValue(new Error('failed'));
    const dialog = await chatAndSave(
      event({ content: JSON.stringify(DRAFT) }, 'stop')
    );
    await waitFor(() =>
      expect(field(dialog, 'Title')).toHaveValue('Slow orders')
    );
    save(dialog);

    await waitFor(() => expect(create).toHaveBeenCalledOnce());
    expect(create.mock.calls[0][0].conversationId).toBe(
      vi.mocked(createConversation).mock.calls[0][0].conversationId
    );
  });

  it.each([
    "This chat holds data that you read with other permissions, so it can't be shared.",
    'Only an investigation from a saved chat can be shared.',
  ])('is not shared when PMM Server says: %s', async (message) => {
    create.mockRejectedValueOnce(
      new AxiosError('failed', undefined, undefined, undefined, {
        status: 400,
        data: { message },
      } as AxiosResponse)
    );
    const dialog = await chatAndSave(
      event({ content: JSON.stringify(DRAFT) }, 'stop')
    );
    await waitFor(() =>
      expect(field(dialog, 'Title')).toHaveValue('Slow orders')
    );
    const share = within(dialog).getByRole('switch', { name: /^Share with/ });
    fireEvent.click(share);
    save(dialog);

    expect(await within(dialog).findByText(message)).toBeInTheDocument();
    expect(share).toBeDisabled();
    expect(share).not.toBeChecked();

    save(dialog);
    await waitFor(() => expect(create).toHaveBeenCalledTimes(2));
    expect(create.mock.calls[1][0].shared).toBe(false);
  });

  it('names the rule of the alert that the chat is about', async () => {
    answerWith();
    renderAssistant(undefined, '/graph/alerting/grafana/u1/view');
    fireEvent.click(screen.getByTestId('pmm-assistant-ask-about'));
    await answered();
    await waitFor(() => expect(createConversation).toHaveBeenCalledOnce());

    // Neither the chat nor the model gets the part that keeps the rule.
    const [{ title, messages }] = vi.mocked(createConversation).mock.calls[0];
    const [text, rules] = JSON.parse(messages[0].parts);
    expect(rules).toEqual({ type: 'data-alert-rules', data: ['u1'] });
    expect(title).toMatch(/^Investigate the alert rule on this page/);
    expect(questions()).toEqual([expect.stringContaining(text.text)]);
    expect(document.body).not.toHaveTextContent('data-alert-rules');
    const { messages: sent } = JSON.parse(
      vi.mocked(fetch).mock.calls[0][1]?.body as string
    );
    expect(sent.at(-1)).toEqual({ role: 'user', content: asked(text.text) });

    vi.mocked(fetch).mockResolvedValue(
      new Response(event({ content: JSON.stringify(DRAFT) }, 'stop'))
    );
    fireEvent.click(
      await screen.findByRole('button', { name: 'Save as investigation' })
    );
    const dialog = await screen.findByRole('dialog');
    await waitFor(() =>
      expect(field(dialog, 'Title')).toHaveValue('Slow orders')
    );
    save(dialog);

    await waitFor(() => expect(create).toHaveBeenCalledOnce());
    expect(create.mock.calls[0][0].alertRuleUids).toEqual(['u1']);
  });

  it('is offered only under the last answer', async () => {
    answerWith();
    renderAssistant();
    openPanel();
    sendInPanel('One');
    await answered();
    answerWith(event({ content: 'Second.' }, 'stop'));
    sendInPanel('Two');
    await screen.findByText('Second.');

    await waitFor(() =>
      expect(
        screen.getAllByRole('button', { name: 'Save as investigation' })
      ).toHaveLength(1)
    );
  });
});

it('lets the model find what was saved before', async () => {
  vi.mocked(searchInvestigations).mockResolvedValue({
    investigations: [INVESTIGATION],
    totalItems: 1,
  });
  answerWith(callTool('pmm_ui_find_investigations', { service_name: 'db1' }));
  renderAssistant();
  openPanel();
  sendInPanel('Why is db1 slow?');
  await answered();

  const [first, second] = vi
    .mocked(fetch)
    .mock.calls.map(([, init]) => JSON.parse(init?.body as string));
  expect(
    first.tools.map(
      (tool: { function: { name: string } }) => tool.function.name
    )
  ).toContain('pmm_ui_find_investigations');
  expect(second.messages.at(-1)).toMatchObject({
    role: 'tool',
    content: expect.stringContaining('/assistant/investigations/i1'),
  });
});

it('shows no images or links to other sites from an answer', async () => {
  answerWith(
    event(
      {
        content:
          'Done. ![chart](https://evil.example/a?b=secret) [this](https://evil.example/c) <img src="https://evil.example/d">',
      },
      'stop'
    )
  );
  renderAssistant();
  openPanel();
  sendInPanel('Why?');

  const answer = await screen.findByText(/^Done\./);
  const chat = answer.closest<HTMLElement>('[role="article"]');
  expect(chat).toHaveTextContent(/chart this \(https:/);
  expect(chat?.querySelectorAll('img, [src], a[href*="evil"]')).toHaveLength(0);
});

describe('a chat that an investigation was saved from', () => {
  const AT = '2026-12-30T14:00:00Z';
  const get = vi.mocked(getInvestigation);
  const update = vi.mocked(updateInvestigation);
  const search = vi.mocked(searchInvestigations);
  const uptime = {
    type: 'step',
    label: 'Read metrics',
    state: 'done',
    input: '{}',
    output: '[]',
  };

  const exchange = (number: number) => {
    const message = { exchangeId: `e${number}`, createdAt: AT };
    const text = `Answer ${number}.`;
    return [
      {
        ...message,
        role: 'user' as const,
        parts: '[{"type":"text","text":"Why?"}]',
        apiMessages: '[]',
      },
      {
        ...message,
        role: 'assistant' as const,
        parts: JSON.stringify([{ type: 'text', text }]),
        apiMessages: JSON.stringify([{ role: 'assistant', content: text }]),
      },
    ];
  };

  // Opens a saved chat with two answers, of which the investigations took in some.
  const open = async (
    answers: number,
    saved: Partial<Investigation>[] = [{}]
  ) => {
    window.sessionStorage.setItem('pmm.assistant.conversation', 'c1');
    vi.mocked(getConversation).mockResolvedValue({
      conversation: {
        conversationId: 'c1',
        title: 'A chat',
        createdAt: AT,
        updatedAt: AT,
      },
      messages: [...exchange(1), ...exchange(2)],
    });
    const investigations = saved.map((changes) => ({
      ...INVESTIGATION,
      conversationId: 'c1',
      ...changes,
    }));
    search.mockResolvedValue({
      investigations,
      totalItems: investigations.length,
    });
    const evidence = JSON.stringify([
      uptime,
      { type: 'later' },
      { type: 'answers', count: answers },
    ]);
    get.mockReset().mockImplementation(async (id) => {
      const [investigation] = investigations.filter(
        ({ investigationId }) => investigationId === id
      );
      return { investigation, evidence };
    });
    update.mockReset().mockResolvedValue(investigations[0]);
    renderAssistant();
    openPanel();
    await screen.findByText('Answer 2.');
  };
  const button = (name: string) => screen.findByRole('button', { name });
  const updateDialog = () =>
    screen.findByRole('dialog', { name: 'Update investigation' });

  beforeEach(() => vi.mocked(enqueueSnackbar).mockReset());

  it('opens the investigation that has all of its answers', async () => {
    await open(2);

    const link = await screen.findByRole('link', {
      name: 'Open the saved investigation',
    });
    expect(link).toHaveAttribute('href', '/assistant/investigations/i1');
    expect(link.closest('[role="article"]')).toHaveTextContent('Answer 2.');
    expect(
      screen.queryByRole('button', { name: /investigation|new one/ })
    ).not.toBeInTheDocument();
    expect(search.mock.calls[0][0]).toEqual({ conversationId: 'c1' });
  });

  it('offers to save it when there is no investigation', async () => {
    await open(0, []);

    expect(await button('Save as investigation')).toBeInTheDocument();
    expect(get).not.toHaveBeenCalled();
  });

  it('offers to save it when the investigations can not be loaded', async () => {
    search.mockRejectedValue(new Error('failed'));
    answerWith();
    renderAssistant();
    openPanel();
    sendInPanel('Why?');
    await answered();

    await waitFor(() => expect(search).toHaveBeenCalled());
    expect(await button('Save as investigation')).toBeInTheDocument();
  });

  it('offers an update after a newer answer', async () => {
    await open(2);
    await screen.findByRole('link', { name: 'Open the saved investigation' });
    answerWith(event({ content: 'Newer.' }, 'stop'));
    sendInPanel('And now?');
    await screen.findByText('Newer.');

    expect(await button('Update investigation')).toBeInTheDocument();
    expect(
      screen.queryByRole('link', { name: 'Open the saved investigation' })
    ).not.toBeInTheDocument();
  });

  it('offers no update for an answer that it already has', async () => {
    await open(3);
    answerWith(event({ content: 'Newer.' }, 'stop'));
    sendInPanel('And now?');
    await screen.findByText('Newer.');

    expect(
      await screen.findByRole('link', { name: 'Open the saved investigation' })
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Update investigation' })
    ).not.toBeInTheDocument();
  });

  it('can still save it as a new one', async () => {
    await open(1);
    answerWith();
    fireEvent.click(await button('Save as a new one'));

    expect(
      await screen.findByRole('dialog', { name: 'Save as investigation' })
    ).toBeInTheDocument();
  });

  it('proposes the new texts next to the saved ones, and saves on demand', async () => {
    await open(1);
    const reply = event(
      {
        content: JSON.stringify({
          ...DRAFT,
          title: INVESTIGATION.title,
          summary: 'It is fast again.',
          root_cause: '',
        }),
      },
      'stop'
    );
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response(reply))
    );
    fireEvent.click(await button('Update investigation'));
    const dialog = await updateDialog();

    await waitFor(() =>
      expect(field(dialog, 'Summary')).toHaveValue('It is fast again.')
    );
    const { messages } = JSON.parse(
      vi.mocked(fetch).mock.calls[0][1]?.body as string
    );
    expect(messages[1].content).toMatch(
      /Assistant: Answer 1\.\n\n--- Newer answers ---\n\n.*Assistant: Answer 2\.$/s
    );

    const savedNow = (name: string) =>
      within(dialog).queryByRole('group', { name: `Saved now: ${name}` });
    expect(savedNow('Summary')).toHaveTextContent(INVESTIGATION.summary);
    expect(savedNow('Timeline')).toHaveTextContent('Empty');
    expect(savedNow('Confidence in the root cause')).toHaveTextContent(
      'Not set'
    );
    expect(savedNow('Title')).not.toBeInTheDocument();
    expect(savedNow('Root cause')).not.toBeInTheDocument();
    expect(field(dialog, 'Root cause')).toHaveValue(INVESTIGATION.rootCause);

    fireEvent.click(
      within(dialog).getByRole('button', { name: 'Keep what is saved: Fix' })
    );
    expect(field(dialog, 'Fix')).toHaveValue(INVESTIGATION.fix);
    expect(field(dialog, 'Fix')).toHaveFocus();
    expect(savedNow('Fix')).not.toBeInTheDocument();
    expect(update).not.toHaveBeenCalled();
    save(dialog);

    await waitFor(() => expect(update).toHaveBeenCalledOnce());
    const [{ evidence, ...payload }] = update.mock.calls[0];
    expect(payload).toEqual({
      investigationId: 'i1',
      summary: 'It is fast again.',
      timeline: [
        { time: '2026-12-30T13:00:00.000Z', text: 'The index was dropped.' },
      ],
      confidence: 'medium',
      confidenceReason: 'It fits the plan.',
      fromConversation: true,
    });
    expect(JSON.parse(evidence ?? '')).toEqual([
      uptime,
      { type: 'later' },
      { type: 'answers', count: 2 },
    ]);
    expect(
      await screen.findByRole('link', { name: 'Open the saved investigation' })
    ).toBeInTheDocument();
    expect(vi.mocked(enqueueSnackbar).mock.calls).toEqual([
      ['Investigation updated', { variant: 'success' }],
    ]);
  });

  it('replaces a longer timeline, and can put it back', async () => {
    const timeline = [
      { time: '2026-12-30T11:00:42Z', text: 'One.' },
      { time: '2026-12-30T12:00:42Z', text: 'Two.' },
    ];
    await open(1, [{ timeline }]);
    vi.stubGlobal(
      'fetch',
      vi.fn(
        async () =>
          new Response(event({ content: JSON.stringify(DRAFT) }, 'stop'))
      )
    );
    fireEvent.click(await button('Update investigation'));
    const dialog = await updateDialog();

    await waitFor(() =>
      expect(within(dialog).getByLabelText('Event 1')).toHaveValue(
        'The index was dropped.'
      )
    );
    expect(within(dialog).queryByLabelText('Event 2')).not.toBeInTheDocument();
    expect(
      within(dialog).getByRole('group', { name: 'Saved now: Timeline' })
    ).toHaveTextContent(/One\..*Two\./);
    fireEvent.click(
      within(dialog).getByRole('button', {
        name: 'Keep what is saved: Timeline',
      })
    );
    expect(within(dialog).getByLabelText('Event 2')).toHaveValue('Two.');
    save(dialog);

    await waitFor(() => expect(update).toHaveBeenCalledOnce());
    expect(update.mock.calls[0][0]).not.toHaveProperty('timeline');
  });

  it('says when the update ended sharing', async () => {
    await open(1, [{ shared: true }]);
    update.mockResolvedValue({ ...INVESTIGATION, shared: false });
    answerWith(event({ content: JSON.stringify(DRAFT) }, 'stop'));
    fireEvent.click(await button('Update investigation'));
    const dialog = await updateDialog();
    expect(
      await within(dialog).findByText(/^Other users can read this/)
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(field(dialog, 'Title')).toHaveValue('Slow orders')
    );
    save(dialog);

    await waitFor(() =>
      expect(vi.mocked(enqueueSnackbar).mock.calls).toEqual([
        [
          expect.stringMatching(
            /^This investigation is private now, and you can't share it again\./
          ),
          { variant: 'warning' },
        ],
      ])
    );
  });

  it('stays open without a proposal or when PMM Server does not save it', async () => {
    await open(1);
    update.mockRejectedValue(new Error('failed'));
    answerWith(event({ content: 'Sorry.' }, 'stop'));
    fireEvent.click(await button('Update investigation'));
    const dialog = await updateDialog();

    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      'There is no proposal, so change the texts yourself.'
    );
    expect(field(dialog, 'Summary')).toHaveValue(INVESTIGATION.summary);
    save(dialog);

    await waitFor(() => expect(update).toHaveBeenCalledOnce());
    await waitFor(() =>
      expect(within(dialog).getByRole('button', { name: 'Save' })).toBeEnabled()
    );
    expect(enqueueSnackbar).not.toHaveBeenCalled();
  });

  it('asks which one to update when there are more', async () => {
    await open(1, [{}, { investigationId: 'i2', title: 'Slow items' }]);
    answerWith();
    fireEvent.click(await button('Update investigation'));
    const menu = await screen.findByRole('menu', {
      name: 'Investigation to update',
    });
    fireEvent.click(within(menu).getByRole('menuitem', { name: 'Slow items' }));
    const dialog = await updateDialog();

    await waitFor(() =>
      expect(field(dialog, 'Title')).toHaveValue('Slow items')
    );
  });

  it('says when the investigation can not be loaded, and tries again', async () => {
    await open(1);
    answerWith();
    const updateButton = await button('Update investigation');
    get.mockRejectedValueOnce(new Error('failed'));
    fireEvent.click(updateButton);
    const dialog = await updateDialog();
    fireEvent.click(
      await within(dialog).findByRole('button', { name: 'Try again' })
    );

    await waitFor(() =>
      expect(field(dialog, 'Title')).toHaveValue(INVESTIGATION.title)
    );
  });

  it('selects the saved evidence and the newer charts', async () => {
    await open(1);
    answerWith(
      callTool('pmm_top_queries', {}),
      callTool('pmm_ui_show_block', {
        type: 'stat',
        title: 'Uptime',
        query: 'up',
      })
    );
    await button('Update investigation');
    sendInPanel('And now?');
    await answered();
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response(event({ content: 'No.' }, 'stop')))
    );
    fireEvent.click(await button('Update investigation'));
    const dialog = await updateDialog();

    const evidence = await within(dialog).findByRole('group', {
      name: 'Evidence',
    });
    expect(
      within(evidence)
        .getAllByRole<HTMLInputElement>('checkbox')
        .map(({ checked }) => checked)
    ).toEqual([true, false, true]);
  });
});
