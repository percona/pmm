import { appendMessages, createConversation } from 'api/assistant';
import { HttpStatusCode, isAxiosError } from 'axios';
import type {
  ConversationMessage,
  SavedConversation,
} from 'types/assistant.types';

export const statusOf = (error: unknown) =>
  isAxiosError(error) ? error.response?.status : undefined;

// The conversation is gone, or another tab continued it.
const isTaken = (error: unknown) => {
  const status = statusOf(error);
  return (
    status === HttpStatusCode.NotFound || status === HttpStatusCode.Conflict
  );
};

interface Exchange {
  questionId?: string;
  messages: ConversationMessage[];
  saved: boolean;
}

// Holds the exchanges of one chat as PMM Server should have them, and sends those that it doesn't have yet.
// The IDs are made here, so that PMM Server saves once what it gets twice, such as after a lost response.
export const createChatSaver = (loaded?: SavedConversation) => {
  let conversationId =
    loaded?.conversation.conversationId ?? crypto.randomUUID();
  let created = !!loaded;
  let title = loaded?.conversation.title ?? '';
  const exchanges: Exchange[] = [];
  for (let i = 0; i < (loaded?.messages.length ?? 0); i += 2) {
    exchanges.push({
      messages: loaded?.messages.slice(i, i + 2) ?? [],
      saved: true,
    });
  }

  const send = async (index: number, signal: AbortSignal) => {
    const { messages } = exchanges[index];
    if (!created) {
      await createConversation({ conversationId, title, messages }, signal);
      created = true;
      return;
    }
    const position = exchanges
      .slice(0, index)
      .reduce((count, exchange) => count + exchange.messages.length, 0);
    await appendMessages(conversationId, { position, messages }, signal);
  };

  return {
    getConversationId: () => conversationId,
    // Whether PMM Server has the conversation, maybe without its last exchanges.
    isCreated: () => created,
    getTitle: () => title,
    getMessages: () => exchanges.flatMap(({ messages }) => messages),

    // A question that was asked again after a failed answer replaces that exchange.
    add: (
      questionId: string,
      messages: Omit<ConversationMessage, 'exchangeId'>[],
      defaultTitle: string
    ) => {
      title ||= defaultTitle;
      const asked = exchanges.findIndex(
        (exchange) => exchange.questionId === questionId
      );
      const exchangeId =
        exchanges[asked]?.messages[0].exchangeId ?? crypto.randomUUID();
      exchanges[asked < 0 ? exchanges.length : asked] = {
        questionId,
        messages: messages.map((message) => ({ ...message, exchangeId })),
        saved: false,
      };
    },

    save: async (signal: AbortSignal) => {
      let startedOver = false;
      for (;;) {
        const index = exchanges.findIndex(({ saved }) => !saved);
        if (index < 0 || signal.aborted) {
          return;
        }
        const exchange = exchanges[index];
        try {
          await send(index, signal);
          exchange.saved = true;
        } catch (error) {
          if (signal.aborted) {
            return;
          }
          if (!created || startedOver || !isTaken(error)) {
            throw error;
          }
          // Saved again as a new conversation, from its start.
          startedOver = true;
          conversationId = crypto.randomUUID();
          created = false;
          exchanges.forEach((other) => {
            other.saved = false;
          });
        }
      }
    },
  };
};

export type ChatSaver = ReturnType<typeof createChatSaver>;
