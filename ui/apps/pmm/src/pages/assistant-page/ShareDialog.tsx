import DeleteOutline from '@mui/icons-material/DeleteOutline';
import LinkIcon from '@mui/icons-material/Link';
import Button from '@mui/material/Button';
import DialogContent from '@mui/material/DialogContent';
import IconButton from '@mui/material/IconButton';
import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import ListItemText from '@mui/material/ListItemText';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import { CopyToClipboardButton, Dialog, DialogTitle } from '@percona/peak-ui';
import { useCreateShare, useShares } from 'hooks/api/useAssistant';
import { useTimezone } from 'hooks/utils/useTimezone';
import { ASSISTANT_SHARED_PATH, PMM_BASE_PATH } from 'lib/constants';
import { enqueueSnackbar } from 'notistack';
import { type FC, useId, useState } from 'react';
import type { AssistantPage } from 'types/assistant.types';
import { formatTime } from 'webmcp/assistant/blocks/blocks.utils';
import { LoadError } from 'webmcp/assistant/LoadError';
import { DeleteLinkModal } from 'webmcp/assistant/pages/DeleteLinkModal';
import { Messages } from './AssistantPagePage.messages';

const linkOf = (shareId: string) =>
  `${location.origin}${PMM_BASE_PATH}${ASSISTANT_SHARED_PATH}/${shareId}`;

const Links: FC<{ pageId: string }> = ({ pageId }) => {
  const timezone = useTimezone();
  const { data: shares, error, refetch } = useShares(pageId);
  const [deletingId, setDeletingId] = useState<string>();

  if (!shares) {
    return error ? (
      <LoadError
        message={Messages.linksFailed}
        onRetry={() => void refetch()}
      />
    ) : (
      <Skeleton
        variant="rounded"
        height={48}
        role="status"
        aria-label={Messages.loadingLinks}
      />
    );
  }
  if (shares.length === 0) {
    return null;
  }
  return (
    <>
      <List dense disablePadding aria-label={Messages.links}>
        {shares.map(({ shareId, createdAt }) => {
          const time = formatTime(createdAt, timezone, new Date());
          const link = linkOf(shareId);
          return (
            <ListItem key={shareId} disableGutters>
              <ListItemText
                primary={link}
                secondary={Messages.made(time)}
                sx={{ overflowWrap: 'anywhere' }}
              />
              <CopyToClipboardButton
                textToCopy={link}
                copyCommand={Messages.copyLink(time)}
              />
              <Tooltip title={Messages.delete}>
                <IconButton
                  aria-label={Messages.deleteLink(time)}
                  onClick={() => setDeletingId(shareId)}
                >
                  <DeleteOutline />
                </IconButton>
              </Tooltip>
            </ListItem>
          );
        })}
      </List>
      <DeleteLinkModal
        shareId={deletingId}
        onClose={() => setDeletingId(undefined)}
      />
    </>
  );
};

// Says who can read a shared page before a link exists, and lists the links that do.
export const ShareDialog: FC<{ page: AssistantPage; onClose: () => void }> = ({
  page,
  onClose,
}) => {
  const titleId = useId();
  const { mutate: makeLink, isPending } = useCreateShare();

  return (
    <Dialog
      open
      onClose={onClose}
      aria-labelledby={titleId}
      maxWidth="sm"
      fullWidth
    >
      <DialogTitle id={titleId} onClose={onClose}>
        {Messages.shareTitle}
      </DialogTitle>
      <DialogContent>
        <Stack gap={2} alignItems="stretch">
          <Typography>
            {[
              Messages.shareReaders,
              page.textsShareable ? Messages.shareTexts : Messages.shareNoTexts,
            ].join(' ')}
          </Typography>
          <Typography>{Messages.shareFrozen}</Typography>
          <Button
            variant="contained"
            startIcon={<LinkIcon />}
            loading={isPending}
            loadingPosition="start"
            onClick={() =>
              makeLink(page, {
                onSuccess: () =>
                  enqueueSnackbar(Messages.linkMade, { variant: 'success' }),
              })
            }
            sx={{ alignSelf: 'flex-start' }}
          >
            {Messages.makeLink}
          </Button>
          <Links pageId={page.pageId} />
        </Stack>
      </DialogContent>
    </Dialog>
  );
};
