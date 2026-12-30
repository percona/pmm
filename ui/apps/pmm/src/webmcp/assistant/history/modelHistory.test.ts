import type { ChatMessage } from '@mui/x-chat/headless';
import { expect, it } from 'vitest';
import type { ApiMessage } from '../chatCompletionsAdapter';
import { LEFT_OUT, toModelHistory } from './modelHistory';

const LONG = 'x'.repeat(201);

// A question answered with one long and one short tool result.
const exchange = (n: number, long = LONG): ApiMessage[] => [
  { role: 'user', content: `question ${n}` },
  {
    role: 'assistant',
    content: null,
    tool_calls: ['a', 'b'].map((id) => ({
      id: `${n}${id}`,
      type: 'function',
      function: { name: 'pmm_inventory', arguments: '{}' },
    })),
  },
  { role: 'tool', tool_call_id: `${n}a`, content: long },
  { role: 'tool', tool_call_id: `${n}b`, content: 'short' },
  { role: 'assistant', content: `answer ${n}` },
];

const answer = (metadata?: object): ChatMessage => ({
  id: 'a',
  role: 'assistant',
  parts: [],
  metadata,
});

it('leaves out the long tool results of all but the last two exchanges, and keeps every message', () => {
  const messages = [1, 2, 3, 4].map((n) =>
    answer({ apiMessages: exchange(n) })
  );

  expect(toModelHistory(messages)).toEqual([
    ...exchange(1, LEFT_OUT),
    ...exchange(2, LEFT_OUT),
    ...exchange(3),
    ...exchange(4),
  ]);
});

it('skips questions, and answers that did not finish', () => {
  const messages = [
    { ...answer(), role: 'user' as const },
    answer({ apiMessages: exchange(1) }),
    answer({ questionId: 'q' }),
    answer({ apiMessages: [] }),
    answer(),
  ];

  expect(toModelHistory(messages)).toEqual(exchange(1));
});
