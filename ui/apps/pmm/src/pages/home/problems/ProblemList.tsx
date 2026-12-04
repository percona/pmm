import { FC } from 'react';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Chip from '@mui/material/Chip';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Problem } from 'types/home.types';

interface ProblemListProps {
  problems: Problem[];
  onAsk?: (prompt: string) => void;
}

const SOURCE_LABELS: Record<string, string> = {
  alert: 'Alert',
  health: 'Health',
  advisor: 'Advisor',
  qan: 'QAN',
};

const severityColor = (severity: string) => {
  switch (severity) {
    case 'critical':
    case 'error':
      return 'error';
    case 'warning':
      return 'warning';
    default:
      return 'info';
  }
};

const formatSince = (since: string) => {
  const date = new Date(since);
  return Number.isNaN(date.getTime()) ? '' : date.toLocaleString();
};

export const ProblemList: FC<ProblemListProps> = ({ problems, onAsk }) => {
  if (problems.length === 0) {
    return (
      <Typography variant="body2" color="text.secondary">
        Nothing needs attention
      </Typography>
    );
  }

  return (
    <Stack divider={<Box sx={{ borderTop: 1, borderColor: 'divider' }} />}>
      {problems.map((problem, i) => {
        const where = problem.service || problem.node;
        return (
          <Stack
            key={i}
            direction="row"
            spacing={2}
            alignItems="center"
            useFlexGap
            flexWrap="wrap"
            sx={{ py: 1 }}
          >
            <Chip
              size="small"
              label={problem.severity}
              color={severityColor(problem.severity)}
            />
            <Typography variant="body2" sx={{ fontWeight: 500 }}>
              {where}
            </Typography>
            <Typography variant="body2" sx={{ flex: 1 }}>
              {problem.what}
            </Typography>
            <Typography variant="caption" color="text.secondary">
              {SOURCE_LABELS[problem.source] ?? problem.source}
            </Typography>
            {problem.since && (
              <Typography variant="caption" color="text.secondary">
                {`since ${formatSince(problem.since)}`}
              </Typography>
            )}
            {problem.url && <Link href={problem.url}>Open</Link>}
            {onAsk && (
              <Button
                size="small"
                onClick={() =>
                  onAsk(`Investigate: ${problem.what} on ${where}`)
                }
              >
                Ask about this
              </Button>
            )}
          </Stack>
        );
      })}
    </Stack>
  );
};
