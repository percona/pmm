import ContentCopy from '@mui/icons-material/ContentCopy';
import DeleteOutline from '@mui/icons-material/DeleteOutline';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { EmptyState } from '@percona/peak-ui';
import {
  useIsFetching,
  useQueries,
  useQueryClient,
} from '@tanstack/react-query';
import { HttpStatusCode } from 'axios';
import { Page } from 'components/page';
import { useCreatePage, useShare } from 'hooks/api/useAssistant';
import { useTimezone } from 'hooks/utils/useTimezone';
import { HOME_PATH } from 'lib/constants';
import { enqueueSnackbar } from 'notistack';
import { type FC, useMemo, useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import type { PageShare } from 'types/assistant.types';
import {
  formatFullTime,
  formatTime,
} from 'webmcp/assistant/blocks/blocks.utils';
import { NoDataError } from 'webmcp/assistant/blocks/loadBlock';
import { ExportButtons } from 'webmcp/assistant/export/ExportButtons';
import { Printable } from 'webmcp/assistant/export/Printable';
import { usePrint } from 'webmcp/assistant/export/usePrint';
import { statusOf } from 'webmcp/assistant/history/createChatSaver';
import { LoadError } from 'webmcp/assistant/LoadError';
import { DeleteLinkModal } from 'webmcp/assistant/pages/DeleteLinkModal';
import { PAGE_BLOCK_QUERY_KEY } from 'webmcp/assistant/pages/loadPageBlock';
import { usePageBlockQuery } from 'webmcp/assistant/pages/pageBlockQuery';
import {
  isPageText,
  type PageBlock,
  type PageContent,
} from 'webmcp/assistant/pages/pageContent';
import { PageGrid } from 'webmcp/assistant/pages/PageGrid';
import { Messages as PageMessages } from 'webmcp/assistant/pages/pages.messages';
import { pagePath } from 'webmcp/assistant/pages/pageResult';
import { pageToMarkdown } from 'webmcp/assistant/pages/pageToMarkdown';
import { readPageContent } from 'webmcp/assistant/pages/readPageContent';
import { saveError } from 'webmcp/assistant/pages/saveError';
import { Messages } from './SharedPagePage.messages';

const Blocks: FC<{ content: PageContent; until: string }> = ({
  content,
  until,
}) => {
  const blockQuery = usePageBlockQuery(content.range, until);
  // The cards read the same queries.
  const hasEmptyBlocks = useQueries({
    queries: content.blocks
      .filter((item): item is PageBlock => !isPageText(item))
      .map(blockQuery),
    combine: (results) =>
      results.some(({ error }) => error instanceof NoDataError),
  });

  if (content.blocks.length === 0) {
    return <EmptyState title={Messages.empty} />;
  }
  return (
    <>
      {hasEmptyBlocks && <Alert severity="info">{Messages.noData}</Alert>}
      <PageGrid content={content} until={until} />
    </>
  );
};

const Details: FC<{ share: PageShare }> = ({
  share: {
    shareId,
    title,
    content: json,
    textsHidden,
    author,
    isAuthor,
    canDelete,
    createdAt,
  },
}) => {
  const navigate = useNavigate();
  const timezone = useTimezone();
  const queryClient = useQueryClient();
  const isLoading = useIsFetching({ queryKey: PAGE_BLOCK_QUERY_KEY }) > 0;
  const { isPrinting, print } = usePrint();
  const content = useMemo(() => readPageContent(json), [json]);
  const { mutate: create, isPending } = useCreatePage();
  const [isDeleting, setIsDeleting] = useState(false);
  const time = formatTime(createdAt, timezone, new Date());

  const saveCopy = () =>
    create(
      { title, content: json, shareId: textsHidden ? undefined : shareId },
      {
        onSuccess: ({ pageId }) => {
          enqueueSnackbar(Messages.copied, { variant: 'success' });
          void navigate(pagePath(pageId));
        },
        onError: (err) => enqueueSnackbar(saveError(err), { variant: 'error' }),
      }
    );

  return (
    <Printable
      title={title}
      details={
        content &&
        Messages.until(
          PageMessages.ranges[content.range],
          formatFullTime(createdAt, timezone)
        )
      }
      isPrinting={isPrinting}
    >
      <Stack gap={2}>
        <Typography variant="body2" color="text.secondary">
          {isAuthor
            ? Messages.sharedByYou(time)
            : Messages.sharedBy(author, time)}
        </Typography>
        <Stack
          direction="row"
          flexWrap="wrap"
          gap={1}
          sx={{ displayPrint: 'none' }}
        >
          {!!content?.blocks.length && (
            <Button
              size="small"
              startIcon={<ContentCopy />}
              loading={isPending}
              loadingPosition="start"
              onClick={saveCopy}
            >
              {Messages.copy}
            </Button>
          )}
          {content && (
            <ExportButtons
              title={title}
              // Without its data, a block is missing on paper and in the text.
              disabled={isLoading}
              toText={() =>
                pageToMarkdown({
                  title,
                  details: [
                    Messages.until(
                      PageMessages.ranges[content.range],
                      createdAt
                    ),
                    Messages.author(author),
                  ],
                  content,
                  until: createdAt,
                  queryClient,
                })
              }
              onPrint={print}
              linkHelp={Messages.ticketLink}
            />
          )}
          {canDelete && (
            <Button
              size="small"
              color="error"
              startIcon={<DeleteOutline />}
              onClick={() => setIsDeleting(true)}
            >
              {PageMessages.deleteLink}
            </Button>
          )}
        </Stack>
        {textsHidden && <Alert severity="info">{Messages.textsHidden}</Alert>}
        {content ? (
          <Blocks content={content} until={createdAt} />
        ) : (
          <Alert severity="warning">{PageMessages.otherVersion}</Alert>
        )}
        <DeleteLinkModal
          shareId={isDeleting ? shareId : undefined}
          onDeleted={() => void navigate(HOME_PATH, { replace: true })}
          onClose={() => setIsDeleting(false)}
        />
      </Stack>
    </Printable>
  );
};

// A page that somebody shared by link, as it was then. The data loads with the permissions of the reader.
export const SharedPagePage: FC = () => {
  const { id = '' } = useParams();
  const { data: share, error, refetch } = useShare(id);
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
    if (share) {
      return <Details key={id} share={share} />;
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
      title={(!isGone && share?.title) || Messages.title}
      surface="canvas"
      maxWidth={1400}
    >
      {renderContent()}
    </Page>
  );
};
