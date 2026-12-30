import type { ChatOnFinish } from '@mui/x-chat/headless';
import { useMutation } from '@tanstack/react-query';
import { useRefreshConversations } from 'hooks/api/useAssistant';
import { useCallback, useState } from 'react';
import type { SavedConversation } from 'types/assistant.types';
import { type Chat, useAssistant } from '../assistantContext';
import { createChatSaver } from './createChatSaver';
import { Messages } from './history.messages';
import { answerData, textOf } from './modelHistory';
import { titleOf, toChatMessages, toSavedExchange } from './savedMessages';

// Saves each exchange of the open chat once its answer ends, also after the user left that chat.
export const useChatSaver = (loaded?: SavedConversation) => {
  const { chat, unsavedChats, keepUnsaved, chatSaved } = useAssistant();
  const refreshConversations = useRefreshConversations();
  const [{ key, saving }] = useState(chat);
  const unsaved = unsavedChats.find(({ chat }) => chat.key === key);
  const [saver] = useState(() => unsaved?.saver ?? createChatSaver(loaded));
  const [initialMessages] = useState(() => toChatMessages(saver.getMessages()));

  const toChat = useCallback(
    (): Chat => ({
      key,
      saving,
      conversationId: saver.isCreated() ? saver.getConversationId() : undefined,
    }),
    [key, saving, saver]
  );

  const { mutate } = useMutation({
    mutationFn: () => saver.save(saving.signal),
    // One at a time, in order.
    scope: { id: `assistant:save:${key}` },
    // Without a network it fails now, instead of waiting with nothing to show for it.
    networkMode: 'always',
    onSettled: (_, error) => {
      if (error) {
        keepUnsaved({ chat: toChat(), saver, error });
      } else {
        chatSaved(toChat());
      }
      void refreshConversations();
    },
  });
  const save = useCallback(() => {
    keepUnsaved({ chat: toChat(), saver });
    mutate();
  }, [keepUnsaved, toChat, saver, mutate]);

  const onFinish = useCallback<ChatOnFinish>(
    ({ message, messages, isAbort, isError }) => {
      const { questionId } = answerData(message);
      const question = messages.find(({ id }) => id === questionId);
      // A deleted chat isn't saved again.
      if (!question || saving.signal.aborted) {
        return;
      }
      const note =
        (isAbort && Messages.stopped) ||
        (isError && Messages.answerFailed) ||
        undefined;
      saver.add(
        question.id,
        toSavedExchange(question, message, note),
        titleOf(textOf(question))
      );
      save();
    },
    [save, saver, saving]
  );

  return {
    initialMessages,
    onFinish,
    saveError: unsaved?.error,
    save,
    getConversationId: saver.getConversationId,
  };
};
