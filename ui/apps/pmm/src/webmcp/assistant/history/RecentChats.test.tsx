import { fireEvent, render, screen } from '@testing-library/react';
import { searchConversations } from 'api/assistant';
import { AxiosError, type AxiosResponse } from 'axios';
import type { Conversation } from 'types/assistant.types';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { beforeEach, expect, it, vi } from 'vitest';
import { AssistantProvider, useAssistant } from '../assistantContext';
import { RecentChats } from './RecentChats';

vi.mock('api/assistant');

const search = vi.mocked(searchConversations);

const Panel = () => {
  const { open, showHistory, chat } = useAssistant();
  return (
    <output>
      {open ? (showHistory ? 'history' : chat.conversationId) : 'closed'}
    </output>
  );
};

const renderSection = () =>
  render(
    wrapWithQueryProvider(
      <AssistantProvider>
        <RecentChats max={5} />
        <Panel />
      </AssistantProvider>
    )
  );

const panel = () => screen.getAllByRole('status').at(-1);

beforeEach(() => {
  window.sessionStorage.clear();
  search.mockReset().mockResolvedValue([
    {
      conversationId: 'c1',
      title: 'Why is db1 slow?',
      updatedAt: new Date().toISOString(),
    } as Conversation,
  ]);
});

it('opens a chat in the panel', async () => {
  renderSection();

  fireEvent.click(await screen.findByRole('button', { name: /^Why is db1/ }));

  expect(panel()).toHaveTextContent('c1');
  expect(search.mock.calls[0][0]).toEqual({ pageSize: 5 });
});

it('opens the history of the panel', async () => {
  renderSection();

  fireEvent.click(await screen.findByRole('button', { name: 'Show all' }));

  expect(panel()).toHaveTextContent('history');
});

it('says when there are none', async () => {
  search.mockResolvedValue([]);
  renderSection();

  expect(await screen.findByText('No saved chats yet')).toBeInTheDocument();
  expect(
    screen.queryByRole('button', { name: 'Show all' })
  ).not.toBeInTheDocument();
});

it('says when they can not be loaded, and tries again', async () => {
  search.mockRejectedValueOnce(new Error('failed'));
  renderSection();
  expect(
    await screen.findByText('PMM could not load your chats.')
  ).toBeInTheDocument();

  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));

  expect(
    await screen.findByRole('button', { name: /^Why is db1/ })
  ).toBeInTheDocument();
});

it('says that a caller without a PMM user has none', async () => {
  search.mockRejectedValue(
    new AxiosError('failed', undefined, undefined, undefined, {
      status: 403,
    } as AxiosResponse)
  );
  renderSection();

  expect(
    await screen.findByText('PMM saves chats only for its own users.')
  ).toBeInTheDocument();
});
