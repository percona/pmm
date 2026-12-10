import { FC } from 'react';
import Box from '@mui/material/Box';
import { StatTile } from '@percona/peak-ui';
import { useProblems } from 'hooks/api/useHome';
import { useInstantQuery } from 'hooks/api/useMetrics';
import { severityCounts } from '../home.utils';

export const SERVICES_REPORTING_EXPR =
  'count(count by (service_name) (up{service_name!=""} == 1))';

const NO_VALUE = '—';

interface StatusSummaryProps {
  now: Date;
}

interface TileProps {
  color: 'error' | 'warning' | 'info' | 'success';
  label: string;
  value?: number;
  loading: boolean;
}

const Tile: FC<TileProps> = ({ color, label, value, loading }) => (
  <Box data-testid="status-tile">
    <StatTile
      size="small"
      loading={loading}
      label={
        <Box
          component="span"
          sx={{ display: 'inline-flex', alignItems: 'center' }}
        >
          <Box
            component="span"
            sx={(theme) => ({
              width: 8,
              height: 8,
              mr: 1,
              borderRadius: '50%',
              bgcolor: theme.palette[color].main,
            })}
          />
          {label}
        </Box>
      }
      value={value ?? NO_VALUE}
    />
  </Box>
);

export const StatusSummary: FC<StatusSummaryProps> = ({ now }) => {
  const problems = useProblems();
  const services = useInstantQuery(SERVICES_REPORTING_EXPR, now);

  const counts = problems.data
    ? severityCounts(problems.data.problems)
    : undefined;

  return (
    <Box
      sx={{
        display: 'grid',
        gridTemplateColumns: { xs: 'repeat(2, 1fr)', md: 'repeat(4, 1fr)' },
        gap: 1.5,
      }}
    >
      <Tile
        color="error"
        label="Critical"
        value={counts?.critical}
        loading={problems.isLoading}
      />
      <Tile
        color="warning"
        label="Warnings"
        value={counts?.warnings}
        loading={problems.isLoading}
      />
      <Tile
        color="info"
        label="Notices"
        value={counts?.notices}
        loading={problems.isLoading}
      />
      <Tile
        color="success"
        label="Services reporting"
        value={services.data?.[0]?.value}
        loading={services.isLoading}
      />
    </Box>
  );
};
