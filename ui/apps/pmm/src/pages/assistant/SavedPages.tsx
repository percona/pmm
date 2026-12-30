import DeleteOutline from '@mui/icons-material/DeleteOutline';
import Button from '@mui/material/Button';
import IconButton from '@mui/material/IconButton';
import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import ListItemButton from '@mui/material/ListItemButton';
import ListItemText from '@mui/material/ListItemText';
import Skeleton from '@mui/material/Skeleton';
import Typography from '@mui/material/Typography';
import { DeleteModal } from 'components/delete-modal';
import { useDeletePage, usePages } from 'hooks/api/useAssistant';
import { useTimezone } from 'hooks/utils/useTimezone';
import { ASSISTANT_PAGES_PATH } from 'lib/constants';
import { type FC, useState } from 'react';
import { Link } from 'react-router-dom';
import type { AssistantPage } from 'types/assistant.types';
import { formatTime } from 'webmcp/assistant/blocks/blocks.utils';
import { LoadError } from 'webmcp/assistant/LoadError';
import { Section } from 'webmcp/assistant/Section';
import { Messages } from './SavedPages.messages';

const PageList: FC<{ pages: AssistantPage[]; max: number }> = ({
  pages,
  max,
}) => {
  const timezone = useTimezone();
  const { mutateAsync: deletePage } = useDeletePage();
  const [expanded, setExpanded] = useState(false);
  const [deleting, setDeleting] = useState<AssistantPage>();

  const confirmDelete = async (pageId: string) => {
    try {
      await deletePage(pageId);
    } catch {
      // The API interceptor already notified the error
      return;
    }
    setDeleting(undefined);
  };

  return (
    <>
      <List dense disablePadding aria-label={Messages.title}>
        {(expanded ? pages : pages.slice(0, max)).map((page) => (
          <ListItem
            key={page.pageId}
            disablePadding
            secondaryAction={
              <IconButton
                edge="end"
                size="small"
                aria-label={Messages.delete(page.title)}
                onClick={() => setDeleting(page)}
              >
                <DeleteOutline fontSize="inherit" />
              </IconButton>
            }
          >
            <ListItemButton
              component={Link}
              to={`${ASSISTANT_PAGES_PATH}/${page.pageId}`}
            >
              <ListItemText
                primary={page.title}
                secondary={[
                  Messages.changed(
                    formatTime(page.updatedAt, timezone, new Date())
                  ),
                  page.pinId && Messages.pinned,
                ]
                  .filter(Boolean)
                  .join(' · ')}
                slotProps={{
                  primary: { noWrap: true, title: page.title },
                  secondary: { noWrap: true },
                }}
                sx={{ my: 0 }}
              />
            </ListItemButton>
          </ListItem>
        ))}
      </List>
      {pages.length > max && (
        <Button size="small" onClick={() => setExpanded(!expanded)}>
          {expanded ? Messages.showLess : Messages.showAll(pages.length)}
        </Button>
      )}
      <Typography variant="caption" color="text.secondary" component="p">
        {Messages.kept}
      </Typography>
      {deleting && (
        <DeleteModal
          open
          testId="delete-assistant-page"
          title={Messages.deleteTitle}
          message={Messages.deleteMessage(deleting.title)}
          confirmLabel={Messages.confirm}
          onConfirm={() => confirmDelete(deleting.pageId)}
          onClose={() => setDeleting(undefined)}
        />
      )}
    </>
  );
};

// The answers that the user keeps as pages, the last changed first.
export const SavedPages: FC<{ max: number }> = ({ max }) => {
  const { data: pages, error, refetch } = usePages();

  const renderContent = () => {
    if (!pages) {
      return error ? (
        <LoadError message={Messages.failed} onRetry={() => void refetch()} />
      ) : (
        <Skeleton
          variant="rounded"
          height={96}
          role="status"
          aria-label={Messages.loading}
        />
      );
    }
    return pages.length > 0 ? (
      <PageList pages={pages} max={max} />
    ) : (
      <Typography variant="body2" color="text.secondary">
        {Messages.empty}
      </Typography>
    );
  };

  return <Section title={Messages.title}>{renderContent()}</Section>;
};
