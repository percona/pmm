import ListItem from '@mui/material/ListItem';
import ListItemButton from '@mui/material/ListItemButton';
import ListItemText from '@mui/material/ListItemText';
import { formatDistanceStrict, min } from 'date-fns';
import type { FC, ReactNode } from 'react';
import type { Conversation } from 'types/assistant.types';
import { useAssistant } from '../assistantContext';

export type ListedChat = Pick<Conversation, 'conversationId' | 'title'> & {
  updatedAt?: string;
};

interface ConversationItemProps {
  conversation: ListedChat;
  // In place of the time of its last message.
  note?: string;
  actions?: ReactNode;
}

// A saved chat of a list; a click opens it in the panel.
export const ConversationItem: FC<ConversationItemProps> = ({
  conversation: { conversationId, title, updatedAt },
  note,
  actions,
}) => {
  const { chat, openChat } = useAssistant();
  const isOpen = chat.conversationId === conversationId;
  const now = new Date();

  return (
    <ListItem disablePadding secondaryAction={actions}>
      <ListItemButton
        selected={isOpen}
        aria-current={isOpen || undefined}
        onClick={() => openChat(conversationId)}
      >
        <ListItemText
          primary={title}
          secondary={
            note ??
            (updatedAt &&
              // The clock of PMM Server can be ahead of this one.
              formatDistanceStrict(min([updatedAt, now]), now, {
                addSuffix: true,
              }))
          }
          slotProps={{ primary: { noWrap: true, title } }}
          sx={{ my: 0 }}
        />
      </ListItemButton>
    </ListItem>
  );
};
