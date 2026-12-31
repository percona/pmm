import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { deleteAllConversations, searchConversations } from 'api/assistant';
import type { Conversation } from 'types/assistant.types';
import { wrapWithQueryProvider, wrapWithSettings } from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AssistantProvider } from 'webmcp/assistant/assistantContext';
import { AssistantPage } from './AssistantPage';

const assistant = vi.hoisted(() => ({
  available: true as boolean | undefined,
}));
vi.mock('api/assistant');
vi.mock('webmcp/assistant/useAssistantAvailable', () => ({
  useAssistantAvailable: () => assistant.available,
}));
vi.mock('pages/home/ask/AskBox', () => ({ AskBox: () => <div>ask</div> }));
vi.mock('./alerts/FiringAlerts', () => ({
  FiringAlerts: ({ max }: { max: number }) => <div>{`${max} alerts`}</div>,
}));
vi.mock('./SavedPages', () => ({
  SavedPages: ({ max }: { max: number }) => <div>{`${max} pages`}</div>,
}));
vi.mock('webmcp/assistant/history/RecentChats', () => ({
  RecentChats: ({ max }: { max: number }) => <div>{`${max} chats`}</div>,
}));
vi.mock('webmcp/assistant/investigations/RecentInvestigations', () => ({
  RecentInvestigations: ({ max }: { max: number }) => (
    <div>{`${max} investigations`}</div>
  ),
}));

const renderPage = ({ mcpEnabled = true, alertingEnabled = true } = {}) =>
  render(
    <TestWrapper>
      <AssistantProvider>
        {wrapWithQueryProvider(
          wrapWithSettings(<AssistantPage />, {
            settings: { mcpEnabled, alertingEnabled },
          })
        )}
      </AssistantProvider>
    </TestWrapper>
  );

const SECTIONS = ['ask', '5 alerts', '5 pages', '5 investigations', '5 chats'];
const sections = () =>
  screen
    .getAllByText((text) => SECTIONS.includes(text))
    .map(({ textContent }) => textContent);

describe('AssistantPage', () => {
  beforeEach(() => {
    assistant.available = true;
    vi.mocked(searchConversations).mockReset().mockResolvedValue([]);
  });

  it('has the Ask box and what is saved, and says where the rest is', () => {
    renderPage();

    expect(sections()).toEqual(SECTIONS);
    expect(screen.getByRole('link', { name: 'Home page' })).toHaveAttribute(
      'href',
      '/home'
    );
  });

  it('names no Home page where PMM has none', () => {
    renderPage({ mcpEnabled: false });

    expect(
      screen.queryByRole('link', { name: 'Home page' })
    ).not.toBeInTheDocument();
  });

  it('has no alerts while alerting is off', () => {
    renderPage({ alertingEnabled: false });

    expect(sections()).toEqual([
      'ask',
      '5 pages',
      '5 investigations',
      '5 chats',
    ]);
  });

  it('keeps the pages and investigations when the assistant is off', () => {
    assistant.available = false;
    renderPage();

    expect(sections()).toEqual(['ask', '5 pages', '5 investigations']);
  });

  it('can still delete the chats when the assistant is off', async () => {
    assistant.available = false;
    vi.mocked(searchConversations)
      .mockResolvedValueOnce([{ conversationId: 'c1' } as Conversation])
      .mockResolvedValue([]);
    vi.mocked(deleteAllConversations).mockResolvedValue(undefined);
    renderPage();

    fireEvent.click(
      await screen.findByRole('button', { name: 'Delete all chats' })
    );
    const dialog = await screen.findByRole('dialog');
    expect(deleteAllConversations).not.toHaveBeenCalled();
    fireEvent.click(
      within(dialog).getByRole('button', { name: 'Delete all chats' })
    );

    await waitFor(() =>
      expect(screen.queryByText(/^PMM still has your chats/)).toBeNull()
    );
    expect(deleteAllConversations).toHaveBeenCalledOnce();
  });

  it('says nothing about chats until PMM Server has answered', () => {
    assistant.available = undefined;
    renderPage();

    expect(sections()).toEqual(['ask', '5 pages', '5 investigations']);
    expect(searchConversations).not.toHaveBeenCalled();
  });
});
