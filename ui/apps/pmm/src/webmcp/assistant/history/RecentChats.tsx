import Button from '@mui/material/Button';
import List from '@mui/material/List';
import Typography from '@mui/material/Typography';
import { useConversations } from 'hooks/api/useAssistant';
import type { FC } from 'react';
import { useAssistant } from '../assistantContext';
import { Section } from '../Section';
import { ConversationItem } from './ConversationItem';
import { ConversationsError } from './ConversationsError';
import { ConversationsLoading } from './ConversationsLoading';
import { Messages } from './history.messages';

// The user's last chats; the rest are in the panel's history.
export const RecentChats: FC<{ max: number }> = ({ max }) => {
  const { setOpen, setShowHistory } = useAssistant();
  const { data, error, refetch } = useConversations({ pageSize: max });

  if (!data) {
    return (
      <Section title={Messages.recent}>
        {error ? (
          <ConversationsError error={error} onRetry={() => void refetch()} />
        ) : (
          <ConversationsLoading />
        )}
      </Section>
    );
  }

  return (
    <Section title={Messages.recent}>
      {data.length === 0 ? (
        <Typography variant="body2" color="text.secondary">
          {Messages.empty}
        </Typography>
      ) : (
        <>
          <List dense disablePadding>
            {data.map((conversation) => (
              <ConversationItem
                key={conversation.conversationId}
                conversation={conversation}
              />
            ))}
          </List>
          <Button
            size="small"
            onClick={() => {
              setShowHistory(true);
              setOpen(true);
            }}
          >
            {Messages.showAll}
          </Button>
        </>
      )}
    </Section>
  );
};
