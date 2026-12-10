import { FC } from 'react';
import Alert from '@mui/material/Alert';
import CircularProgress from '@mui/material/CircularProgress';
import Paper from '@mui/material/Paper';
import Typography from '@mui/material/Typography';
import { useProblems } from 'hooks/api/useHome';
import { ProblemList } from '../problems/ProblemList';

interface NeedsAttentionProps {
  onAsk: (prompt: string) => void;
}

export const NeedsAttention: FC<NeedsAttentionProps> = ({ onAsk }) => {
  const { data, isLoading, error } = useProblems();
  const problems = data?.problems ?? [];

  let body;
  if (isLoading) {
    body = <CircularProgress size={20} />;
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
