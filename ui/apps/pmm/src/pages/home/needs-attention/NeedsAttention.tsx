import { FC } from 'react';
import Alert from '@mui/material/Alert';
import CircularProgress from '@mui/material/CircularProgress';
import { useProblems } from 'hooks/api/useHome';
import { ProblemList } from '../problems/ProblemList';

interface NeedsAttentionProps {
  onAsk: (prompt: string) => void;
}

export const NeedsAttention: FC<NeedsAttentionProps> = ({ onAsk }) => {
  const { data, isLoading, error } = useProblems();

  if (isLoading) {
    return <CircularProgress size={20} />;
  }

  if (error) {
    return <Alert severity="error">{error.message}</Alert>;
  }

  return <ProblemList problems={data?.problems ?? []} onAsk={onAsk} />;
};
