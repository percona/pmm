import {
  createContext,
  type FC,
  type PropsWithChildren,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
} from 'react';
import { safeSessionStorage } from 'utils/storage.utils';
import type { ChatSaver } from './history/createChatSaver';

// Only the ID: a reload reads the chat itself from PMM Server again.
const CONVERSATION_KEY = 'pmm.assistant.conversation';

export interface Chat {
  // Tells the chats of this tab apart.
  key: number;
  // Its ID on PMM Server, once it is saved there.
  conversationId?: string;
  // Aborted when the user deletes the chat, so that it isn't saved again.
  saving: AbortController;
}

// A chat with exchanges that are not on PMM Server. It stays in this tab until they are, also when another chat opens.
export interface UnsavedChat {
  chat: Chat;
  saver: ChatSaver;
  // Why the last try failed; missing while one runs.
  error?: Error;
}

interface Question {
  prompt: string;
  // Starts a chat of its own, unless the open one is still empty.
  newChat?: boolean;
  // Asks for the answer as a page.
  asPage?: boolean;
}

interface AssistantContextValue {
  open: boolean;
  setOpen: (open: boolean) => void;
  showHistory: boolean;
  setShowHistory: (show: boolean) => void;
  // The chat that the panel shows, also while the panel is closed.
  chat: Chat;
  // Opens the panel with a saved or unsaved chat, or with a new one.
  openChat: (conversationId?: string) => void;
  unsavedChats: UnsavedChat[];
  keepUnsaved: (unsaved: UnsavedChat) => void;
  chatSaved: (chat: Chat) => void;
  // Forgets a deleted chat, or all of them. A new one takes the place of the open one.
  discardChats: (conversationId?: string) => void;
  // Opens the panel and asks there.
  ask: (prompt: string, options?: { asPage?: boolean }) => void;
  // For a question about another subject than the open chat.
  askInNewChat: (prompt: string, options?: { asPage?: boolean }) => void;
  // The question that the chat has still to take.
  question?: Question;
  clearQuestion: () => void;
}

let lastKey = 0;

const createChat = (conversationId?: string): Chat => ({
  key: ++lastKey,
  conversationId,
  saving: new AbortController(),
});

const AssistantContext = createContext<AssistantContextValue>({
  open: false,
  setOpen: () => {},
  showHistory: false,
  setShowHistory: () => {},
  chat: { key: 0, saving: new AbortController() },
  openChat: () => {},
  unsavedChats: [],
  keepUnsaved: () => {},
  chatSaved: () => {},
  discardChats: () => {},
  ask: () => {},
  askInNewChat: () => {},
  clearQuestion: () => {},
});

export const useAssistant = () => useContext(AssistantContext);

export const AssistantProvider: FC<PropsWithChildren> = ({ children }) => {
  const [open, setOpen] = useState(false);
  const [showHistory, setShowHistory] = useState(false);
  const [question, setQuestion] = useState<Question>();
  const [chat, setChat] = useState(() =>
    createChat(safeSessionStorage.getItem(CONVERSATION_KEY) ?? undefined)
  );
  const [unsavedChats, setUnsavedChats] = useState<UnsavedChat[]>([]);
  const { conversationId } = chat;

  useEffect(() => {
    if (conversationId) {
      safeSessionStorage.setItem(CONVERSATION_KEY, conversationId);
    } else {
      safeSessionStorage.removeItem(CONVERSATION_KEY);
    }
  }, [conversationId]);

  const openChat = useCallback(
    (conversationId?: string) => {
      const unsaved = unsavedChats.find(
        ({ saver }) => saver.getConversationId() === conversationId
      );
      setChat((chat) => {
        const isOpen =
          conversationId !== undefined &&
          (chat.conversationId === conversationId ||
            chat.key === unsaved?.chat.key);
        return isOpen ? chat : (unsaved?.chat ?? createChat(conversationId));
      });
      setQuestion(undefined);
      setShowHistory(false);
      setOpen(true);
    },
    [unsavedChats]
  );

  // The open chat gets its ID once PMM Server has it, also when a later exchange could not be saved.
  const updateChat = useCallback(
    (saved: Chat) =>
      setChat((chat) =>
        chat.key === saved.key && chat.conversationId !== saved.conversationId
          ? saved
          : chat
      ),
    []
  );

  const keepUnsaved = useCallback(
    (unsaved: UnsavedChat) => {
      setUnsavedChats((all) => [
        ...all.filter(({ chat }) => chat.key !== unsaved.chat.key),
        unsaved,
      ]);
      updateChat(unsaved.chat);
    },
    [updateChat]
  );

  const chatSaved = useCallback(
    (saved: Chat) => {
      setUnsavedChats((all) =>
        all.filter(({ chat }) => chat.key !== saved.key)
      );
      updateChat(saved);
    },
    [updateChat]
  );

  const discardChats = useCallback(
    (conversationId?: string) => {
      const discarded = [
        ...unsavedChats
          .filter(
            ({ saver }) =>
              !conversationId || saver.getConversationId() === conversationId
          )
          .map(({ chat }) => chat),
        ...(!conversationId || chat.conversationId === conversationId
          ? [chat]
          : []),
      ];
      discarded.forEach(({ saving }) => saving.abort());
      const keys = new Set(discarded.map(({ key }) => key));
      setUnsavedChats((all) => all.filter(({ chat }) => !keys.has(chat.key)));
      setChat((chat) => (keys.has(chat.key) ? createChat() : chat));
    },
    [chat, unsavedChats]
  );

  const askQuestion = useCallback((question: Question) => {
    setQuestion(question);
    setShowHistory(false);
    setOpen(true);
  }, []);
  const ask = useCallback(
    (prompt: string, options?: { asPage?: boolean }) =>
      askQuestion({ prompt, asPage: options?.asPage }),
    [askQuestion]
  );
  const askInNewChat = useCallback(
    (prompt: string, options?: { asPage?: boolean }) =>
      askQuestion({ prompt, newChat: true, asPage: options?.asPage }),
    [askQuestion]
  );
  const clearQuestion = useCallback(() => setQuestion(undefined), []);

  const value = useMemo(
    () => ({
      open,
      setOpen,
      showHistory,
      setShowHistory,
      chat,
      openChat,
      unsavedChats,
      keepUnsaved,
      chatSaved,
      discardChats,
      ask,
      askInNewChat,
      question,
      clearQuestion,
    }),
    [
      open,
      showHistory,
      chat,
      openChat,
      unsavedChats,
      keepUnsaved,
      chatSaved,
      discardChats,
      ask,
      askInNewChat,
      question,
      clearQuestion,
    ]
  );

  return (
    <AssistantContext.Provider value={value}>
      {children}
    </AssistantContext.Provider>
  );
};
