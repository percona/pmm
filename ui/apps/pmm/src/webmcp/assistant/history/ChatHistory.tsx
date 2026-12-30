import ArrowBack from '@mui/icons-material/ArrowBack';
import DeleteOutline from '@mui/icons-material/DeleteOutline';
import DriveFileRenameOutline from '@mui/icons-material/DriveFileRenameOutline';
import MoreVert from '@mui/icons-material/MoreVert';
import Search from '@mui/icons-material/Search';
import IconButton from '@mui/material/IconButton';
import InputAdornment from '@mui/material/InputAdornment';
import List from '@mui/material/List';
import ListItemIcon from '@mui/material/ListItemIcon';
import ListItemText from '@mui/material/ListItemText';
import Menu from '@mui/material/Menu';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import { EmptyState } from '@percona/peak-ui';
import { DeleteModal } from 'components/delete-modal';
import {
  useConversations,
  useDeleteConversation,
  useRenameConversation,
} from 'hooks/api/useAssistant';
import { useTimezone } from 'hooks/utils/useTimezone';
import { type FC, useEffect, useRef, useState } from 'react';
import { useAssistant } from '../assistantContext';
import { RenameDialog } from '../RenameDialog';
import { Section } from '../Section';
import { ConversationItem, type ListedChat } from './ConversationItem';
import { ConversationsError } from './ConversationsError';
import { ConversationsLoading } from './ConversationsLoading';
import { DeleteAllChats } from './DeleteAllChats';
import { groupConversations } from './groupConversations';
import { Messages } from './history.messages';

const SEARCH_DELAY_MS = 300;
const MAX_TITLE = 200;

