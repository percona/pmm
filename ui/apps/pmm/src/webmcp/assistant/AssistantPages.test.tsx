import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import {
  createConversation,
  createPage,
  getConversation,
  getPage,
  updatePage,
} from 'api/assistant';
import { getMetricsDatasourceUid, queryInstant, queryRange } from 'api/metrics';
import { SnackbarProvider } from 'notistack';
import { TEST_USER_ADMIN } from 'utils/testStubs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { failure, PAGE } from './pages/testPage';
import {
  answered,
  answerWith,
  asked,
  callTool,
  openPanel,
  questions,
  renderAssistant,
  sendInPanel,
  stubResizeObserver,
} from './testUtils';

vi.mock('api/assistant');
vi.mock('api/metrics');
vi.mock(import('hooks/api/useAssistant'), async (importOriginal) => ({
  ...(await importOriginal()),
  useAssistantSettings: () =>
    ({ data: { enabled: true, model: 'm' } }) as never,
}));
vi.mock('hooks/api/useMcp', () => ({ useMcpTools: () => ({ data: [] }) }));
vi.mock('hooks/api/useProblems', () => ({
  useProblems: () => ({
    data: { problems: [], total: 0, skipped: [] },
    dataUpdatedAt: Date.now(),
  }),
}));
vi.mock('../WebMcpTools', () => ({ useWebMcpEnabled: () => true }));

const VERSION = 'p1-3';
const PAGE_PATH = '/assistant/pages/p1';
const UP = { type: 'stat', title: 'Uptime', query: 'up' };
const NEW_PAGE = {
  title: 'Overview',
  blocks: [{ type: 'text', text: 'All good.' }, UP],
};

const create = vi.mocked(createPage);
const update = vi.mocked(updatePage);

const lastMessages = () =>
  (
    JSON.parse(vi.mocked(fetch).mock.lastCall?.[1]?.body as string) as {
      messages: { role: string; content: string }[];
    }
  ).messages;

const path = () => screen.getByTestId('location-probe').textContent;

beforeEach(() => {
  window.sessionStorage.clear();
  stubResizeObserver();
  vi.resetAllMocks();
  vi.mocked(getMetricsDatasourceUid).mockResolvedValue('uid1');
  vi.mocked(queryRange).mockResolvedValue([]);
  vi.mocked(queryInstant).mockResolvedValue([{ labels: {}, value: 42 }]);
  vi.mocked(getPage).mockResolvedValue(PAGE);
  create.mockImplementation(async ({ title, content }) => ({
    ...PAGE,
    title,
    content,
  }));
  update.mockImplementation(async ({ title, content, revision }) => ({
    ...PAGE,
    title: title ?? PAGE.title,
    content: content ?? PAGE.content,
    revision: revision + 1,
  }));
  Object.defineProperty(document, 'modelContext', {
    value: { getTools: async () => [], executeTool: vi.fn() },
    configurable: true,
  });
});

afterEach(() => {
  vi.unstubAllGlobals();
  Reflect.deleteProperty(document, 'modelContext');
});

describe('a page that the assistant makes', () => {
  it('opens in the tab, and shows as a card and as a step', async () => {
    answerWith(callTool('pmm_ui_create_page', NEW_PAGE));
    renderAssistant();
    openPanel();
    sendInPanel('Make a page');
    await answered();

    await waitFor(() => expect(path()).toBe(PAGE_PATH));
    expect(screen.getByText('Overview')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open the page' })).toHaveAttribute(
      'href',
      PAGE_PATH
    );
    expect(
      screen.queryByRole('button', { name: 'Open as page' })
    ).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /How this answer/ }));
    expect(screen.getByTestId('assistant-sources')).toHaveTextContent(
      'Made a page: Overview'
    );
  });

  it('names the chat that it comes from, also before that chat is saved', async () => {
    answerWith(callTool('pmm_ui_create_page', NEW_PAGE));
    renderAssistant();
    openPanel();
    sendInPanel('Make a page');
    await answered();
    await waitFor(() => expect(createConversation).toHaveBeenCalled());

    expect(create.mock.calls[0][0].conversationId).toBe(
      vi.mocked(createConversation).mock.calls[0][0].conversationId
    );
  });

  it('shows one card for a page that the same answer changed again', async () => {
    render(<SnackbarProvider />);
    answerWith(
      callTool('pmm_ui_create_page', NEW_PAGE),
      callTool('pmm_ui_edit_page', { version: VERSION, title: 'Better' })
    );
    const answer = vi.mocked(fetch).getMockImplementation()!;
    vi.mocked(fetch).mockImplementation(async (...request) => {
      if (create.mock.calls.length > 0) {
        await waitFor(() => expect(path()).toBe(PAGE_PATH));
      }
      return answer(...request);
    });
    renderAssistant();
    openPanel();
    sendInPanel('Make a page');
    await answered();

    expect(screen.getByText('Better')).toBeInTheDocument();
    expect(screen.queryByText('Overview')).not.toBeInTheDocument();
  });

  it('shows its card again in a saved chat', async () => {
    window.sessionStorage.setItem('pmm.assistant.conversation', 'c1');
    const toolInvocation = {
      toolCallId: 't1',
      toolName: 'pmm_ui_create_page',
      state: 'output-available',
      output: { page_id: 'p1', title: 'Overview' },
    };
    const message = { exchangeId: 'e1', apiMessages: '[]' };
    vi.mocked(getConversation).mockResolvedValue({
      conversation: {
        conversationId: 'c1',
        title: 'Old',
        createdAt: PAGE.createdAt,
        updatedAt: PAGE.updatedAt,
      },
      messages: [
        {
          ...message,
          role: 'user',
          parts: JSON.stringify([{ type: 'text', text: 'Make a page' }]),
        },
        {
          ...message,
          role: 'assistant',
          parts: JSON.stringify([{ type: 'tool', toolInvocation }]),
        },
      ],
    });
    renderAssistant();
    openPanel();

    expect(
      await screen.findByRole('link', { name: 'Open the page' })
    ).toHaveAttribute('href', PAGE_PATH);
    expect(screen.getByText('Overview')).toBeInTheDocument();
  });
});

