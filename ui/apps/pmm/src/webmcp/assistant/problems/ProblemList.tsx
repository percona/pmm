import AutoAwesome from '@mui/icons-material/AutoAwesome';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Chip, EmptyState } from '@percona/peak-ui';
import { useTimezone } from 'hooks/utils/useTimezone';
import type { FC } from 'react';
import type { Problem, SkippedSource } from 'types/problems.types';
import { toRouterPath } from '../../uiState';
import { formatTime } from '../blocks/blocks.utils';
import { PathButton } from '../blocks/PathLink';
import type { QuestionData } from '../history/modelHistory';
import { Messages } from './problems.messages';
import {
  alertRuleUidsOf,
  describeSkipped,
  problemPrompt,
} from './problems.utils';

const SEVERITY_COLORS = {
  critical: 'error',
  error: 'error',
  warning: 'warning',
  notice: 'info',
} as const;

interface ProblemListProps {
  problems: Problem[];
  skipped: SkippedSource[];
  // Left out, the problems have no Ask button.
  onAsk?: (prompt: string, data: QuestionData) => void;
  tabIndex?: number;
}

export const ProblemList: FC<ProblemListProps> = ({
  problems,
  skipped,
  onAsk,
  tabIndex,
}) => {
  const timezone = useTimezone();
  const now = new Date();

  return (
    <div>
      {problems.length === 0 ? (
        <EmptyState size="small" title={Messages.empty} />
      ) : (
        <Box component="ul" sx={{ m: 0, p: 0, listStyle: 'none' }}>
          {problems.map((problem, i) => {
            const { severity, source, what, since } = problem;
            const path = problem.pmmUrl && toRouterPath(problem.pmmUrl);
            return (
              <Stack
                key={i}
                component="li"
                direction="row"
                alignItems="center"
                gap={0.5}
                sx={{
                  py: 1,
                  '& + &': { borderTop: 1, borderColor: 'divider' },
                }}
              >
                <Box sx={{ flex: 1, minWidth: 0 }}>
                  <Stack direction="row" alignItems="center" gap={1}>
                    <Chip
                      size="small"
                      label={Messages.severities[severity]}
                      color={SEVERITY_COLORS[severity]}
                    />
                    <Typography variant="caption" color="text.secondary" noWrap>
                      {[
                        Messages.sources[source],
                        since &&
                          Messages.since(formatTime(since, timezone, now)),
                      ]
                        .filter(Boolean)
                        .join(' · ')}
                    </Typography>
                  </Stack>
                  <Typography
                    variant="body2"
                    sx={{ mt: 0.5, overflowWrap: 'anywhere' }}
                  >
                    {what}
                  </Typography>
                  <Typography
                    variant="caption"
                    color="text.secondary"
                    component="p"
                    sx={{ overflowWrap: 'anywhere' }}
                  >
                    {problem.serviceName ?? problem.nodeName}
                  </Typography>
                </Box>
                {path && (
                  <PathButton
                    label={Messages.open(what)}
                    path={path}
                    tabIndex={tabIndex}
                  />
                )}
                {onAsk && (
                  <Button
                    size="small"
                    startIcon={<AutoAwesome />}
                    aria-label={
                      source === 'alert'
                        ? Messages.investigateAlert(what)
                        : Messages.askAbout(what)
                    }
                    tabIndex={tabIndex}
                    onClick={() =>
                      onAsk(problemPrompt(problem), {
                        alertRuleUids: alertRuleUidsOf(problem),
                      })
                    }
                    sx={{ flexShrink: 0 }}
                  >
                    {source === 'alert' ? Messages.investigate : Messages.ask}
                  </Button>
                )}
              </Stack>
            );
          })}
        </Box>
      )}
      {skipped.length > 0 && (
        <Typography
          variant="caption"
          color="text.secondary"
          component="p"
          sx={{ mt: 1 }}
        >
          {describeSkipped(skipped)}
        </Typography>
      )}
    </div>
  );
};
