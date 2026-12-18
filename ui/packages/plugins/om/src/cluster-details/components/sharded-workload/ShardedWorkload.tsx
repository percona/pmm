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

import { useMemo, useState } from 'react';
import Divider from '@mui/material/Divider';
import MenuItem from '@mui/material/MenuItem';
import Paper from '@mui/material/Paper';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { TimeSeriesChart, type TimeSeriesChartSeries } from '@percona/peak-ui';
import { OmError } from '../../../components/OmError';
import { formatMillis, formatRate, formatShare } from '../../../format';
import type { OmClusterRow } from '../../../types';
import {
  DEFAULT_WORKLOAD_RANGE,
  WORKLOAD_RANGES,
  WRITE_LATENCY_THRESHOLD_MS,
  type WorkloadRangeId,
} from '../../ClusterDetails.constants';
import { Messages } from '../../ClusterDetails.messages';
import { useShardedWorkload, useTopQuery } from '../../useShardedMetrics';
import { QanLink } from '../qan-link';
import { SectionHeader } from '../section-header';

const { shardedWorkload: copy } = Messages;

const THRESHOLD = {
  value: WRITE_LATENCY_THRESHOLD_MS,
  label: copy.threshold(formatMillis(WRITE_LATENCY_THRESHOLD_MS)),
};

const TopQuery = ({ cluster }: { cluster: OmClusterRow }) => {
  const topQuery = useTopQuery(cluster);
  const { data } = topQuery;
  return (
    <Stack
      direction="row"
      alignItems="center"
      justifyContent="space-between"
      gap={2}
      flexWrap="wrap"
      data-testid="om-top-query"
    >
      <Stack
        direction="row"
        alignItems="center"
        columnGap={1}
        sx={{ minWidth: 0, flex: 1 }}
      >
        <Typography
          variant="body2"
          color="text.secondary"
          noWrap
          sx={{ flexShrink: 0 }}
        >
          {copy.topQuery}
        </Typography>
        {topQuery.isPending ? (
          <Skeleton width={160} />
        ) : topQuery.error ? (
          <Typography variant="body2" color="text.secondary">
            {copy.topQueryError}
          </Typography>
        ) : data ? (
          <>
            <Typography
              variant="body2"
              title={data.fingerprint}
              noWrap
              sx={{ fontFamily: 'monospace', minWidth: 0 }}
            >
              {data.label}
            </Typography>
            {data.loadShare !== undefined && (
              <Typography
                variant="body2"
                color="text.secondary"
                noWrap
                sx={{ flexShrink: 0 }}
              >
                {copy.loadShare(formatShare(data.loadShare))}
              </Typography>
            )}
          </>
        ) : (
          <Typography variant="body2" color="text.secondary">
            {copy.noQueries}
          </Typography>
        )}
      </Stack>
      <QanLink cluster={cluster} label={copy.qan} />
    </Stack>
  );
};

/** Reads and writes through the routers and the slowest member's write latency, over a chosen period. */
export const ShardedWorkload = ({ cluster }: { cluster: OmClusterRow }) => {
  const [rangeId, setRangeId] = useState<WorkloadRangeId>(
    DEFAULT_WORKLOAD_RANGE
  );
  const workload = useShardedWorkload(cluster, rangeId);
  const { data, fetchedAt, rangeMs, stepMs } = workload;
  const series = useMemo(
    (): Record<'operations' | 'latency', TimeSeriesChartSeries[]> => ({
      operations: [
        {
          label: copy.reads,
          data: data?.readsPerSecond ?? [],
          color: 'chart3',
          area: true,
        },
        {
          label: copy.writes,
          data: data?.writesPerSecond ?? [],
          color: 'chart4',
          area: true,
        },
      ],
      latency: [
        {
          label: copy.writeLatencySeries,
          data: data?.writeLatencyMs ?? [],
          color: 'chart2',
          area: true,
        },
      ],
    }),
    [data]
  );
  const window = useMemo(
    () => ({ from: fetchedAt - rangeMs, to: fetchedAt, step: stepMs }),
    [fetchedAt, rangeMs, stepMs]
  );
  const loading = workload.status === 'pending';

  return (
    <Paper
      variant="outlined"
      sx={{ p: 2, minWidth: 0 }}
      data-testid="om-sharded-workload"
    >
      <Stack
        direction="row"
        justifyContent="space-between"
        alignItems="center"
        gap={2}
        sx={{ mb: 2 }}
      >
        <SectionHeader title={copy.title} caption={copy.caption} sx={{}} />
        <TextField
          select
          size="small"
          label={copy.range}
          value={rangeId}
          onChange={(event) =>
            setRangeId(event.target.value as WorkloadRangeId)
          }
          sx={{ minWidth: 160 }}
        >
          {(Object.keys(WORKLOAD_RANGES) as WorkloadRangeId[]).map((id) => (
            <MenuItem key={id} value={id}>
              {copy.ranges[id]}
            </MenuItem>
          ))}
        </TextField>
      </Stack>
      {workload.error ? (
        <OmError
          placement="item"
          title={copy.error}
          messages={workload.error.message}
        />
      ) : (
        <Stack gap={3}>
          <TimeSeriesChart
            title={copy.operations}
            series={series.operations}
            {...window}
            valueFormatter={formatRate}
            loading={loading}
            emptyText={copy.empty}
            height={180}
          />
          <TimeSeriesChart
            title={copy.writeLatency}
            series={series.latency}
            {...window}
            threshold={THRESHOLD}
            valueFormatter={formatMillis}
            loading={loading}
            emptyText={copy.empty}
            height={140}
          />
        </Stack>
      )}
      <Divider sx={{ mt: 2, mb: 1.5 }} />
      <TopQuery cluster={cluster} />
    </Paper>
  );
};
