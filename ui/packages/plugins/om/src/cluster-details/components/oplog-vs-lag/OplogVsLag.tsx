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

import { useMemo } from 'react';
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import { TimeSeriesChart, type TimeSeriesChartSeries } from '@percona/peak-ui';
import { OmError } from '../../../components/OmError';
import { SECONDS_PER_HOUR } from '../../ClusterDetails.constants';
import { Messages } from '../../ClusterDetails.messages';
import type { ClusterHistory, MetricsStatus } from '../../ClusterDetails.types';
import { SectionHeader } from '../section-header';
import { OPLOG_TARGET, STEP_MS, WINDOW_MS } from './OplogVsLag.constants';
import { formatHours, formatSeconds } from '../../../format';

const { history: copy } = Messages;

export const OplogVsLag = ({
  history,
}: {
  history: {
    data?: ClusterHistory;
    status: MetricsStatus;
    error: Error | null;
    /** When the history was read, as an epoch millisecond; the window ends there. */
    fetchedAt: number;
  };
}) => {
  const { data } = history;
  const series = useMemo(
    (): Record<string, TimeSeriesChartSeries[]> => ({
      oplog: [
        {
          label: copy.oplogSeries,
          data: (data?.oplogWindowSeconds ?? []).map((point) => ({
            ...point,
            value: point.value / SECONDS_PER_HOUR,
          })),
          color: 'chart1',
          area: true,
        },
      ],
      lag: [
        {
          label: copy.lagSeries,
          data: data?.replicationLagSeconds ?? [],
          color: 'chart2',
          area: true,
        },
      ],
    }),
    [data]
  );
  // The window the query asked for, so missing points show as gaps rather than off the axis.
  const window = useMemo(
    () => ({
      from: history.fetchedAt - WINDOW_MS,
      to: history.fetchedAt,
      step: STEP_MS,
    }),
    [history.fetchedAt]
  );
  const loading = history.status === 'pending';

  return (
    <Paper
      variant="outlined"
      sx={{ p: 2, minWidth: 0 }}
      data-testid="om-history"
    >
      <SectionHeader
        title={copy.title}
        caption={`${copy.period} · ${copy.step}`}
      />
      {history.error ? (
        <OmError
          placement="item"
          title={copy.error}
          messages={history.error.message}
        />
      ) : (
        <Stack gap={3}>
          <TimeSeriesChart
            title={copy.oplogWindow}
            series={series.oplog}
            {...window}
            threshold={OPLOG_TARGET}
            valueFormatter={formatHours}
            loading={loading}
            emptyText={copy.empty}
            height={180}
          />
          <TimeSeriesChart
            title={copy.replicationLag}
            series={series.lag}
            {...window}
            valueFormatter={formatSeconds}
            loading={loading}
            emptyText={copy.empty}
            height={140}
          />
        </Stack>
      )}
    </Paper>
  );
};
