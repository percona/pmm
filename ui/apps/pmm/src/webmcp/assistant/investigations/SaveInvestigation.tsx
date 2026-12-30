import BookmarkAddOutlined from '@mui/icons-material/BookmarkAddOutlined';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import {
  chatSelectors,
  type ChatMessage,
  useChatStatus,
  useChatStore,
  useMessageContentTabIndex,
  useMessageContext,
  useMessageIds,
} from '@mui/x-chat/headless';
import { useInvestigations } from 'hooks/api/useAssistant';
import { INVESTIGATIONS_PATH } from 'lib/constants';
import { type FC, type SyntheticEvent, useState } from 'react';
import { useAssistant } from '../assistantContext';
import { PathLink } from '../blocks/PathLink';
import { answerData } from '../history/modelHistory';
import { isRestored } from '../history/savedMessages';
import { Messages } from './investigations.messages';
import { SaveInvestigationDialog } from './SaveInvestigationDialog';

const stop = (event: SyntheticEvent) => event.stopPropagation();

// Under the last answer of a chat, once it is complete.
export const SaveInvestigation: FC = () => {
  const { message } = useMessageContext();
  const { isStreaming } = useChatStatus();
  const isLast = useMessageIds().at(-1) === message?.id;
  const store = useChatStore();
  const tabIndex = useMessageContentTabIndex();
  const [messages, setMessages] = useState<ChatMessage[]>();
  const [newId, setNewId] = useState<string>();
  const { chat } = useAssistant();
  const { data: own, isLoading } = useInvestigations(
    { scope: 'mine' },
    {
      enabled:
        !!chat.conversationId && isLast && !!message && isRestored(message),
    }
  );
  // Saved before this chat was opened again, with this answer in it.
  const saved = own?.investigations.find(
    ({ conversationId, createdAt }) =>
      isLast &&
      conversationId === chat.conversationId &&
      message?.createdAt !== undefined &&
      Date.parse(createdAt) >= Date.parse(message.createdAt)
  );
  const savedId = newId ?? saved?.investigationId;

  if (savedId) {
    return (
      <PathLink
        path={`${INVESTIGATIONS_PATH}/${savedId}`}
        variant="caption"
        tabIndex={tabIndex}
      >
        {Messages.openSaved}
      </PathLink>
    );
  }
  if (
    !message ||
    !isLast ||
    isStreaming ||
    isLoading ||
    !answerData(message).apiMessages?.length
  ) {
    return null;
  }
  return (
    <>
      <Button
        size="small"
        startIcon={<BookmarkAddOutlined />}
        tabIndex={tabIndex}
        onClick={() => setMessages(chatSelectors.messages(store.state))}
        sx={{ alignSelf: 'flex-start' }}
      >
        {Messages.save}
      </Button>
      {messages && (
        // React passes events of the dialog on to the chat, which moves between its messages with the arrow keys.
        <Box
          component="span"
          onKeyDown={stop}
          onFocus={stop}
          onBlur={stop}
          sx={{ display: 'contents' }}
        >
          <SaveInvestigationDialog
            messages={messages}
            onSaved={({ investigationId }) => {
              setMessages(undefined);
              setNewId(investigationId);
            }}
            onClose={() => setMessages(undefined)}
          />
        </Box>
      )}
    </>
  );
};
