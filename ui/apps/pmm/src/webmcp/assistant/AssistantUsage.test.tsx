import { focusManager, QueryClient } from '@tanstack/react-query';
import {
  act,
  fireEvent,
  renderHook,
  screen,
  waitFor,
} from '@testing-library/react';
import {
  createConversation,
  getConversation,
  getMyUsage,
  searchConversations,
} from 'api/assistant';
import { useMyUsage } from 'hooks/api/useAssistant';
import type { AssistantSettings, MyUsage } from 'types/assistant.types';
import { TEST_USER_ADMIN } from 'utils/testStubs';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useDraft } from './investigations/useDraft';
import {
  answered,
  answerWith,
  callTool,
  event,
  openPanel,
  renderAssistant,
  sendInPanel,
  stubResizeObserver,
} from './testUtils';

const settings = vi.hoisted((): Partial<AssistantSettings> => ({}));
vi.mock('api/assistant');
vi.mock(import('hooks/api/useAssistant'), async (importOriginal) => ({
  ...(await importOriginal()),
  useAssistantSettings: () => ({ data: settings }) as never,
}));
vi.mock('hooks/api/useMcp', () => ({ useMcpTools: () => ({ data: [] }) }));
vi.mock('hooks/api/useProblems', () => ({
  useProblems: () => ({
    data: { problems: [], total: 0, skipped: [] },
    dataUpdatedAt: 0,
  }),
}));
vi.mock('../WebMcpTools', () => ({ useWebMcpEnabled: () => true }));

const create = vi.mocked(createConversation);
const getUsage = vi.mocked(getMyUsage);
const executeTool = vi.fn();

const usage = (input: number, output: number, cost?: number) =>
  `data: ${JSON.stringify({
    choices: [],
    usage: {
      prompt_tokens: input,
      completion_tokens: output,
      prompt_tokens_details: { cached_tokens: 12_000 },
      cost,
    },
  })}\n\n`;

const press = (name: string | RegExp) =>
  fireEvent.click(screen.getByRole('button', { name }));

