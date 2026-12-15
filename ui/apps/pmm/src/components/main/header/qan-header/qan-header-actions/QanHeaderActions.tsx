import ShareOutlinedIcon from '@mui/icons-material/ShareOutlined';
import IconButton from '@mui/material/IconButton';
import Stack from '@mui/material/Stack';
import { FC } from 'react';
import { useCreateShortUrl } from 'hooks/api/useShortUrls';
import { constructUrl } from 'utils/link.utils';
import { enqueueSnackbar } from 'notistack';
import { useCopyWithToast } from 'hooks/utils/useCopyWithToast';
import Tooltip from '@mui/material/Tooltip';
import { Messages } from './QanHeaderActions.messages';

export const QanHeaderActions: FC = () => {
  const { mutateAsync: createShortUrl } = useCreateShortUrl();
  const copyWithToast = useCopyWithToast();

  const handleCopy = async () => {
    try {
      const path = constructUrl(location).replace(
        /\/pmm-ui\/(next\/)?graph\//,
        ''
      );
      const res = location.pathname.includes('/graph')
        ? await createShortUrl(path)
        : { url: window.location.href };

      await copyWithToast(
        res.url,
        Messages.copyLinkSuccess,
        Messages.copyLinkFailed
      );
    } catch {
      enqueueSnackbar(Messages.copyLinkFailed, { variant: 'error' });
    }
  };

  return (
    <Stack gap={1} flexShrink={0} flexDirection="row" alignItems="center">
      <Tooltip title={Messages.shareSessionSettings} arrow>
        <IconButton
          data-testid="qan-header-actions-copy-button"
          onClick={handleCopy}
          aria-label={Messages.shareSessionSettings}
        >
          <ShareOutlinedIcon />
        </IconButton>
      </Tooltip>
    </Stack>
  );
};

export default QanHeaderActions;
