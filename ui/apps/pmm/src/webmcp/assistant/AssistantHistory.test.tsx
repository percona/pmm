import {
  act,
  fireEvent,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import {
  appendMessages,
  createConversation,
  deleteAllConversations,
  deleteConversation,
  getConversation,
  renameConversation,
  searchConversations,
} from 'api/assistant';
import { AxiosError, type AxiosResponse } from 'axios';
import type { Conversation, ConversationMessage } from 'types/assistant.types';
import { TEST_USER_ADMIN } from 'utils/testStubs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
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

vi.mock('api/assistant');
vi.mock(import('hooks/api/useAssistant'), async (importOriginal) => ({
  ...(await importOriginal()),
  useAssistantSettings: () =>
    ({ data: { enabled: true, model: 'm' } }) as never,
}));
vi.mock('hooks/api/useMcp', () => ({ useMcpTools: () => ({ data: [] }) }));
vi.mock('hooks/api/useProblems', () => ({
  useProblems: () => ({
    data: {
      problems: [{ severity: 'warning', source: 'alert', what: 'db1 is slow' }],
      total: 1,
      skipped: [],
    },
    dataUpdatedAt: Date.now(),
  }),
}));
vi.mock('../WebMcpTools', () => ({ useWebMcpEnabled: () => true }));

const STORAGE_KEY = 'pmm.assistant.conversation';

const create = vi.mocked(createConversation);
const append = vi.mocked(appendMessages);
const get = vi.mocked(getConversation);
const search = vi.mocked(searchConversations);

const conversation = (
  conversationId: string,
  title: string,
  updatedAt = new Date().toISOString()
): Conversation => ({
  conversationId,
  title,
  createdAt: updatedAt,
  updatedAt,
});

const failure = (status: number) =>
  new AxiosError('failed', undefined, undefined, undefined, {
    status,
  } as AxiosResponse);

const executeTool = vi.fn();
// The body of the last request to the model.
const lastRequest = () =>
  JSON.parse(vi.mocked(fetch).mock.lastCall?.[1]?.body as string) as {
    messages: { role: string; content: string }[];
  };

const button = (name: string | RegExp) => screen.getByRole('button', { name });
const press = (name: string | RegExp) => fireEvent.click(button(name));

const savedParts = (messages: ConversationMessage[]) =>
  messages.map(({ parts }) => JSON.parse(parts));

const text = (text: string) => ({ type: 'text', text, state: 'done' });

const savedExchange = (question: string, ...answer: object[]) => [
  {
    role: 'user' as const,
    exchangeId: 'e1',
    parts: JSON.stringify([text(question)]),
    apiMessages: '[]',
  },
  {
    role: 'assistant' as const,
    exchangeId: 'e1',
    parts: JSON.stringify(answer),
    apiMessages: JSON.stringify([
      { role: 'user', content: question },
      { role: 'assistant', content: 'An old answer.' },
    ]),
  },
];

const block = (data: object) => ({
  type: 'tool',
  toolInvocation: {
    toolCallId: 'b1',
    toolName: 'pmm_ui_show_block',
    state: 'output-available',
    input: { type: 'stat', title: 'Uptime', query: 'up' },
    output: {
      type: 'stat',
      title: 'Uptime',
      query: 'up',
      from: '2026-12-29T10:00:00.000Z',
      to: '2026-12-29T11:00:00.000Z',
      fetchedAt: '2026-12-29T11:00:01.000Z',
      data,
    },
  },
});

const restore = (...answer: object[]) => {
  window.sessionStorage.setItem(STORAGE_KEY, 'c1');
  get.mockResolvedValue({
    conversation: conversation('c1', 'An old question?'),
    messages: savedExchange('An old question?', ...answer),
  });
  renderAssistant();
  openPanel();
};

beforeEach(() => {
  window.sessionStorage.clear();
  stubResizeObserver();
  create.mockReset().mockResolvedValue(undefined);
  append.mockReset().mockResolvedValue(undefined);
  get.mockReset();
  search.mockReset().mockResolvedValue([]);
  executeTool.mockReset();
  Object.defineProperty(document, 'modelContext', {
    value: {
      getTools: async () => [{ name: 'pmm_inventory', inputSchema: '{}' }],
      executeTool,
    },
    configurable: true,
  });
  answerWith();
});

afterEach(() => {
  vi.unstubAllGlobals();
  Reflect.deleteProperty(document, 'modelContext');
});

// Leaves the model waiting for a tool until the returned function is called.
const holdAnswer = () => {
  let finish = (_: string) => {};
  executeTool.mockReturnValue(
    new Promise<string>((resolve) => {
      finish = resolve;
    })
  );
  answerWith(callTool('pmm_inventory', {}));
  return () => act(async () => finish('{"text":"","structured":{}}'));
};

describe('saving', () => {
  it('shows when a message was sent in the time zone of the user', async () => {
    vi.useFakeTimers({
      toFake: ['Date'],
      now: new Date('2026-12-31T01:31:00Z'),
    });
    try {
      answerWith();
      renderAssistant({
        ...TEST_USER_ADMIN,
        preferences: { timezone: 'Asia/Kolkata' },
      });
      openPanel();
      sendInPanel('Why is db1 slow?');
      await answered();

      expect(questions()).toEqual([expect.stringContaining('07:01')]);
    } finally {
      vi.useRealTimers();
    }
  });

  it('saves each exchange once its answer ends, and remembers only the ID', async () => {
    renderAssistant();
    openPanel();
    sendInPanel('Why is db1 slow?');
    await answered();

    await waitFor(() => expect(create).toHaveBeenCalledOnce());
    const [{ conversationId, title, messages }] = create.mock.calls[0];
    expect(title).toBe('Why is db1 slow?');
    expect(savedParts(messages)).toEqual([
      [{ type: 'text', text: 'Why is db1 slow?' }],
      [expect.objectContaining({ type: 'text', text: 'Done.' })],
    ]);
    expect(JSON.parse(messages[1].apiMessages)).toEqual([
      { role: 'user', content: asked('Why is db1 slow?') },
      { role: 'assistant', content: 'Done.' },
    ]);
    await waitFor(() =>
      expect({ ...window.sessionStorage }).toEqual({
        [STORAGE_KEY]: conversationId,
      })
    );

    answerWith();
    sendInPanel('And db2?');

    await waitFor(() => expect(append).toHaveBeenCalledOnce());
    expect(append.mock.calls[0].slice(0, 2)).toEqual([
      conversationId,
      { position: 2, messages: expect.any(Array) },
    ]);
    expect(lastRequest().messages.slice(1)).toEqual([
      { role: 'user', content: asked('Why is db1 slow?') },
      { role: 'assistant', content: 'Done.' },
      { role: 'user', content: asked('And db2?') },
    ]);
    expect(get).not.toHaveBeenCalled();
  });

  it('says that an answer is not saved, and tries again on request', async () => {
    create.mockRejectedValueOnce(failure(500));
    renderAssistant();
    openPanel();
    sendInPanel('Hi');

    expect(await screen.findByText('Not saved')).toBeInTheDocument();
    expect(screen.getByText('Done.')).toBeInTheDocument();

    press('Retry');

    await waitFor(() =>
      expect(screen.queryByText('Not saved')).not.toBeInTheDocument()
    );
    expect(create).toHaveBeenCalledTimes(2);
    expect(create.mock.calls[1][0]).toEqual(create.mock.calls[0][0]);
  });

  it('tries again with the next exchange', async () => {
    create.mockRejectedValueOnce(failure(500));
    renderAssistant();
    openPanel();
    sendInPanel('One');
    await screen.findByText('Not saved');

    answerWith();
    sendInPanel('Two');

    await waitFor(() => expect(append).toHaveBeenCalledOnce());
    expect(create).toHaveBeenCalledTimes(2);
    expect(screen.queryByText('Not saved')).not.toBeInTheDocument();
  });

  it('goes on without saving for a caller who is no PMM user', async () => {
    create.mockRejectedValue(failure(403));
    search.mockRejectedValue(failure(403));
    renderAssistant();
    openPanel();
    sendInPanel('One');

    expect(
      await screen.findByText(
        'Not saved: PMM saves chats only for its own users.'
      )
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Retry' })
    ).not.toBeInTheDocument();

    answerWith(event({ content: 'Second answer.' }, 'stop'));
    sendInPanel('Two');
    expect(await screen.findByText('Second answer.')).toBeInTheDocument();

    press('History');
    expect(
      await screen.findByText('PMM saves chats only for its own users.')
    ).toBeInTheDocument();
  });

  it('saves an answer that failed as far as it got', async () => {
    answerWith(
      event({ content: 'Let me' }, null) +
        `data: ${JSON.stringify({ error: { message: 'gone' } })}\n\n`
    );
    renderAssistant();
    openPanel();
    sendInPanel('Hi');

    await waitFor(() => expect(create).toHaveBeenCalledOnce());
    const [{ messages }] = create.mock.calls[0];
    expect(savedParts(messages)[1]).toEqual([
      expect.objectContaining({ type: 'text', text: 'Let me' }),
      { type: 'text', text: 'The answer failed before its end.' },
    ]);
    expect(messages[1].apiMessages).toBe('[]');
  });
});

describe('the current chat', () => {
  it('goes on answering while the panel is closed', async () => {
    const finish = holdAnswer();
    renderAssistant();
    openPanel();
    sendInPanel('Hi');
    await screen.findByTestId('assistant-live-steps');

    press('Close');
    expect(screen.getByTestId('pmm-assistant')).not.toBeVisible();
    await finish();
    await waitFor(() => expect(create).toHaveBeenCalledOnce());

    openPanel();
    expect(screen.getByTestId('pmm-assistant')).toBeVisible();
    expect(screen.getByText('Done.')).toBeInTheDocument();
    expect(questions()).toHaveLength(1);
  });

  it('comes back after a reload with its blocks and steps, and goes on', async () => {
    restore(block({ value: 42, points: [], step: 15 }), text('An old answer.'));

    expect(await screen.findByText('An old answer.')).toBeInTheDocument();
    expect(get.mock.calls[0][0]).toBe('c1');
    expect(screen.getByRole('group', { name: 'Uptime' })).toHaveTextContent(
      '42'
    );
    press('How this answer was made · 1 step');
    expect(screen.getByTestId('assistant-sources')).toHaveTextContent(
      'Showed a number: Uptime'
    );

    sendInPanel('And now?');
    await answered();

    expect(lastRequest().messages.slice(1)).toEqual([
      { role: 'user', content: 'An old question?' },
      { role: 'assistant', content: 'An old answer.' },
      { role: 'user', content: asked('And now?') },
    ]);
    await waitFor(() => expect(append).toHaveBeenCalledOnce());
    expect(append.mock.calls[0].slice(0, 2)).toEqual([
      'c1',
      expect.objectContaining({ position: 2 }),
    ]);
  });

  it('shows a saved block that it can not draw as a step', async () => {
    restore(block({ value: 'high' }), text('An old answer.'));

    expect(await screen.findByText('An old answer.')).toBeInTheDocument();
    expect(
      screen.queryByRole('group', { name: 'Uptime' })
    ).not.toBeInTheDocument();
    press('How this answer was made · 1 step');
    const steps = screen.getByTestId('assistant-sources');
    expect(steps).toHaveTextContent('Showed a number: Uptime');
    expect(within(steps).queryByRole('link')).not.toBeInTheDocument();
  });

  it('is a new one when the saved one is gone', async () => {
    window.sessionStorage.setItem(STORAGE_KEY, 'c1');
    get.mockRejectedValue(failure(404));
    renderAssistant();
    openPanel();

    expect(await screen.findByRole('textbox')).toBeInTheDocument();
    expect(window.sessionStorage.getItem(STORAGE_KEY)).toBeNull();
  });

  it('says when it could not be loaded, and tries again', async () => {
    window.sessionStorage.setItem(STORAGE_KEY, 'c1');
    get.mockRejectedValueOnce(failure(500));
    renderAssistant();
    openPanel();
    expect(
      await screen.findByText('PMM could not load this chat.')
    ).toBeInTheDocument();

    get.mockResolvedValue({
      conversation: conversation('c1', 'An old question?'),
      messages: savedExchange('An old question?', text('An old answer.')),
    });
    press('Try again');

    expect(await screen.findByText('An old answer.')).toBeInTheDocument();
  });

  it('does not keep a question waiting for a chat that can not be loaded', async () => {
    window.sessionStorage.setItem(STORAGE_KEY, 'c1');
    get.mockRejectedValue(failure(500));
    renderAssistant();

    press('Ask from the page');
    await answered();

    expect(questions()).toEqual([expect.stringContaining('From the page')]);
  });

  it('takes a question from the page', async () => {
    restore(text('An old answer.'));
    await screen.findByText('An old answer.');

    press('Ask from the page');
    await answered();

    expect(questions()).toHaveLength(2);
  });
});

describe('the stop button', () => {
  it('replaces the send button during an answer, which is saved as far as it got', async () => {
    holdAnswer();
    renderAssistant();
    openPanel();
    expect(
      screen.queryByRole('button', { name: 'Stop this answer' })
    ).not.toBeInTheDocument();
    sendInPanel('Hi');
    await screen.findByTestId('assistant-live-steps');

    press('Stop this answer');

    expect(screen.getByRole('textbox')).toHaveFocus();
    expect(
      await screen.findByRole('button', { name: 'Send message' })
    ).toBeInTheDocument();
    expect(questions()).toHaveLength(1);
    await waitFor(() => expect(create).toHaveBeenCalledOnce());
    expect(savedParts(create.mock.calls[0][0].messages)[1]).toEqual([
      expect.objectContaining({ type: 'tool' }),
      { type: 'text', text: 'Stopped before the end.' },
    ]);
  });
});

describe('a new chat', () => {
  it('stops the answer of the old one, and saves that as far as it got', async () => {
    holdAnswer();
    renderAssistant();
    openPanel();
    sendInPanel('Hi');
    await screen.findByTestId('assistant-live-steps');

    press('New chat');

    expect(questions()).toEqual([]);
    await waitFor(() => expect(create).toHaveBeenCalledOnce());
    const [{ messages }] = create.mock.calls[0];
    expect(savedParts(messages)[1]).toEqual([
      expect.objectContaining({ type: 'tool' }),
      { type: 'text', text: 'Stopped before the end.' },
    ]);
    // The new chat is the current one.
    await act(async () => {});
    expect(window.sessionStorage.getItem(STORAGE_KEY)).toBeNull();
  });

  it('takes a question about a problem', async () => {
    restore({
      type: 'tool',
      toolInvocation: {
        toolCallId: 'b1',
        toolName: 'pmm_ui_show_block',
        state: 'output-available',
        input: {},
        output: {
          type: 'problems',
          title: 'Problems',
          limit: 5,
          from: '2026-12-29T10:00:00.000Z',
          to: '2026-12-29T10:00:00.000Z',
          fetchedAt: '2026-12-29T10:00:00.000Z',
          data: {
            problems: [
              { severity: 'warning', source: 'alert', what: 'db1 is slow' },
            ],
            total: 1,
            skipped: [],
          },
        },
      },
    });
    await screen.findByRole('group', { name: 'Problems' });

    press('Investigate: db1 is slow');
    await answered();

    expect(questions()).toEqual([expect.stringContaining('db1 is slow')]);
    await waitFor(() => expect(create).toHaveBeenCalledOnce());
    expect(append).not.toHaveBeenCalled();
  });
});

describe('the history', () => {
  const DAY_MS = 24 * 60 * 60 * 1000;

  const openHistory = async () => {
    search.mockResolvedValue([
      conversation('c1', 'First chat'),
      conversation(
        'c2',
        'Second chat',
        new Date(Date.now() - 20 * DAY_MS).toISOString()
      ),
    ]);
    renderAssistant();
    openPanel();
    press('History');
    await screen.findByText('First chat');
  };

  const openMenu = (title: string, action: string) => {
    press(`Actions for ${title}`);
    fireEvent.click(screen.getByRole('menuitem', { name: action }));
  };

  it('lists the chats by time and opens one', async () => {
    await openHistory();

    expect(
      within(screen.getByRole('region', { name: 'Today' })).getByRole(
        'button',
        { name: /^First chat/ }
      )
    ).toHaveTextContent('0 seconds ago');
    expect(
      within(screen.getByRole('region', { name: 'Older' })).getByRole(
        'button',
        { name: /^Second chat/ }
      )
    ).toHaveTextContent('20 days ago');
    expect(screen.getByRole('searchbox')).toHaveFocus();

    get.mockResolvedValue({
      conversation: conversation('c2', 'Second chat'),
      messages: savedExchange('Second question?', text('An old answer.')),
    });
    press(/^Second chat/);

    expect(await screen.findByText('An old answer.')).toBeInTheDocument();
    expect(get.mock.calls[0][0]).toBe('c2');
    expect(screen.queryByRole('searchbox')).not.toBeInTheDocument();
    expect(screen.getByTestId('pmm-assistant')).toHaveFocus();
    expect(window.sessionStorage.getItem(STORAGE_KEY)).toBe('c2');

    press('History');
    expect(
      await screen.findByRole('button', { name: /^Second chat/ })
    ).toHaveAttribute('aria-current', 'true');
    // The open chat isn't loaded again.
    press(/^Second chat/);
    expect(screen.getByText('An old answer.')).toBeInTheDocument();
    expect(get).toHaveBeenCalledOnce();
  });

  it('searches on the server', async () => {
    await openHistory();
    search.mockResolvedValue([]);

    fireEvent.change(screen.getByRole('searchbox'), {
      target: { value: ' replication ' },
    });

    expect(
      await screen.findByText('No chat matches your search')
    ).toBeInTheDocument();
    expect(search.mock.lastCall?.[0]).toEqual({ search: 'replication' });
  });

  it('says when there are none', async () => {
    renderAssistant();
    openPanel();
    press('History');

    expect(await screen.findByText('No saved chats yet')).toBeInTheDocument();
  });

  it('says when they can not be loaded, and tries again', async () => {
    search.mockRejectedValueOnce(failure(500));
    renderAssistant();
    openPanel();
    press('History');
    expect(
      await screen.findByText('PMM could not load your chats.')
    ).toBeInTheDocument();

    press('Try again');

    expect(await screen.findByText('No saved chats yet')).toBeInTheDocument();
  });

  it('renames a chat', async () => {
    vi.mocked(renameConversation).mockResolvedValue(undefined);
    await openHistory();

    openMenu('First chat', 'Rename');
    const dialog = screen.getByRole('dialog', { name: 'Rename chat' });
    const input = within(dialog).getByRole('textbox', { name: 'Name' });
    expect(input).toHaveValue('First chat');
    fireEvent.change(input, { target: { value: '  ' } });
    expect(within(dialog).getByRole('button', { name: 'Save' })).toBeDisabled();
    fireEvent.change(input, { target: { value: ' Slow db1 ' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));

    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    );
    expect(vi.mocked(renameConversation).mock.calls[0][0]).toEqual({
      conversationId: 'c1',
      title: 'Slow db1',
    });
    expect(search).toHaveBeenCalledTimes(2);
  });

  it('asks before it deletes a chat, and keeps the open one', async () => {
    vi.mocked(deleteConversation).mockReset().mockResolvedValue(undefined);
    window.sessionStorage.setItem(STORAGE_KEY, 'c1');
    get.mockReturnValue(new Promise(() => {}));
    await openHistory();

    openMenu('Second chat', 'Delete');
    expect(
      screen.getByText('Delete "Second chat"? This can\'t be undone.')
    ).toBeInTheDocument();
    expect(deleteConversation).not.toHaveBeenCalled();
    press('Delete');

    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    );
    expect(vi.mocked(deleteConversation).mock.calls[0][0]).toBe('c2');
    expect(window.sessionStorage.getItem(STORAGE_KEY)).toBe('c1');
    await waitFor(() => expect(screen.getByRole('searchbox')).toHaveFocus());
  });

  it('does not save the open chat again after it was deleted', async () => {
    vi.mocked(deleteAllConversations).mockResolvedValue(undefined);
    holdAnswer();
    await openHistory();
    press('Back to the chat');
    sendInPanel('Hi');
    await screen.findByTestId('assistant-live-steps');

    press('History');
    await screen.findByText('First chat');
    press('Delete all chats');
    expect(
      screen.getByText("Delete all your saved chats? This can't be undone.")
    ).toBeInTheDocument();
    search.mockResolvedValue([]);
    fireEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: 'Delete all chats',
      })
    );

    expect(await screen.findByText('No saved chats yet')).toBeInTheDocument();
    expect(deleteAllConversations).toHaveBeenCalledOnce();
    press('Back to the chat');
    expect(questions()).toEqual([]);
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 50));
    });
    expect(create).not.toHaveBeenCalled();
  });
});

