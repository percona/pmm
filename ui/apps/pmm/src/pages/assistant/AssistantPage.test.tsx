import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { deleteAllConversations, searchConversations } from 'api/assistant';
import type { Conversation } from 'types/assistant.types';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  AssistantProvider,
  useAssistant,
} from 'webmcp/assistant/assistantContext';
import { AssistantPage } from './AssistantPage';

const assistant = vi.hoisted(() => ({
  available: true as boolean | undefined,
}));
vi.mock('api/assistant');
vi.mock('webmcp/assistant/useAssistantAvailable', () => ({
  useAssistantAvailable: () => assistant.available,
}));
vi.mock('webmcp/assistant/problems/NeedsAttention', () => ({
  NeedsAttention: ({ max }: { max: number }) => <div>{`${max} problems`}</div>,
}));
vi.mock('webmcp/assistant/pins/PinnedBlocks', () => ({
  PinnedBlocks: () => <div>pins</div>,
}));
vi.mock('webmcp/assistant/history/RecentChats', () => ({
  RecentChats: ({ max }: { max: number }) => <div>{`${max} chats`}</div>,
}));
vi.mock('webmcp/assistant/investigations/RecentInvestigations', () => ({
  RecentInvestigations: ({ max }: { max: number }) => (
    <div>{`${max} investigations`}</div>
  ),
}));

const Panel = () => {
  const { open, question } = useAssistant();
  return <output>{open ? question?.prompt : 'closed'}</output>;
};

const renderPage = () =>
  render(
    <TestWrapper>
      <AssistantProvider>
        {wrapWithQueryProvider(<AssistantPage />)}
        <Panel />
      </AssistantProvider>
    </TestWrapper>
  );

describe('AssistantPage', () => {
  beforeEach(() => {
    assistant.available = true;
    vi.mocked(searchConversations).mockReset().mockResolvedValue([]);
  });

  it('opens the panel with the question', () => {
    renderPage();
    const input = screen.getByRole('textbox', { name: 'Ask a question' });
    const button = screen.getByRole('button', { name: 'Ask' });
    expect(button).toBeDisabled();
    expect(screen.getByRole('status')).toHaveTextContent('closed');

    fireEvent.change(input, { target: { value: ' Why is db1 slow? ' } });
    fireEvent.click(button);

    expect(screen.getByRole('status')).toHaveTextContent(/^Why is db1 slow\?$/);
    expect(input).toHaveValue('');
  });

  it('lists problems, the pins, and the last chats and investigations', () => {
    renderPage();

    const sections = ['5 problems', 'pins', '5 chats', '5 investigations'];
    expect(
      screen
        .getAllByText((text) => sections.includes(text))
        .map(({ textContent }) => textContent)
    ).toEqual(sections);
  });

  it('says so when the assistant is off', () => {
    assistant.available = false;
    renderPage();

    expect(
      screen.getByText('PMM Assistant is not available')
    ).toBeInTheDocument();
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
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

  it('claims nothing until PMM Server has answered', () => {
    assistant.available = undefined;
    renderPage();

    expect(
      screen.queryByText('PMM Assistant is not available')
    ).not.toBeInTheDocument();
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
  });
});
