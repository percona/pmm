import { FC, useState } from 'react';
import AutoAwesome from '@mui/icons-material/AutoAwesome';
import OpenInNew from '@mui/icons-material/OpenInNew';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import IconButton from '@mui/material/IconButton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Chip, EmptyState } from '@percona/peak-ui';
import { Problem } from 'types/home.types';
import { formatAgo } from '../home.utils';

interface ProblemListProps {
  problems: Problem[];
  onAsk?: (prompt: string) => void;
  collapseAfter?: number;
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

export const ProblemList: FC<ProblemListProps> = ({
  problems,
  onAsk,
  collapseAfter,
}) => {
  const [expanded, setExpanded] = useState(false);

  if (problems.length === 0) {
    return <EmptyState size="small" title="Nothing needs attention" />;
  }

  const collapsible =
    collapseAfter !== undefined && problems.length > collapseAfter;
  const shown =
    collapsible && !expanded ? problems.slice(0, collapseAfter) : problems;
  const now = new Date();

  return (
    <Stack divider={<Box sx={{ borderTop: 1, borderColor: 'divider' }} />}>
      {shown.map((problem, i) => {
        const where = problem.service || problem.node;
        const color = severityColor(problem.severity);
        return (
          <Stack
            key={i}
            direction="row"
            spacing={1.5}
            alignItems="center"
            sx={{ py: 1, pr: 1 }}
          >
            <Box
              sx={(theme) => ({
                alignSelf: 'stretch',
                width: 3,
                borderRadius: 1,
                bgcolor: theme.palette[color].main,
              })}
            />
            <Chip size="small" label={problem.severity} color={color} />
            <Typography
              variant="body2"
              noWrap
              title={where}
              sx={{ fontWeight: 500, minWidth: 0, maxWidth: 220 }}
            >
              {where}
            </Typography>
            <Typography
              variant="body2"
              noWrap
              title={problem.what}
              sx={{ flex: 1, minWidth: 0 }}
            >
              {problem.what}
            </Typography>
            <Typography variant="caption" color="text.secondary">
              {SOURCE_LABELS[problem.source] ?? problem.source}
            </Typography>
            {problem.since && (
              <Typography
                variant="caption"
                color="text.secondary"
                title={new Date(problem.since).toLocaleString()}
              >
                {formatAgo(problem.since, now)}
              </Typography>
            )}
            {problem.url && (
              <IconButton
                size="small"
                component="a"
                href={problem.url}
                aria-label={`Open ${problem.what} on ${where} in PMM`}
              >
                <OpenInNew fontSize="small" />
              </IconButton>
            )}
            {onAsk && (
              <Button
                size="small"
                startIcon={<AutoAwesome />}
                aria-label={`Ask about ${problem.what} on ${where}`}
                onClick={() =>
                  onAsk(`Investigate: ${problem.what} on ${where}`)
                }
              >
                Ask
              </Button>
            )}
          </Stack>
        );
      })}
      {collapsible && (
        <Box sx={{ py: 0.5 }}>
          <Button size="small" onClick={() => setExpanded(!expanded)}>
            {expanded
              ? 'Show less'
              : `Show ${problems.length - collapseAfter} more`}
          </Button>
        </Box>
      )}
    </Stack>
  );
};
