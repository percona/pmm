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
import LinearProgress from '@mui/material/LinearProgress';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import { useClusterOperations } from '../components/ClusterOperations';
import { EmptyState } from '../components/EmptyState';
import { OmError } from '../components/OmError';
import { RowOverflowMenu } from '../components/RowOverflowMenu';
import { SnapshotBar } from '../components/SnapshotBar';
import { FLEET_NOT_COLLECTED, OPERATIONS_DOC_URL } from '../constants';
import { useOmInventoryServices } from '../inventoryHooks';
import { toClusterRows } from '../topology';
import { useOmTopology } from '../topologyHooks';
import type { OmClusterRow } from '../types';
import { ClustersTable } from './components/clusters-table';
import { Messages } from './FleetClustersTab.messages';
import { clusterDisplayName } from './FleetClustersTab.utils';

export const FleetClustersTab = ({
  activeProjectId,
  filterProjectId,
}: {
  /** The fleet's active project, seeding an import launched from a row. */
  activeProjectId?: string;
  /** When set, show only the managed clusters in this project; unset shows the whole fleet. */
  filterProjectId?: string;
}) => {
  const { data, isPending, isError, error, dataUpdatedAt } = useOmTopology();
  const {
    data: inventoryServices,
    isError: inventoryFailed,
    error: inventoryError,
  } = useOmInventoryServices();
  const rows = useMemo(() => toClusterRows(data), [data]);
  const visibleRows = useMemo(
    () =>
      filterProjectId
        ? rows.filter(
            (row) => row.managed && row.project_id === filterProjectId
          )
        : rows,
    [rows, filterProjectId]
  );
  const operations = useClusterOperations({
    services: inventoryServices ?? [],
    activeProjectId,
  });
  const rowActions = (row: OmClusterRow) =>
    operations.operationFor(row) ? (
      <RowOverflowMenu label={Messages.actions.menu(clusterDisplayName(row))}>
        {(close) => operations.menuItemsFor(row, close)}
      </RowOverflowMenu>
    ) : null;

  if (isPending) {
    return <LinearProgress />;
  }

  if (isError) {
    // FleetPage renders the header and Sync, the way out of the first-run 503, above this.
    return (
      <OmError
        placement="load"
        title={Messages.load.error}
        messages={(error as Error)?.message}
      />
    );
  }

  return (
    <Stack gap={3}>
      <Stack gap={1}>
        <SnapshotBar envelope={data.snapshot} />
        {inventoryFailed && (
          <OmError
            placement="load"
            title={Messages.load.scanError}
            messages={[
              Messages.load.scanErrorDetail,
              inventoryError instanceof Error ? inventoryError.message : null,
            ]}
          />
        )}
      </Stack>

      {rows.length === 0 ? (
        <EmptyState title={Messages.empty.title}>
          {Messages.empty.intro}{' '}
          {data.snapshot.generated_at
            ? Messages.empty.noServices
            : FLEET_NOT_COLLECTED}{' '}
          <Link href={OPERATIONS_DOC_URL} target="_blank" rel="noopener">
            {Messages.empty.docLink}
          </Link>
        </EmptyState>
      ) : visibleRows.length === 0 ? (
        <EmptyState title={Messages.emptyProject.title}>
          {Messages.emptyProject.intro}
        </EmptyState>
      ) : (
        <ClustersTable
          rows={visibleRows}
          updatedAt={dataUpdatedAt}
          rowActions={rowActions}
          showManagedBadge={!filterProjectId}
        />
      )}
      {operations.dialogs}
    </Stack>
  );
};
