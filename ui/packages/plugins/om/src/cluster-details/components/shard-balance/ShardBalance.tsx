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
import Box from '@mui/material/Box';
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import InsightsOutlinedIcon from '@mui/icons-material/InsightsOutlined';
import { Table } from '@percona/peak-ui';
import { OmError } from '../../../components/OmError';
import { shardPath } from '../../../constants';
import { formatCompactNumber, formatShare } from '../../../format';
import type { OmClusterRow } from '../../../types';
import { useOmBase } from '../../../useOmBase';
import { useTableUrlState } from '../../../useTableUrlState';
import {
  SHARD_BALANCE_PAGE_SIZES,
  SHARD_BALANCE_TABLE_NAME,
  SHARD_BALANCE_URL_STATE,
} from '../../ClusterDetails.constants';
import { Messages } from '../../ClusterDetails.messages';
import { shardBalanceRows, shardInsight } from '../../ClusterDetails.shards';
import { clampPage } from '../../ClusterDetails.utils';
import type { ShardedMetricsState } from '../../useShardedMetrics';
import { GlanceTile } from '../glance-tile';
import { SectionHeader } from '../section-header';
import { shardColumns, type ShardTableRow } from './ShardBalance.constants';

const { shardBalance: copy } = Messages;

/** Each shard's part of the data beside its part of the last hour's writes and reads. */
export const ShardBalance = ({
  cluster,
  sharded,
}: {
  cluster: OmClusterRow;
  sharded: ShardedMetricsState;
}) => {
  const base = useOmBase();
  const { data, status, error } = sharded;
  const rows = useMemo(
    () => shardBalanceRows(cluster, data?.shards),
    [cluster, data?.shards]
  );
  const tableRows = useMemo<ShardTableRow[]>(
    () =>
      rows.map((row) => ({
        ...row,
        path: shardPath(base, cluster.id, row.name),
        status,
      })),
    [base, cluster.id, rows, status]
  );
  const longestName = Math.max(0, ...rows.map((row) => row.name.length));
  // Rebuilt only when the longest name changes, so the table keeps its column state.
  const columns = useMemo(() => shardColumns(longestName), [longestName]);
  const tableProps = useTableUrlState(SHARD_BALANCE_URL_STATE);
  const paginated = rows.length > SHARD_BALANCE_PAGE_SIZES[0];
  const insight = shardInsight(rows);
  const migrations =
    data?.migrationsCommitted === undefined &&
    data?.migrationsAborted === undefined
      ? undefined
      : {
          ok: Math.round(data.migrationsCommitted ?? 0),
          failed: Math.round(data.migrationsAborted ?? 0),
        };
  const moved = !!migrations && migrations.ok + migrations.failed > 0;

  return (
    <Paper
      variant="outlined"
      sx={{ p: 2, minWidth: 0, display: 'flex', flexDirection: 'column' }}
      data-testid="om-shard-balance"
    >
      <SectionHeader
        title={copy.title}
        caption={`${copy.caption} · ${copy.period}`}
      />
      {error && (
        <OmError
          placement="item"
          title={Messages.shardedMetricsError}
          messages={error.message}
        />
      )}
      <Table
        {...tableProps}
        tableName={SHARD_BALANCE_TABLE_NAME}
        columns={columns}
        data={tableRows}
        noDataMessage={copy.empty}
        getRowId={(row) => row.name}
        enablePagination={paginated}
        enableBottomToolbar={paginated}
        muiPaginationProps={{ rowsPerPageOptions: SHARD_BALANCE_PAGE_SIZES }}
        enableTopToolbar={false}
        enableColumnActions={false}
        enableColumnFilters={false}
        enableGlobalFilter={false}
        enableHiding={false}
        initialState={{ density: 'compact' }}
        state={{
          ...tableProps.state,
          pagination: clampPage(tableProps.state.pagination, rows.length),
        }}
      />
      {insight && (
        <Stack
          direction="row"
          gap={1}
          alignItems="flex-start"
          sx={{ mt: 1.5, color: 'text.secondary' }}
          data-testid="om-shard-insight"
        >
          <InsightsOutlinedIcon fontSize="small" />
          <Typography variant="body2">
            {copy.insight(
              insight.shard,
              formatShare(insight.loadShare),
              copy.loads[insight.load],
              formatShare(insight.dataShare)
            )}
          </Typography>
        </Stack>
      )}
      <Box
        sx={{
          display: 'grid',
          gridTemplateColumns: { xs: '1fr', sm: 'repeat(2, minmax(0, 1fr))' },
          gap: 1.5,
          mt: 'auto',
          pt: 2,
        }}
      >
        <GlanceTile
          title={copy.migrations}
          metricsStatus={status}
          value={
            migrations &&
            (moved
              ? formatCompactNumber(migrations.ok + migrations.failed)
              : copy.noMigrations)
          }
          status={
            moved ? (migrations.failed > 0 ? 'error' : 'success') : undefined
          }
          details={[
            migrations &&
              (moved
                ? copy.migrationsDetail(migrations.ok, migrations.failed)
                : copy.noMigrationsDetail),
          ]}
        />
        <GlanceTile
          title={copy.balancer}
          metricsStatus={status}
          value={
            data?.balancerEnabled === undefined
              ? undefined
              : data.balancerEnabled
                ? copy.enabled
                : copy.disabled
          }
          details={[
            data?.balancerRunning !== undefined &&
              (data.balancerRunning ? copy.running : copy.idle),
          ]}
        />
      </Box>
    </Paper>
  );
};
