import { useAssistant } from '../assistantContext';

// The ID of the open chat, also of one that PMM Server doesn't have yet.
export const useConversationId = () => {
  const { chat, unsavedChats } = useAssistant();
  const unsaved = unsavedChats.find((other) => other.chat.key === chat.key);
  return unsaved?.saver.getConversationId() ?? chat.conversationId;
};
