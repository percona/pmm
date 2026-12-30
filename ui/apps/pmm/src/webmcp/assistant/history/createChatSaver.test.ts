import { appendMessages, createConversation } from 'api/assistant';
import { AxiosError, type AxiosResponse } from 'axios';
import type {
  Conversation,
  ConversationMessage,
  SavedConversation,
} from 'types/assistant.types';
import { beforeEach, expect, it, vi } from 'vitest';
import { createChatSaver } from './createChatSaver';

vi.mock('api/assistant');

const create = vi.mocked(createConversation);
const append = vi.mocked(appendMessages);

const conversation = (conversationId: string, title = 'A title') =>
  ({ conversationId, title }) as Conversation;

const exchange = (n: number) => [
  { role: 'user' as const, parts: `question ${n}`, apiMessages: '[]' },
  { role: 'assistant' as const, parts: `answer ${n}`, apiMessages: '[]' },
];

const saved = (n: number, exchangeId: string): ConversationMessage[] =>
  exchange(n).map((message) => ({ ...message, exchangeId }));

const failure = (status: number) =>
  new AxiosError('failed', undefined, undefined, undefined, {
    status,
  } as AxiosResponse);

const loaded: SavedConversation = {
  conversation: conversation('old', 'My name for it'),
  messages: [...saved(1, 'e1'), ...saved(2, 'e2')],
};

let saving: AbortController;
// The IDs that the saver makes, in order: new-1, new-2...
let made: number;

beforeEach(() => {
  saving = new AbortController();
  made = 0;
  vi.spyOn(crypto, 'randomUUID').mockImplementation(
    () => `new-${++made}` as ReturnType<Crypto['randomUUID']>
  );
  create.mockReset().mockResolvedValue(undefined);
  append.mockReset().mockResolvedValue(undefined);
});

it('creates the conversation with the first exchange and appends the next', async () => {
  const saver = createChatSaver();

  saver.add('q1', exchange(1), 'First');
  await saver.save(saving.signal);
  saver.add('q2', exchange(2), 'Second');
  await saver.save(saving.signal);

  expect(create).toHaveBeenCalledExactlyOnceWith(
    { conversationId: 'new-1', title: 'First', messages: saved(1, 'new-2') },
    saving.signal
  );
  expect(append).toHaveBeenCalledExactlyOnceWith(
    'new-1',
    { position: 2, messages: saved(2, 'new-3') },
    saving.signal
  );
  expect(saver.getConversationId()).toBe('new-1');
});

it('goes on with a loaded conversation after its messages', async () => {
  const saver = createChatSaver(loaded);

  saver.add('q3', exchange(3), 'Third');
  await saver.save(saving.signal);

  expect(create).not.toHaveBeenCalled();
  expect(append).toHaveBeenCalledExactlyOnceWith(
    'old',
    { position: 4, messages: saved(3, 'new-1') },
    saving.signal
  );
});

it('keeps what was not saved for the next time', async () => {
  const saver = createChatSaver();
  create.mockRejectedValueOnce(failure(500));

  saver.add('q1', exchange(1), 'First');
  await expect(saver.save(saving.signal)).rejects.toThrow('failed');
  expect(saver.isCreated()).toBe(false);

  saver.add('q2', exchange(2), 'Second');
  await saver.save(saving.signal);

  // The same IDs: PMM Server can have it, although its answer didn't arrive.
  expect(create).toHaveBeenCalledTimes(2);
  expect(create.mock.calls[1]).toEqual(create.mock.calls[0]);
  expect(create.mock.calls[0][0].conversationId).toBe('new-1');
  expect(append).toHaveBeenCalledExactlyOnceWith(
    'new-1',
    { position: 2, messages: saved(2, 'new-3') },
    saving.signal
  );
  expect(saver.isCreated()).toBe(true);
  expect(saver.getTitle()).toBe('First');
  expect(saver.getMessages()).toEqual([
    ...saved(1, 'new-2'),
    ...saved(2, 'new-3'),
  ]);
});

it('replaces the exchange of a question that was asked again', async () => {
  const saver = createChatSaver(loaded);

  saver.add('q3', exchange(3), '');
  await saver.save(saving.signal);
  saver.add('q3', exchange(4), '');
  await saver.save(saving.signal);

  expect(append).toHaveBeenLastCalledWith(
    'old',
    { position: 4, messages: saved(4, 'new-1') },
    saving.signal
  );
});

it.each([
  ['is gone', 404],
  ['went on in another tab', 409],
])(
  'saves the whole chat again when its conversation %s',
  async (_name, status) => {
    const saver = createChatSaver(loaded);
    append.mockRejectedValueOnce(failure(status));

    saver.add('q3', exchange(3), 'Third');
    await saver.save(saving.signal);

    expect(create).toHaveBeenCalledExactlyOnceWith(
      {
        conversationId: 'new-2',
        title: 'My name for it',
        messages: saved(1, 'e1'),
      },
      saving.signal
    );
    expect(append.mock.calls.slice(1)).toEqual([
      ['new-2', { position: 2, messages: saved(2, 'e2') }, saving.signal],
      ['new-2', { position: 4, messages: saved(3, 'new-1') }, saving.signal],
    ]);
    expect(saver.getConversationId()).toBe('new-2');
  }
);

it('starts over once, then gives up', async () => {
  const saver = createChatSaver(loaded);
  append.mockRejectedValue(failure(404));

  saver.add('q3', exchange(3), 'Third');

  await expect(saver.save(saving.signal)).rejects.toThrow('failed');
  expect(create).toHaveBeenCalledOnce();
});

it('does not save a chat again that the user deleted', async () => {
  const saver = createChatSaver(loaded);
  append.mockImplementationOnce(async () => {
    saving.abort();
    throw failure(404);
  });

  saver.add('q3', exchange(3), 'Third');
  await saver.save(saving.signal);
  await saver.save(saving.signal);

  expect(append).toHaveBeenCalledOnce();
  expect(create).not.toHaveBeenCalled();
});
