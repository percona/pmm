import AutoAwesome from '@mui/icons-material/AutoAwesome';
import MoreVert from '@mui/icons-material/MoreVert';
import PushPin from '@mui/icons-material/PushPin';
import PushPinOutlined from '@mui/icons-material/PushPinOutlined';
import Refresh from '@mui/icons-material/Refresh';
import Share from '@mui/icons-material/Share';
import Button from '@mui/material/Button';
import IconButton from '@mui/material/IconButton';
import ListItemText from '@mui/material/ListItemText';
import Menu from '@mui/material/Menu';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import ToggleButton from '@mui/material/ToggleButton';
import ToggleButtonGroup from '@mui/material/ToggleButtonGroup';
import { useIsFetching, useQueryClient } from '@tanstack/react-query';
import { DeleteModal } from 'components/delete-modal';
import {
  useDeletePage,
  useDeletePin,
  usePinPage,
} from 'hooks/api/useAssistant';
import { ASSISTANT_PATH } from 'lib/constants';
import { enqueueSnackbar } from 'notistack';
import { type FC, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import type { AssistantPage } from 'types/assistant.types';
import { useAssistant } from 'webmcp/assistant/assistantContext';
import { useExportActions } from 'webmcp/assistant/export/useExportActions';
import { PAGE_BLOCK_QUERY_KEY } from 'webmcp/assistant/pages/loadPageBlock';
import {
  PAGE_RANGES,
  type PageContent,
  type PageRange,
} from 'webmcp/assistant/pages/pageContent';
import { MAX_PAGE_TITLE } from 'webmcp/assistant/pages/pageEdits';
import { Messages as PageMessages } from 'webmcp/assistant/pages/pages.messages';
import { pageToMarkdown } from 'webmcp/assistant/pages/pageToMarkdown';
import { RenameDialog } from 'webmcp/assistant/RenameDialog';
import { useAssistantAvailable } from 'webmcp/assistant/useAssistantAvailable';
import { Messages } from './AssistantPagePage.messages';
import { ShareDialog } from './ShareDialog';

interface PageHeaderProps {
  page: AssistantPage;
  // Missing for a page that this version of PMM can't read.
  content?: PageContent;
  isSaving: boolean;
  onRangeChange: (range: PageRange) => void;
  onRename: (title: string, onSaved: () => void) => void;
  onPrint: () => void;
}

export const PageHeader: FC<PageHeaderProps> = ({
  page,
  content,
  isSaving,
  onRangeChange,
  onRename,
  onPrint,
}) => {
  const { pageId, pinId, title } = page;
  const range = content?.range;
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { open: isPanelOpen, setOpen } = useAssistant();
  const assistantAvailable = useAssistantAvailable();
  const isLoading = useIsFetching({ queryKey: PAGE_BLOCK_QUERY_KEY }) > 0;
  const { mutate: pin, isPending: isPinning } = usePinPage();
  const { mutate: unpin, isPending: isUnpinning } = useDeletePin();
  const { mutateAsync: deletePage } = useDeletePage();
  const [anchor, setAnchor] = useState<HTMLElement>();
  const [dialog, setDialog] = useState<'share' | 'rename' | 'delete'>();
  const closeDialog = () => setDialog(undefined);
  const exportActions = useExportActions({
    title,
    toText: () =>
      content
        ? pageToMarkdown({
            title,
            details: [PageMessages.ranges[content.range]],
            content,
            queryClient,
          })
        : '',
    onPrint,
    linkHelp: Messages.ticketLink,
  });

  const openFromMenu = (dialog: 'rename' | 'delete') => () => {
    setAnchor(undefined);
    setDialog(dialog);
  };

  const confirmDelete = async () => {
    try {
      await deletePage(pageId);
    } catch {
      // The API interceptor already notified the error.
      return;
    }
    enqueueSnackbar(Messages.deleted, { variant: 'success' });
    void navigate(ASSISTANT_PATH, { replace: true });
  };

  return (
    <Stack
      direction="row"
      flexWrap="wrap"
      alignItems="center"
      gap={1}
      sx={{ displayPrint: 'none' }}
    >
      {range && (
        <>
          <ToggleButtonGroup
            exclusive
            size="small"
            value={range}
            aria-label={Messages.range}
            // Disabled buttons would lose the focus.
            aria-disabled={isSaving}
            onChange={(_, value: PageRange | null) => {
              if (value) {
                onRangeChange(value);
              }
            }}
            // These still fit on a narrow screen, where the theme stacks them with a media query: only another one overrides it.
            sx={{ flexDirection: { xs: 'row' }, opacity: isSaving ? 0.5 : 1 }}
          >
            {PAGE_RANGES.map((value) => (
              <ToggleButton
                key={value}
                value={value}
                aria-label={PageMessages.ranges[value]}
                title={PageMessages.ranges[value]}
                sx={{ textTransform: 'none' }}
              >
                {value}
              </ToggleButton>
            ))}
          </ToggleButtonGroup>
          <Button
            size="small"
            startIcon={<Refresh />}
            loading={isLoading}
            loadingPosition="start"
            onClick={() =>
              void queryClient.invalidateQueries({
                queryKey: PAGE_BLOCK_QUERY_KEY,
              })
            }
          >
            {Messages.refresh}
          </Button>
          <Button
            size="small"
            startIcon={pinId ? <PushPin /> : <PushPinOutlined />}
            loading={isPinning || isUnpinning}
            loadingPosition="start"
            onClick={() => (pinId ? unpin(pinId) : pin(pageId))}
          >
            {pinId ? Messages.unpin : Messages.pin}
          </Button>
          <Button
            size="small"
            startIcon={<Share />}
            onClick={() => setDialog('share')}
          >
            {Messages.share}
          </Button>
          {assistantAvailable && !isPanelOpen && (
            <Button
              size="small"
              startIcon={<AutoAwesome />}
              onClick={() => setOpen(true)}
            >
              {Messages.askForChange}
            </Button>
          )}
        </>
      )}
      <IconButton
        size="small"
        aria-label={Messages.more}
        aria-haspopup="menu"
        onClick={({ currentTarget }) => setAnchor(currentTarget)}
      >
        <MoreVert fontSize="small" />
      </IconButton>
      <Menu
        open={!!anchor}
        anchorEl={anchor}
        onClose={() => setAnchor(undefined)}
        slotProps={{ paper: { sx: { maxWidth: 320 } } }}
      >
        {content &&
          exportActions.map(({ label, help, onClick }) => (
            <MenuItem
              key={label}
              // Without its data, a block is missing on paper and in the text.
              disabled={isLoading}
              sx={{ whiteSpace: 'normal' }}
              onClick={() => {
                setAnchor(undefined);
                onClick();
              }}
            >
              <ListItemText secondary={help}>{label}</ListItemText>
            </MenuItem>
          ))}
        <MenuItem onClick={openFromMenu('rename')}>{Messages.rename}</MenuItem>
        <MenuItem onClick={openFromMenu('delete')}>{Messages.delete}</MenuItem>
      </Menu>
      {dialog === 'share' && <ShareDialog page={page} onClose={closeDialog} />}
      {dialog === 'rename' && (
        <RenameDialog
          title={Messages.renameTitle}
          name={title}
          maxLength={MAX_PAGE_TITLE}
          isPending={isSaving}
          onRename={(name) => onRename(name, closeDialog)}
          onClose={closeDialog}
        />
      )}
      <DeleteModal
        open={dialog === 'delete'}
        testId="delete-page"
        title={Messages.deleteTitle}
        message={Messages.deleteMessage(title)}
        confirmLabel={Messages.delete}
        onConfirm={confirmDelete}
        onClose={closeDialog}
      />
    </Stack>
  );
};