describe('a chat that could not be saved', () => {
  const askUnsaved = async () => {
    create.mockRejectedValueOnce(failure(500));
    renderAssistant();
    openPanel();
    sendInPanel('Why is db1 slow?');
    await screen.findByText('Not saved');
  };

  const unsaved = () => screen.queryByRole('region', { name: 'Not saved' });

  it('stays while another chat is open, and is saved once from there', async () => {
    await askUnsaved();

    press('New chat');
    expect(questions()).toEqual([]);
    press('History');
    fireEvent.click(
      within(unsaved()!).getByRole('button', { name: /^Why is db1 slow/ })
    );

    expect(questions()).toEqual([expect.stringContaining('Why is db1 slow?')]);
    expect(screen.getByText('Done.')).toBeInTheDocument();
    expect(get).not.toHaveBeenCalled();
    press('Retry');

    await waitFor(() =>
      expect(screen.queryByText('Not saved')).not.toBeInTheDocument()
    );
    expect(create).toHaveBeenCalledTimes(2);
    expect(create.mock.calls[1][0]).toEqual(create.mock.calls[0][0]);
    expect(window.sessionStorage.getItem(STORAGE_KEY)).toBe(
      create.mock.calls[0][0].conversationId
    );
    press('History');
    await screen.findByText('No saved chats yet');
    expect(unsaved()).not.toBeInTheDocument();
  });

  it('keeps the messages that PMM Server lacks of a chat it has', async () => {
    restore(text('An old answer.'));
    await screen.findByText('An old answer.');
    append.mockRejectedValueOnce(failure(500));
    sendInPanel('And now?');
    await screen.findByText('Not saved');
    search.mockResolvedValue([conversation('c1', 'An old question?')]);

    press('New chat');
    press('History');
    // The list of the saved ones is there, without it.
    await screen.findByRole('button', { name: 'Delete all chats' });
    expect(
      screen.getAllByRole('button', { name: /^An old question/ })
    ).toHaveLength(1);
    press(/^An old question/);

    expect(questions()).toHaveLength(2);
    expect(get).toHaveBeenCalledOnce();
    press('Retry');
    await waitFor(() => expect(append).toHaveBeenCalledTimes(2));
    expect(append.mock.calls[1].slice(0, 2)).toEqual(
      append.mock.calls[0].slice(0, 2)
    );
  });

  it('is forgotten when the user deletes it', async () => {
    vi.mocked(deleteConversation).mockReset();
    await askUnsaved();
    press('New chat');
    press('History');

    press('Actions for Why is db1 slow?');
    expect(
      screen.queryByRole('menuitem', { name: 'Rename' })
    ).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('menuitem', { name: 'Delete' }));
    press('Delete');

    await waitFor(() => expect(unsaved()).not.toBeInTheDocument());
    expect(deleteConversation).not.toHaveBeenCalled();
    expect(create).toHaveBeenCalledOnce();
  });

  it('is forgotten with all the others', async () => {
    vi.mocked(deleteAllConversations).mockReset().mockResolvedValue(undefined);
    await askUnsaved();
    search.mockResolvedValue([conversation('c1', 'First chat')]);
    press('New chat');
    press('History');
    await screen.findByText('First chat');

    press('Delete all chats');
    fireEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: 'Delete all chats',
      })
    );

    await waitFor(() => expect(unsaved()).not.toBeInTheDocument());
  });
});
