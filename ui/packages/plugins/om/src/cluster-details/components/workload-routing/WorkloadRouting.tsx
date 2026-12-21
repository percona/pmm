/**
 * Copyright (C) 2026 Percona LLC
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <https://www.gnu.org/licenses/>.
 */

import { Link as RouterLink } from 'react-router-dom';
import Box from '@mui/material/Box';
import Divider from '@mui/material/Divider';
import Link from '@mui/material/Link';
import Paper from '@mui/material/Paper';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { DistributionBar, QueryStatsIcon } from '@percona/peak-ui';
import { memberHost } from '../../../cluster-events';
import { OmError } from '../../../components/OmError';
import { Unavailable } from '../../../components/Unavailable';
import {
  formatCompactNumber,
  formatMillis,
  formatPercent,
} from '../../../format';
import type { OmClusterRow } from '../../../types';
import { Messages } from '../../ClusterDetails.messages';
import type {
  ClusterWorkload,
  MetricsStatus,
} from '../../ClusterDetails.types';
import {
  compareMembers,
  memberRole,
  missingReason,
  qanPath,
} from '../../ClusterDetails.utils';
import { GlanceTile } from '../glance-tile';
import { SectionHeader } from '../section-header';
import { examinedPerReturned, ifRead } from './WorkloadRouting.utils';

const { workload: copy } = Messages;

const ReadRouting = ({
  cluster,
  workload,
}: {
  cluster: OmClusterRow;
  workload: ClusterWorkload;
}) => {
  const segments = [...cluster.services]
    .sort(compareMembers)
    .flatMap((service) => {
      const reads = service.service_id
        ? workload.readsByMember[service.service_id]
        : undefined;
      const role = memberRole(service);
      return reads === undefined
        ? []
        : [
            {
              id: service.service_id as string,
              label: `${memberHost(service)}${role ? ` (${Messages.roles[role].toLowerCase()})` : ''} · ${formatCompactNumber(reads)}/s`,
              value: reads,
            },
          ];
    });
  if (segments.length === 0) {
    return <Unavailable reason="metric_not_collected" />;
  }
  if (segments.every((segment) => segment.value === 0)) {
    return (
      <Typography variant="body2" color="text.secondary">
        {copy.noReadsInPeriod}
      </Typography>
    );
  }
  return <DistributionBar segments={segments} ariaLabel={copy.routingLabel} />;
};

export const WorkloadRouting = ({
  cluster,
  workload,
}: {
  cluster: OmClusterRow;
  workload: {
    data?: ClusterWorkload;
    status: MetricsStatus;
    error: Error | null;
  };
}) => {
  const { data, status } = workload;
  return (
    <Paper
      variant="outlined"
      sx={{ p: 2, minWidth: 0 }}
      data-testid="om-workload"
    >
      <SectionHeader title={copy.title} caption={copy.scope} />
      {workload.error && (
        <OmError
          placement="item"
          title={copy.error}
          messages={workload.error.message}
        />
      )}
      <Box data-testid="om-read-routing">
        <Typography variant="subtitle2" component="h3" sx={{ mb: 1 }}>
          {copy.routing}
        </Typography>
        {status === 'pending' ? (
          <Skeleton variant="rounded" height={32} />
        ) : data ? (
          <ReadRouting cluster={cluster} workload={data} />
        ) : (
          <Unavailable reason={missingReason(status)} />
        )}
      </Box>
      <Stack
        direction="row"
        alignItems="baseline"
        gap={1}
        sx={{ mt: 3, mb: 1 }}
      >
        <Typography variant="subtitle2" component="h3">
          {copy.workload}
        </Typography>
        <Typography variant="body2" color="text.secondary">
          {copy.period}
        </Typography>
      </Stack>
      <Box
        sx={{
          display: 'grid',
          gap: 1.5,
          gridTemplateColumns: {
            xs: 'repeat(2, minmax(0, 1fr))',
            sm: 'repeat(3, minmax(0, 1fr))',
          },
        }}
      >
        <GlanceTile
          title={copy.operations}
          value={ifRead(data?.operationsPerSecond, formatCompactNumber)}
          details={[
            ifRead(data?.readsPerSecond, (reads) =>
              copy.reads(formatCompactNumber(reads))
            ),
            ifRead(data?.writesPerSecond, (writes) =>
              copy.writes(formatCompactNumber(writes))
            ),
          ]}
          metricsStatus={status}
        />
        <GlanceTile
          title={copy.docs}
          value={data && examinedPerReturned(data)}
          details={[
            ifRead(data?.examinedPerSecond, (examined) =>
              copy.examined(formatCompactNumber(examined))
            ),
            ifRead(data?.returnedPerSecond, (returned) =>
              copy.returned(formatCompactNumber(returned))
            ),
          ]}
          metricsStatus={status}
        />
        <GlanceTile
          title={copy.transactions}
          value={ifRead(data?.transactionsPerSecond, formatCompactNumber)}
          details={[
            ifRead(data?.abortedRatio, (ratio) =>
              copy.aborted(formatPercent(ratio * 100))
            ),
          ]}
          metricsStatus={status}
        />
        <GlanceTile
          title={copy.readLatency}
          value={
            data?.readsPerSecond === 0
              ? copy.noReads
              : ifRead(data?.readLatencyMs, formatMillis)
          }
          details={[
            ifRead(data?.readLatencyBaselineMs, (baseline) =>
              Messages.glance.baseline(formatMillis(baseline))
            ),
          ]}
          metricsStatus={status}
        />
        {/* No metric counts slow operations, so this always reads "Not collected". */}
        <GlanceTile title={copy.slowOps} />
        <GlanceTile
          title={copy.writeConflicts}
          value={ifRead(data?.writeConflictsPerSecond, (conflicts) =>
            copy.perSecond(formatCompactNumber(conflicts))
          )}
          metricsStatus={status}
        />
      </Box>
      <Divider sx={{ mt: 2, mb: 1.5 }} />
      <Stack direction="row" justifyContent="flex-end">
        <Link
          component={RouterLink}
          to={qanPath(cluster)}
          underline="hover"
          variant="body2"
          sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.5 }}
        >
          {copy.qan}
          <QueryStatsIcon fontSize="small" />
        </Link>
      </Stack>
    </Paper>
  );
};
