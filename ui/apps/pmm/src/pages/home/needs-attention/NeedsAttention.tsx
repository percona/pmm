import { FC } from 'react';
import Alert from '@mui/material/Alert';
import Paper from '@mui/material/Paper';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useProblems } from 'hooks/api/useHome';
import { ProblemList } from '../problems/ProblemList';

interface NeedsAttentionProps {
  onAsk: (prompt: string) => void;
}

const SKELETON_ROWS = 3;

const ProblemSkeletons: FC = () => (
  <Paper variant="outlined" sx={{ px: 2 }}>
    <Stack divider={<Skeleton variant="rectangular" height={1} />}>
      {Array.from({ length: SKELETON_ROWS }, (_, i) => (
        <Stack
          key={i}
          data-testid="problem-skeleton"
          direction="row"
          alignItems="center"
          gap={2}
          sx={{ py: 1.25 }}
        >
          <Skeleton variant="rounded" width={64} height={22} />
          <Skeleton variant="text" width={110} />
          <Skeleton variant="text" sx={{ flex: 1 }} />
          <Skeleton variant="text" width={48} />
        </Stack>
      ))}
    </Stack>
  </Paper>
);

export const NeedsAttention: FC<NeedsAttentionProps> = ({ onAsk }) => {
  const { data, isLoading, error } = useProblems();
  const problems = data?.problems ?? [];

  let body;
  if (isLoading) {
    body = <ProblemSkeletons />;
  } else if (error) {
    body = <Alert severity="error">{error.message}</Alert>;
  } else {
    body = (
      <Paper variant="outlined" sx={{ px: 2 }}>
        <ProblemList problems={problems} onAsk={onAsk} collapseAfter={5} />
      </Paper>
    );
  }

  return (
    <div>
      <Typography
        variant="overline"
        component="h2"
        color="text.secondary"
        sx={{ display: 'block', mb: 1 }}
      >
        {isLoading || error
          ? 'Needs attention'
          : `Needs attention · ${problems.length}`}
      </Typography>
      {body}
    </div>
  );
};
