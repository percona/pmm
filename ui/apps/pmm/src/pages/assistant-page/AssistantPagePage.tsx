import ArrowBack from '@mui/icons-material/ArrowBack';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { EmptyState } from '@percona/peak-ui';
import { HttpStatusCode } from 'axios';
import { Page } from 'components/page';
import { usePage, useShares, useUpdatePage } from 'hooks/api/useAssistant';
import { ASSISTANT_PATH } from 'lib/constants';
import { enqueueSnackbar } from 'notistack';
import { type FC, useLayoutEffect, useMemo } from 'react';
import { Link, useNavigationType, useParams } from 'react-router-dom';
import type { AssistantPage } from 'types/assistant.types';
import { Printable } from 'webmcp/assistant/export/Printable';
import { usePrint } from 'webmcp/assistant/export/usePrint';
import { statusOf } from 'webmcp/assistant/history/createChatSaver';
import { LoadError } from 'webmcp/assistant/LoadError';
import type { PageContent } from 'webmcp/assistant/pages/pageContent';
import { Messages as PageMessages } from 'webmcp/assistant/pages/pages.messages';
import { readPageContent } from 'webmcp/assistant/pages/readPageContent';
import { saveError } from 'webmcp/assistant/pages/saveError';
import { useOfferUndo } from 'webmcp/assistant/pages/useOfferUndo';
import { Messages } from './AssistantPagePage.messages';
import { PageBlocks } from './PageBlocks';
import { PageHeader } from './PageHeader';

const Details: FC<{ page: AssistantPage }> = ({ page }) => {
  const { pageId, revision } = page;
  const { mutate: update, isPending, variables } = useUpdatePage();
  const { data: shares } = useShares(pageId);
  const offerUndo = useOfferUndo();
  const { isPrinting, print } = usePrint();
  const isPop = useNavigationType() === 'POP';
  // From one page to the next, the browser would keep the scroll position.
  useLayoutEffect(() => {
    if (!isPop) {
      window.scrollTo(0, 0);
    }
  }, [isPop]);
  // A change shows while it is saved.
  const json = (isPending && variables.content) || page.content;
  const content = useMemo(() => readPageContent(json), [json]);

  const save = (
    { title, content }: { title?: string; content?: PageContent },
    onSaved?: (saved: AssistantPage) => void
  ) => {
    if (isPending) {
      return;
    }
    update(
      {
        pageId,
        revision,
        title,
        content: content && JSON.stringify(content),
      },
      {
        onSuccess: onSaved,
        onError: (err) => enqueueSnackbar(saveError(err), { variant: 'error' }),
      }
    );
  };

  const renderBlocks = () => {
    if (!content) {
      return <Alert severity="warning">{PageMessages.otherVersion}</Alert>;
    }
    return (
      <PageBlocks
        content={content}
        isSaving={isPending}
        onChange={(content, onSaved) =>
          save({ content }, (saved) => {
            offerUndo(page, saved);
            onSaved?.();
          })
        }
      />
    );
  };

  return (
    <Printable
      title={page.title}
      details={content && PageMessages.ranges[content.range]}
      isPrinting={isPrinting}
    >
      <Stack gap={2}>
        <PageHeader
          page={page}
          content={content}
          isSaving={isPending}
          onRangeChange={(range) =>
            content && save({ content: { ...content, range } })
          }
          onRename={(title, onSaved) => save({ title }, onSaved)}
          onPrint={print}
        />
        {renderBlocks()}
        {!page.pinId && shares?.length === 0 && (
          <Typography
            variant="caption"
            color="text.secondary"
            sx={{ displayPrint: 'none' }}
          >
            {Messages.keptFor}
          </Typography>
        )}
      </Stack>
    </Printable>
  );
};

// An answer of the assistant that the user keeps as a page, with the data of now.
export const AssistantPagePage: FC = () => {
  const { id = '' } = useParams();
  const { data: page, error, refetch } = usePage(id);
  const isGone = statusOf(error) === HttpStatusCode.NotFound;

  const renderContent = () => {
    if (isGone) {
      return (
        <EmptyState
          title={Messages.notFound}
          description={Messages.notFoundReason}
        />
      );
    }
    if (page) {
      return <Details key={id} page={page} />;
    }
    return error ? (
      <LoadError message={Messages.failed} onRetry={() => void refetch()} />
    ) : (
      <Stack role="status" aria-label={Messages.loading} gap={2}>
        <Skeleton variant="rounded" height={32} width={320} />
        <Skeleton variant="rounded" height={240} />
      </Stack>
    );
  };

  return (
    <Page
      title={(!isGone && page?.title) || Messages.title}
      surface="canvas"
      maxWidth={1400}
      topBar={
        <Button
          component={Link}
          to={ASSISTANT_PATH}
          size="small"
          startIcon={<ArrowBack />}
          sx={{ alignSelf: 'flex-start' }}
        >
          {Messages.back}
        </Button>
      }
    >
      {renderContent()}
    </Page>
  );
};
