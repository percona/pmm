import type { Conversation } from 'types/assistant.types';
import { expect, it } from 'vitest';
import { groupConversations } from './groupConversations';

const at = (updatedAt: string) =>
  ({ conversationId: updatedAt, updatedAt }) as Conversation;

const now = new Date('2026-12-30T15:00:00Z');

const group = (timezone: string, ...times: string[]) =>
  groupConversations(times.map(at), timezone, now).map(
    ({ title, conversations }) => [
      title,
      ...conversations.map(({ updatedAt }) => updatedAt),
    ]
  );

it('splits by calendar day', () => {
  expect(
    group(
      'UTC',
      // A server clock that is ahead.
      '2026-12-31T00:01:00Z',
      '2026-12-30T00:00:00Z',
      '2026-12-29T23:59:59Z',
      '2026-12-28T10:00:00Z',
      '2026-12-23T00:00:00Z',
      '2026-12-22T23:59:59Z'
    )
  ).toEqual([
    ['Today', '2026-12-31T00:01:00Z', '2026-12-30T00:00:00Z'],
    ['Yesterday', '2026-12-29T23:59:59Z'],
    ['Last 7 days', '2026-12-28T10:00:00Z', '2026-12-23T00:00:00Z'],
    ['Older', '2026-12-22T23:59:59Z'],
  ]);
});

it("uses the user's time zone", () => {
  expect(group('America/New_York', '2026-12-30T04:00:00Z')).toEqual([
    ['Yesterday', '2026-12-30T04:00:00Z'],
  ]);
});