beforeEach(() => {
  window.sessionStorage.clear();
  stubResizeObserver();
  Object.assign(settings, { enabled: true, model: 'm', dailyTokenLimit: 0 });
  create.mockReset().mockResolvedValue(undefined);
  vi.mocked(searchConversations).mockResolvedValue([]);
  getUsage.mockReset();
  executeTool.mockReset().mockResolvedValue('{"text":"","structured":{}}');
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

const ask = () => {
  renderAssistant();
  openPanel();
  sendInPanel('Hi');
};

describe('the tokens of an answer', () => {
  it('show with it, and open to say what they were for', async () => {
    answerWith(
      callTool('pmm_inventory', {}) + usage(12_400, 100, 0.0008),
      event({ content: 'Done.' }, 'stop') + usage(24_500, 500, 0.002)
    );
    ask();
    await answered();

    const line = await screen.findByRole('button', {
      name: '37.5k tokens · $0.0028',
    });
    expect(line).toHaveAttribute('aria-expanded', 'false');
    fireEvent.click(line);

    expect(
      screen.getByText(
        "Input: 36,900 tokens, 24,000 of them from the provider's cache"
      )
    ).toBeInTheDocument();
    expect(screen.getByText('Output: 600 tokens')).toBeInTheDocument();
    expect(screen.queryByText(/did not finish/)).not.toBeInTheDocument();
  });

  it('show without a cost that the provider did not send', async () => {
    answerWith(event({ content: 'Done.' }, 'stop') + usage(12_400, 100));
    ask();
    await answered();

    expect(
      await screen.findByRole('button', { name: '12.5k tokens' })
    ).toBeInTheDocument();
  });

  it.each([
    ['sends none', ''],
    ['counts none', usage(0, 0)],
  ])('do not show when the provider %s', async (_name, sent) => {
    answerWith(event({ content: 'Done.' }, 'stop') + sent);
    ask();
    await answered();

    await waitFor(() => expect(create).toHaveBeenCalledOnce());
    expect(
      screen.queryByRole('button', { name: /tokens/ })
    ).not.toBeInTheDocument();
  });

  it('show as far as they are known after a stop, also in the saved chat', async () => {
    executeTool.mockReturnValue(new Promise(() => {}));
    answerWith(callTool('pmm_inventory', {}) + usage(12_400, 100, 0.0008));
    ask();
    await screen.findByTestId('assistant-live-steps');
    expect(
      screen.queryByRole('button', { name: /tokens/ })
    ).not.toBeInTheDocument();

    press('Stop this answer');
    fireEvent.click(
      await screen.findByRole('button', { name: '12.5k tokens · $0.00080' })
    );
    expect(
      screen.getByText(
        'This answer did not finish, so its last request can be missing here.'
      )
    ).toBeInTheDocument();

    await waitFor(() => expect(create).toHaveBeenCalledOnce());
    const [{ messages }] = create.mock.calls[0];
    vi.mocked(getConversation).mockResolvedValue({
      conversation: {
        conversationId: 'c1',
        title: 'Hi',
        createdAt: '2026-12-30T10:00:00Z',
        updatedAt: '2026-12-30T10:00:00Z',
      },
      messages,
    });
    document.body.replaceChildren();
    window.sessionStorage.setItem('pmm.assistant.conversation', 'c1');
    renderAssistant();
    openPanel();

    expect(
      await screen.findByRole('button', { name: '12.5k tokens · $0.00080' })
    ).toBeInTheDocument();
  });
});

describe('the daily token limit', () => {
  const today = (tokensToday: number, enforced = false): MyUsage => ({
    tokensToday,
    dailyTokenLimit: 200_000,
    enforced,
  });
  const notice = /^You (used|reached)/;

  beforeEach(() => {
    settings.dailyTokenLimit = 200_000;
    vi.useFakeTimers({
      toFake: ['Date'],
      now: Date.parse('2026-12-30T14:00Z'),
    });
  });

  afterEach(() => vi.useRealTimers());

  it('warns a user who is over it, who can go on', async () => {
    getUsage.mockResolvedValue(today(215_400));
    renderAssistant();
    expect(getUsage).not.toHaveBeenCalled();
    openPanel();

    expect(
      await screen.findByText(
        'You used 215k tokens today (UTC). The daily limit is 200k, but you can go on.'
      )
    ).toBeInTheDocument();
    sendInPanel('Hi');
    await answered();
  });

  it.each([
    [
      'America/Buenos_Aires',
      'You reached the daily limit of 200k tokens. PMM answers no more questions until 00:00 UTC (21:00 in your time zone).',
    ],
    [
      'Asia/Tokyo',
      'You reached the daily limit of 200k tokens. PMM answers no more questions until 00:00 UTC (Dec 31, 09:00 in your time zone).',
    ],
    [
      'UTC',
      'You reached the daily limit of 200k tokens. PMM answers no more questions until 00:00 UTC.',
    ],
  ])('tells a user in %s until when it refuses', async (timezone, text) => {
    getUsage.mockResolvedValue(today(200_000, true));
    renderAssistant({ ...TEST_USER_ADMIN, preferences: { timezone } });
    openPanel();

    expect(await screen.findByText(text)).toBeInTheDocument();
  });

  it('is read again after each answer and when the panel opens', async () => {
    getUsage.mockResolvedValue(today(199_999));
    ask();
    await answered();

    await waitFor(() => expect(getUsage).toHaveBeenCalledTimes(2));
    expect(screen.queryByText(notice)).not.toBeInTheDocument();

    press('Close');
    getUsage.mockResolvedValue(today(200_000));
    openPanel();

    expect(await screen.findByText(notice)).toBeInTheDocument();
    expect(getUsage).toHaveBeenCalledTimes(3);
  });

  it('is read again after a draft of an investigation', async () => {
    getUsage.mockResolvedValue(today(0));
    answerWith(event({ content: '{"title":"Slow orders"}' }, 'stop'));
    const { result } = renderHook(
      () => ({ usage: useMyUsage({ enabled: true }), ...useDraft([]) }),
      { wrapper: ({ children }) => wrapWithQueryProvider(children) }
    );

    await waitFor(() => expect(result.current.isDrafting).toBe(false));
    expect(getUsage).toHaveBeenCalledOnce();
    await waitFor(() => expect(getUsage).toHaveBeenCalledTimes(2));
  });

  it('is read again when the user comes back to the tab', async () => {
    getUsage.mockResolvedValue(today(0));
    // The default of the app.
    const client = new QueryClient({
      defaultOptions: { queries: { refetchOnWindowFocus: false } },
    });
    const { result } = renderHook(() => useMyUsage({ enabled: true }), {
      wrapper: ({ children }) => wrapWithQueryProvider(children, client),
    });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));

    act(() => {
      focusManager.setFocused(false);
      focusManager.setFocused(true);
    });
    focusManager.setFocused(undefined);

    await waitFor(() => expect(getUsage).toHaveBeenCalledTimes(2));
  });

  it('shows after a refused question, next to the reason', async () => {
    getUsage.mockResolvedValueOnce(today(199_999, true));
    getUsage.mockResolvedValue(today(200_000, true));
    const refusal =
      'You reached the limit of 200000 tokens per day. The count restarts on 2026-12-31 at 00:00 UTC.';
    vi.stubGlobal(
      'fetch',
      vi.fn(
        async () =>
          new Response(JSON.stringify({ error: { message: refusal } }), {
            status: 429,
          })
      )
    );
    ask();

    expect(await screen.findByText(refusal)).toBeInTheDocument();
    expect(
      await screen.findByText(/PMM answers no more questions until 00:00 UTC/)
    ).toBeInTheDocument();
  });

  it('does not get in the way when it can not be read', async () => {
    getUsage.mockRejectedValue(new Error('failed'));
    ask();
    await answered();

    await waitFor(() => expect(getUsage).toHaveBeenCalledTimes(2));
    expect(screen.queryByText(notice)).not.toBeInTheDocument();
    expect(screen.queryByText('failed')).not.toBeInTheDocument();
  });

  it('is not read while there is none', async () => {
    settings.dailyTokenLimit = 0;
    ask();
    await answered();
    await act(async () => {});

    expect(getUsage).not.toHaveBeenCalled();
  });
});