describe('a page that the assistant changes', () => {
  const change = async () => {
    render(<SnackbarProvider />);
    answerWith(
      callTool('pmm_ui_edit_page', {
        version: VERSION,
        title: 'Better',
        remove: ['b2'],
      })
    );
    renderAssistant(TEST_USER_ADMIN, PAGE_PATH);
    openPanel();
    sendInPanel('Rename it');
    await answered();
  };

  it('is the one that is open, and the user can take the change back', async () => {
    await change();
    expect(update).toHaveBeenCalledWith(
      expect.objectContaining({ pageId: 'p1', revision: 3, title: 'Better' })
    );

    fireEvent.click(await screen.findByRole('button', { name: 'Undo' }));

    await waitFor(() =>
      expect(update).toHaveBeenLastCalledWith(
        {
          pageId: 'p1',
          revision: 4,
          title: PAGE.title,
          content: PAGE.content,
        },
        expect.anything()
      )
    );
  });

  it('says so when the change can not be taken back', async () => {
    await change();
    update.mockRejectedValue(failure(409));

    fireEvent.click(await screen.findByRole('button', { name: 'Undo' }));

    expect(
      await screen.findByText(/^This page changed in the meantime\./)
    ).toBeInTheDocument();
  });
});

it('asks for a page without a word about it in the chat', async () => {
  answerWith();
  renderAssistant();
  fireEvent.click(screen.getByRole('button', { name: 'Ask for a page' }));
  await answered();

  expect(lastMessages().at(-1)).toEqual({
    role: 'user',
    content: asked('How is db1?', '(Answer with a page.)'),
  });
  expect(questions()).toEqual([expect.stringContaining('How is db1?')]);
  expect(questions()[0]).not.toContain('page');
});

describe('Open as page', () => {
  const answerWithBlock = async () => {
    answerWith(callTool('pmm_ui_show_block', UP));
    renderAssistant();
    openPanel();
    sendInPanel('How long is db1 up?');
    await answered();
  };

  it('makes a page from an answer without the model, and opens it', async () => {
    await answerWithBlock();
    const requests = vi.mocked(fetch).mock.calls.length;

    fireEvent.click(screen.getByRole('button', { name: 'Open as page' }));

    await waitFor(() => expect(path()).toBe(PAGE_PATH));
    const [{ title, content }] = create.mock.calls[0];
    expect(title).toBe('How long is db1 up?');
    expect(JSON.parse(content)).toMatchObject({
      range: '1h',
      blocks: [UP, { type: 'text', text: 'Done.' }],
    });
    expect(vi.mocked(fetch).mock.calls).toHaveLength(requests);
    expect(
      await screen.findByRole('link', { name: 'Open the page' })
    ).toHaveAttribute('href', PAGE_PATH);
  });

  it('says why PMM could not save the page', async () => {
    render(<SnackbarProvider />);
    create.mockRejectedValue(failure(400, 'You have 100 pages.'));
    await answerWithBlock();

    fireEvent.click(screen.getByRole('button', { name: 'Open as page' }));

    expect(
      await screen.findByText(
        'PMM could not save the page: You have 100 pages.'
      )
    ).toBeInTheDocument();
    expect(path()).toBe('/');
  });

  it('is only under an answer with a block', async () => {
    answerWith();
    renderAssistant();
    openPanel();
    sendInPanel('How is db1?');
    await answered();

    expect(
      screen.queryByRole('button', { name: 'Open as page' })
    ).not.toBeInTheDocument();
  });
});
