import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import { StatTile } from '@percona/peak-ui';
import { useMetricValue } from 'hooks/api/useMetrics';
import { useProblems } from 'hooks/api/useProblems';
import { type FC, useId } from 'react';
import { Messages as ProblemMessages } from 'webmcp/assistant/problems/problems.messages';
import { countBySeverity, type LevelCount } from './countBySeverity';
import { Messages } from './status.messages';

// A service reports while PMM can read at least one of its exporters.
export const SERVICES_REPORTING =
  'count(count by (service_name) (up{service_name!=""} == 1))';

interface TileProps {
  label: string;
  color: 'error' | 'warning' | 'info' | 'success';
  // Left out when PMM could not find out.
  value?: LevelCount;
  loading: boolean;
  noteId?: string;
}

const Tile: FC<TileProps> = ({ label, color, value, loading, noteId }) => (
  <StatTile
    size="small"
    aria-describedby={noteId}
    loading={loading}
    label={
      <Box
        component="span"
        sx={{ display: 'inline-flex', alignItems: 'center', gap: 1 }}
      >
        <Box
          component="span"
          aria-hidden
          sx={{
            width: 8,
            height: 8,
            borderRadius: '50%',
            bgcolor: value?.count ? `${color}.main` : 'text.disabled',
          }}
        />
        {label}
      </Box>
    }
    value={
      value
        ? value.atLeast
          ? Messages.atLeast(value.count)
          : value.count
        : Messages.unknown
    }
  />
);

// How PMM is doing at a glance. A number that PMM could not read, or not in full, says so.
export const StatusTiles: FC<{ end: Date }> = ({ end }) => {
  const noteId = useId();
  const problems = useProblems({ enabled: true });
  const services = useMetricValue(SERVICES_REPORTING, end);

  // After a failed refresh, the last list no longer says how things are.
  const found = problems.isError ? undefined : problems.data;
  const counts = found ? countBySeverity(found) : {};
  const skipped = [
    ...new Set(
      found?.skipped.map(
        ({ source }) => ProblemMessages.skippedSources[source] ?? source
      )
    ),
  ];
  const levelProps = {
    loading: problems.isPending,
    noteId: skipped.length > 0 ? noteId : undefined,
  };

  return (
    <Box component="section" aria-label={Messages.title}>
      <Box
        sx={{
          display: 'grid',
          gridTemplateColumns:
            'repeat(auto-fit, minmax(min(100%, 150px), 1fr))',
          gap: 2,
        }}
      >
        <Tile
          label={Messages.critical}
          color="error"
          value={counts.critical}
          {...levelProps}
        />
        <Tile
          label={Messages.warnings}
          color="warning"
          value={counts.warnings}
          {...levelProps}
        />
        <Tile
          label={Messages.notices}
          color="info"
          value={counts.notices}
          {...levelProps}
        />
        <Tile
          label={Messages.services}
          color="success"
          value={
            services.data === undefined
              ? undefined
              : { count: services.data ?? 0, atLeast: false }
          }
          loading={services.isPending}
        />
      </Box>
      {skipped.length > 0 && (
        <Typography
          id={noteId}
          variant="caption"
          color="text.secondary"
          component="p"
          sx={{ mt: 1 }}
        >
          {Messages.partial(skipped)}
        </Typography>
      )}
    </Box>
  );
};
