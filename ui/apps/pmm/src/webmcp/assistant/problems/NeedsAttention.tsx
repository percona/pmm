import Refresh from '@mui/icons-material/Refresh';
import Button from '@mui/material/Button';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useProblems } from 'hooks/api/useProblems';
import { useTimezone } from 'hooks/utils/useTimezone';
import { type FC, useState } from 'react';
import { useAssistant } from '../assistantContext';
import { usePathLinkProps } from '../blocks/PathLink';
import { formatTime } from '../blocks/blocks.utils';
import { LoadError } from '../LoadError';
import { Section } from '../Section';
import { ProblemList } from './ProblemList';
import { Messages } from './problems.messages';

const SKELETON_ROWS = 3;

interface NeedsAttentionProps {
  // Whether the user sees the list; a closed panel only hides it.
  visible: boolean;
  // How many problems to list before "Show all".
  max: number;
  // The page with the whole list; left out, "Show all" extends this one.
  allPath?: string;
  canAsk?: boolean;
}

const AllLink: FC<{ path: string; count: number }> = ({ path, count }) => (
  <Button size="small" {...usePathLinkProps(path)}>
    {Messages.showAll(count)}
  </Button>
);

const Loading: FC = () => (
  <Stack role="status" aria-label={Messages.loading} gap={1}>
    {Array.from({ length: SKELETON_ROWS }, (_, i) => (
      <Skeleton key={i} variant="rounded" height={56} />
    ))}
  </Stack>
);

// What needs attention now, each with a button that asks the assistant about it, if there is one to ask.
export const NeedsAttention: FC<NeedsAttentionProps> = ({
  visible,
  max,
  allPath,
  canAsk = true,
}) => {
  const { askInNewChat } = useAssistant();
  const timezone = useTimezone();
  const { data, dataUpdatedAt, isPending, isFetching, refetch } = useProblems({
    enabled: visible,
  });
  const [expanded, setExpanded] = useState(false);

  if (!data) {
    return (
      <Section title={Messages.title}>
        {isPending ? (
          <Loading />
        ) : (
          <LoadError message={Messages.failed} onRetry={() => void refetch()} />
        )}
      </Section>
    );
  }

  const { problems, total, skipped } = data;
  const shown = expanded ? problems : problems.slice(0, max);
  const updatedAt = formatTime(
    new Date(dataUpdatedAt).toISOString(),
    timezone,
    new Date()
  );

  return (
    <Section
      title={total > 0 ? Messages.titleWithCount(total) : Messages.title}
      action={
        <Button
          size="small"
          color="inherit"
          startIcon={<Refresh />}
          aria-label={Messages.refresh(updatedAt)}
          disabled={isFetching}
          onClick={() => void refetch()}
        >
          {Messages.updated(updatedAt)}
        </Button>
      }
    >
      <ProblemList
        problems={shown}
        skipped={skipped}
        onAsk={canAsk ? askInNewChat : undefined}
      />
      {problems.length > max &&
        (allPath ? (
          <AllLink path={allPath} count={total} />
        ) : (
          <Button size="small" onClick={() => setExpanded(!expanded)}>
            {expanded ? Messages.showLess : Messages.showAll(total)}
          </Button>
        ))}
      {expanded && total > problems.length && (
        <Typography variant="caption" color="text.secondary" component="p">
          {Messages.listed(problems.length, total)}
        </Typography>
      )}
    </Section>
  );
};
