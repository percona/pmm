import Box from '@mui/material/Box';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import { HttpStatusCode } from 'axios';
import { useSavedConversation } from 'hooks/api/useAssistant';
import { type FC, useEffect, useState } from 'react';
import { AssistantChat } from '../AssistantChat';
import { useAssistant } from '../assistantContext';
import { LoadError } from '../LoadError';
import { statusOf } from './createChatSaver';
import { Messages } from './history.messages';

// The open chat: a new or unsaved one at once, a saved one when PMM Server has sent it.
export const ChatLoader: FC = () => {
  const { chat, unsavedChats, openChat, discardChats, question, ask } =
    useAssistant();
  // A new chat gets its ID later, and an unsaved one has more here than on PMM Server: neither is loaded.
  const [conversationId] = useState(() =>
    unsavedChats.some((unsaved) => unsaved.chat.key === chat.key)
      ? undefined
      : chat.conversationId
  );
  const { data, error, isFetching, refetch } =
    useSavedConversation(conversationId);
  const isGone = statusOf(error) === HttpStatusCode.NotFound;

  useEffect(() => {
    if (isGone) {
      discardChats(conversationId);
    } else if (error && question) {
      // The question doesn't wait for a chat that can't be loaded.
      openChat();
      ask(question.prompt, question);
    }
  }, [isGone, conversationId, error, question, discardChats, openChat, ask]);

  if (!conversationId || data) {
    return <AssistantChat saved={data} />;
  }
  if (error && !isFetching && !isGone) {
    return (
      <Box sx={{ p: 2 }}>
        <LoadError
          message={Messages.chatFailed}
          onRetry={() => void refetch()}
        />
      </Box>
    );
  }
  return (
    <Stack
      role="status"
      aria-label={Messages.loadingChat}
      gap={2}
      sx={{ p: 2 }}
    >
      <Skeleton
        variant="rounded"
        width="60%"
        height={40}
        sx={{ alignSelf: 'flex-end' }}
      />
      <Skeleton variant="rounded" height={120} />
    </Stack>
  );
};
