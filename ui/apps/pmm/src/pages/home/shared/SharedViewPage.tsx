import { FC, useCallback, useMemo, useState } from 'react';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import CircularProgress from '@mui/material/CircularProgress';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { isAxiosError } from 'axios';
import { Link as RouterLink, useNavigate, useParams } from 'react-router-dom';
import { Page } from 'components/page';
import { useDeleteView, usePinView, useShare } from 'hooks/api/useHome';
import { PMM_NEW_NAV_HOME_URL } from 'lib/constants';
import { ViewRenderer } from '../view/ViewRenderer';

const NOT_FOUND = 404;

export const SharedViewPage: FC = () => {
  const { id = '' } = useParams();
  const navigate = useNavigate();
  const { data: share, isLoading, error } = useShare(id);
  const pin = usePinView({ onSuccess: () => navigate(PMM_NEW_NAV_HOME_URL) });
  const remove = useDeleteView({
    onSuccess: () => navigate(PMM_NEW_NAV_HOME_URL),
  });
  const [emptyBlocks, setEmptyBlocks] = useState<ReadonlySet<string>>(
    new Set()
  );

  const onEmptyChange = useCallback((blockId: string, empty: boolean) => {
    setEmptyBlocks((prev) => {
      if (prev.has(blockId) === empty) {
        return prev;
      }
      const next = new Set(prev);
      if (empty) {
        next.add(blockId);
      } else {
        next.delete(blockId);
      }
      return next;
    });
  }, []);

  const window = useMemo(
    () =>
      share
        ? { from: new Date(share.from), to: new Date(share.to) }
        : undefined,
    [share]
  );

  if (isLoading) {
    return (
      <Page title="Shared answer" hideTitle>
        <CircularProgress size={20} />
      </Page>
    );
  }

  if (error || !share || !window) {
    const gone = isAxiosError(error) && error.response?.status === NOT_FOUND;
    return (
      <Page title="Shared answer" hideTitle>
        <Stack spacing={2} alignItems="flex-start">
          {gone ? (
            <Typography>This link no longer exists.</Typography>
          ) : (
            <Alert severity="error">
              {error?.message ?? 'Could not load the shared answer.'}
            </Alert>
          )}
          <Link component={RouterLink} to={PMM_NEW_NAV_HOME_URL}>
            Go to Home
          </Link>
        </Stack>
      </Page>
    );
  }

  const { spec, userLogin, isOwner } = share;
  const mutationError = pin.error ?? remove.error;
  const writtenAt = spec.writtenAt ? new Date(spec.writtenAt) : undefined;
  const banner = [
    `Shared by ${userLogin}`,
    `${window.from.toLocaleString()}–${window.to.toLocaleString()}`,
    writtenAt && !Number.isNaN(writtenAt.getTime())
      ? `written at ${writtenAt.toLocaleString()}`
      : '',
  ]
    .filter(Boolean)
    .join(' · ');

  return (
    <Page title="Shared answer" hideTitle>
      <Stack spacing={2}>
        <Typography variant="h1">{spec.title}</Typography>
        <Stack spacing={0.5}>
          <Typography variant="body2" color="text.secondary">
            {banner}
          </Typography>
          {emptyBlocks.size > 0 && (
            <Typography variant="body2" color="text.secondary">
              {`Some blocks show no data for you. The text was written for ${userLogin}.`}
            </Typography>
          )}
        </Stack>
        <ViewRenderer
          view={spec}
          window={window}
          shared
          onEmptyChange={onEmptyChange}
        />
        {mutationError && (
          <Alert severity="error">{mutationError.message}</Alert>
        )}
        <Stack direction="row" spacing={1}>
          <Button
            variant="contained"
            disabled={pin.isPending}
            onClick={() => pin.mutate(spec)}
          >
            Pin to my Home
          </Button>
          {isOwner && (
            <Button
              color="error"
              disabled={remove.isPending}
              onClick={() => remove.mutate(id)}
            >
              Delete link
            </Button>
          )}
        </Stack>
      </Stack>
    </Page>
  );
};