// The user's saved chats, in place of the open one: find, open, rename and delete them.
export const ChatHistory: FC = () => {
  const { chat, unsavedChats, discardChats, setShowHistory } = useAssistant();
  const timezone = useTimezone();
  const searchRef = useRef<HTMLInputElement>(null);
  const [typed, setTyped] = useState('');
  const [search, setSearch] = useState('');
  const { data, error, refetch } = useConversations({ search });
  const [menu, setMenu] = useState<{
    anchor: HTMLElement;
    conversation: ListedChat;
  }>();
  const [renaming, setRenaming] = useState<ListedChat>();
  const [deleting, setDeleting] = useState<ListedChat>();
  const { mutate: rename, isPending: isRenaming } = useRenameConversation();
  const { mutateAsync: deleteOne } = useDeleteConversation();

  useEffect(() => {
    const timer = setTimeout(() => setSearch(typed.trim()), SEARCH_DELAY_MS);
    return () => clearTimeout(timer);
  }, [typed]);

  // The open chat says itself that it isn't saved.
  const unsaved = search
    ? []
    : unsavedChats
        .filter((other) => other.error && other.chat.key !== chat.key)
        .map(({ saver }) => ({
          conversationId: saver.getConversationId(),
          title: saver.getTitle(),
          isCreated: saver.isCreated(),
        }));
  // PMM Server can have a chat whose response was lost.
  const isOnlyHere = (listed?: ListedChat) =>
    unsaved.some(
      ({ conversationId, isCreated }) =>
        !isCreated && conversationId === listed?.conversationId
    ) &&
    !data?.some(
      ({ conversationId }) => conversationId === listed?.conversationId
    );

  // The dialog would give the focus back to a button that is gone.
  const focusSearch = () => setTimeout(() => searchRef.current?.focus());

  const confirmDelete = async () => {
    if (!deleting) {
      return;
    }
    try {
      if (!isOnlyHere(deleting)) {
        await deleteOne(deleting.conversationId);
      }
    } catch {
      // The API interceptor already notified the error
      return;
    }
    discardChats(deleting.conversationId);
    setDeleting(undefined);
    focusSearch();
  };

  const renderItem = (conversation: ListedChat, note?: string) => (
    <ConversationItem
      key={conversation.conversationId}
      conversation={conversation}
      note={note}
      actions={
        <IconButton
          edge="end"
          size="small"
          aria-label={Messages.actions(conversation.title)}
          aria-haspopup="menu"
          onClick={({ currentTarget }) =>
            setMenu({ anchor: currentTarget, conversation })
          }
        >
          <MoreVert fontSize="small" />
        </IconButton>
      }
    />
  );

  const renderList = () => {
    if (!data) {
      return error ? (
        <ConversationsError error={error} onRetry={() => void refetch()} />
      ) : (
        <ConversationsLoading />
      );
    }
    if (data.length === 0) {
      return (
        <EmptyState
          role="status"
          size="small"
          title={search ? Messages.nothingFound : Messages.empty}
          description={search ? undefined : Messages.emptyReason}
        />
      );
    }
    const saved = data.filter(
      ({ conversationId }) =>
        !unsaved.some((other) => other.conversationId === conversationId)
    );
    return (
      <Stack gap={2}>
        {groupConversations(saved, timezone, new Date()).map(
          ({ title, conversations }) => (
            <Section key={title} title={title}>
              <List dense disablePadding>
                {conversations.map((conversation) => renderItem(conversation))}
              </List>
            </Section>
          )
        )}
        {!search && <DeleteAllChats onDeleted={focusSearch} />}
      </Stack>
    );
  };

  return (
    <Stack
      component="section"
      aria-label={Messages.title}
      sx={{ flex: 1, minHeight: 0 }}
    >
      <Stack gap={1} sx={{ px: 2, pt: 1, pb: 2 }}>
        <Stack direction="row" alignItems="center" gap={0.5}>
          <Tooltip title={Messages.back}>
            <IconButton
              edge="start"
              size="small"
              aria-label={Messages.back}
              onClick={() => setShowHistory(false)}
            >
              <ArrowBack fontSize="small" />
            </IconButton>
          </Tooltip>
          <Typography variant="subtitle1" component="h2">
            {Messages.title}
          </Typography>
        </Stack>
        <TextField
          autoFocus
          fullWidth
          size="small"
          type="search"
          placeholder={Messages.search}
          value={typed}
          onChange={(event) => setTyped(event.target.value)}
          inputRef={searchRef}
          slotProps={{
            htmlInput: { 'aria-label': Messages.search },
            input: {
              startAdornment: (
                <InputAdornment position="start">
                  <Search fontSize="small" />
                </InputAdornment>
              ),
            },
          }}
        />
      </Stack>
      <Stack
        gap={2}
        sx={{ flex: 1, minHeight: 0, overflowY: 'auto', px: 2, pb: 2 }}
      >
        {unsaved.length > 0 && (
          <Section title={Messages.unsaved}>
            <List dense disablePadding>
              {unsaved.map((conversation) =>
                renderItem(conversation, Messages.unsavedNote)
              )}
            </List>
          </Section>
        )}
        {renderList()}
      </Stack>
      <Menu
        open={!!menu}
        anchorEl={menu?.anchor}
        onClose={() => setMenu(undefined)}
      >
        {!isOnlyHere(menu?.conversation) && (
          <MenuItem
            onClick={() => {
              setRenaming(menu?.conversation);
              setMenu(undefined);
            }}
          >
            <ListItemIcon>
              <DriveFileRenameOutline fontSize="small" />
            </ListItemIcon>
            <ListItemText>{Messages.rename}</ListItemText>
          </MenuItem>
        )}
        <MenuItem
          onClick={() => {
            setDeleting(menu?.conversation);
            setMenu(undefined);
          }}
        >
          <ListItemIcon>
            <DeleteOutline fontSize="small" color="error" />
          </ListItemIcon>
          <ListItemText>{Messages.delete}</ListItemText>
        </MenuItem>
      </Menu>
      {renaming && (
        <RenameDialog
          title={Messages.renameTitle}
          name={renaming.title}
          maxLength={MAX_TITLE}
          isPending={isRenaming}
          onRename={(title) =>
            rename(
              { conversationId: renaming.conversationId, title },
              // On failure the API interceptor shows the error, and the name stays to try again.
              { onSuccess: () => setRenaming(undefined) }
            )
          }
          onClose={() => setRenaming(undefined)}
        />
      )}
      {deleting && (
        <DeleteModal
          open
          testId="assistant-delete-chat"
          title={Messages.deleteTitle}
          message={Messages.deleteMessage(deleting.title)}
          confirmLabel={Messages.delete}
          onConfirm={confirmDelete}
          onClose={() => setDeleting(undefined)}
        />
      )}
    </Stack>
  );
};
