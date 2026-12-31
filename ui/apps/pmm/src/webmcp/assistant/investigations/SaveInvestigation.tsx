import BookmarkAddOutlined from '@mui/icons-material/BookmarkAddOutlined';
import Update from '@mui/icons-material/Update';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Menu from '@mui/material/Menu';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import {
  chatSelectors,
  type ChatMessage,
  useChatStatus,
  useChatStore,
  useMessageContentTabIndex,
  useMessageContext,
  useMessageIds,
} from '@mui/x-chat/headless';
import { useInvestigation, useInvestigations } from 'hooks/api/useAssistant';
import { INVESTIGATIONS_PATH } from 'lib/constants';
import { type FC, type SyntheticEvent, useMemo, useState } from 'react';
import { useAssistant } from '../assistantContext';
import { PathLink } from '../blocks/PathLink';
import { countAnswers, isFinished } from './answers';
import { parseEvidence } from './evidence';
import { Messages } from './investigations.messages';
import { SaveInvestigationDialog } from './SaveInvestigationDialog';
import { UpdateInvestigationDialog } from './UpdateInvestigationDialog';

const stop = (event: SyntheticEvent) => event.stopPropagation();

interface OpenDialog {
  // The chat, as it was when the dialog opened.
  messages: ChatMessage[];
  // The investigation to update; a new one without it.
  investigationId?: string;
}

// Under the last answer of a chat, once it is complete: saves the chat, or updates what was saved from it.
export const SaveInvestigation: FC = () => {
  const { message } = useMessageContext();
  const { isStreaming } = useChatStatus();
  const isLast = useMessageIds().at(-1) === message?.id;
  const store = useChatStore();
  const tabIndex = useMessageContentTabIndex();
  const { chat } = useAssistant();
  const [dialog, setDialog] = useState<OpenDialog>();
  const [menuAnchor, setMenuAnchor] = useState<HTMLElement>();
  // The investigation that took in this answer since it was written.
  const [savedId, setSavedId] = useState<string>();
  const { conversationId } = chat;
  const isOffered = !!message && isLast && !isStreaming && isFinished(message);

  const { data: own, isLoading } = useInvestigations(
    // Without the ID, these would be the parameters of the list of all.
    { conversationId: conversationId ?? '' },
    {
      enabled: isOffered && !!conversationId,
      // Never those of another chat.
      placeholderData: undefined,
    }
  );
  const investigations = own?.investigations ?? [];
  const lastId = investigations[0]?.investigationId;
  const { data: last, isLoading: isChecking } = useInvestigation(lastId ?? '', {
    enabled: isOffered && !savedId && !!lastId,
  });
  const lastAnswers = useMemo(
    () => (last ? parseEvidence(last.evidence).answers : 0),
    [last]
  );

  const open = (investigationId?: string) => {
    setMenuAnchor(undefined);
    setDialog({
      messages: chatSelectors.messages(store.state),
      investigationId,
    });
  };
  const close = () => setDialog(undefined);

  const renderButton = (label: string, onClick: () => void) => (
    <Button
      size="small"
      startIcon={<BookmarkAddOutlined />}
      tabIndex={tabIndex}
      onClick={onClick}
      sx={{ alignSelf: 'flex-start' }}
    >
      {label}
    </Button>
  );

  const renderContent = () => {
    const openId =
      savedId ??
      (last && lastAnswers >= countAnswers(chatSelectors.messages(store.state))
        ? lastId
        : undefined);
    if (openId) {
      return (
        <Stack direction="row" flexWrap="wrap" columnGap={1}>
          <PathLink
            path={`${INVESTIGATIONS_PATH}/${openId}`}
            variant="caption"
            tabIndex={tabIndex}
          >
            {Messages.openSaved}
          </PathLink>
          {isLast && (
            <Typography variant="caption" color="text.secondary">
              {Messages.updateHint}
            </Typography>
          )}
        </Stack>
      );
    }
    if (isLoading || isChecking) {
      return null;
    }
    if (investigations.length === 0) {
      return renderButton(Messages.save, () => open());
    }
    return (
      <Stack direction="row" flexWrap="wrap" gap={1}>
        <Button
          size="small"
          startIcon={<Update />}
          tabIndex={tabIndex}
          aria-haspopup={investigations.length > 1 ? 'menu' : 'dialog'}
          onClick={({ currentTarget }) =>
            investigations.length > 1
              ? setMenuAnchor(currentTarget)
              : open(lastId)
          }
        >
          {Messages.update}
        </Button>
        {renderButton(Messages.saveNew, () => open())}
      </Stack>
    );
  };

  if (!isOffered && !savedId) {
    return null;
  }
  return (
    <>
      {renderContent()}
      {/* React passes events of the menu and the dialogs on to the chat, which moves between its messages with the arrow keys. */}
      <Box
        component="span"
        onKeyDown={stop}
        onFocus={stop}
        onBlur={stop}
        sx={{ display: 'contents' }}
      >
        <Menu
          open={!!menuAnchor}
          anchorEl={menuAnchor}
          onClose={() => setMenuAnchor(undefined)}
          slotProps={{ list: { 'aria-label': Messages.chooseUpdate } }}
        >
          {investigations.map(({ investigationId, title }) => (
            <MenuItem
              key={investigationId}
              onClick={() => open(investigationId)}
              sx={{ maxWidth: 400 }}
            >
              <Typography variant="inherit" noWrap>
                {title}
              </Typography>
            </MenuItem>
          ))}
        </Menu>
        {dialog?.investigationId && (
          <UpdateInvestigationDialog
            investigationId={dialog.investigationId}
            messages={dialog.messages}
            onUpdated={() => {
              close();
              setSavedId(dialog.investigationId);
            }}
            onClose={close}
          />
        )}
        {dialog && !dialog.investigationId && (
          <SaveInvestigationDialog
            messages={dialog.messages}
            onSaved={({ investigationId }) => {
              close();
              setSavedId(investigationId);
            }}
            onClose={close}
          />
        )}
      </Box>
    </>
  );
};
