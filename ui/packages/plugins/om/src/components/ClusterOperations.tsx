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

import { useMemo, useState, type ReactNode } from 'react';
import { Box, MenuItem, Tooltip } from '@mui/material';
import { importableServicesOf, releasableClustersOf } from '../inventory';
import {
  isOperationBusy,
  isOperationPending,
  useOmOperations,
} from '../operationHooks';
import type { OmClusterRow, OmInventoryService } from '../types';
import { ImportDialog } from './ImportDialog';
import { ReleaseDialog } from './ReleaseDialog';

const CLUSTER_BUSY_TITLE = 'This cluster already has an operation in progress.';

export interface ClusterImportOperation {
  kind: 'import';
  seedServiceId: string;
  replicaSetName: string | null;
}

export interface ClusterReleaseOperation {
  kind: 'release';
  clusterId: string;
  clusterName: string | null;
}

export type ClusterOperation = ClusterImportOperation | ClusterReleaseOperation;

/**
 * Which operation a cluster row offers, read from the inventory services it joins by
 * service id, since the row's own id is the snapshot id and never keys an operation.
 */
export function clusterOperation(
  row: OmClusterRow,
  services: OmInventoryService[]
): ClusterOperation | null {
  const ids = new Set(
    row.services
      .map((service) => service.service_id)
      .filter((id): id is string => Boolean(id))
  );
  const clusterServices = services.filter((service) =>
    ids.has(service.service_id)
  );
  const [releasable] = releasableClustersOf({ services: clusterServices });
  if (releasable) {
    return {
      kind: 'release',
      clusterId: releasable.cluster_id,
      clusterName: releasable.name,
    };
  }
  const [importable] = importableServicesOf({ services: clusterServices });
  if (importable) {
    return {
      kind: 'import',
      seedServiceId: importable.service_id,
      replicaSetName: importable.name,
    };
  }
  return null;
}

/**
 * Import and Release for a cluster row, shared by the fleet table and the detail header:
 * the menu items each renders, the one dialog both drive, `activeProjectId` seeding import.
 */
export function useClusterOperations({
  services,
  activeProjectId,
}: {
  services: OmInventoryService[];
  activeProjectId?: string;
}) {
  const [importing, setImporting] = useState<ClusterImportOperation | null>(
    null
  );
  const [releasing, setReleasing] = useState<ClusterReleaseOperation | null>(
    null
  );
  const operations = useOmOperations();

  const busyClusterIds = useMemo(() => {
    const busy = new Set<string>();
    for (const op of operations.data ?? []) {
      if (op.cluster_id && isOperationBusy(op)) {
        busy.add(op.cluster_id);
      }
    }
    return busy;
  }, [operations.data]);
  const pendingClusterIds = useMemo(() => {
    const pending = new Set<string>();
    for (const op of operations.data ?? []) {
      if (op.cluster_id && isOperationPending(op)) {
        pending.add(op.cluster_id);
      }
    }
    return pending;
  }, [operations.data]);

  const operationFor = (row: OmClusterRow) => clusterOperation(row, services);

  const menuItemsFor = (row: OmClusterRow, close: () => void): ReactNode[] => {
    const operation = operationFor(row);
    if (!operation) {
      return [];
    }
    if (operation.kind === 'import') {
      return [
        <MenuItem
          key="om-import"
          onClick={() => {
            setImporting(operation);
            close();
          }}
        >
          Import {operation.replicaSetName ?? 'cluster'}
        </MenuItem>,
      ];
    }
    const pending = pendingClusterIds.has(operation.clusterId);
    const busy = busyClusterIds.has(operation.clusterId) && !pending;
    return [
      <Tooltip key="om-release" title={busy ? CLUSTER_BUSY_TITLE : ''}>
        <Box component="span">
          <MenuItem
            disabled={busy}
            onClick={() => {
              setReleasing(operation);
              close();
            }}
          >
            {pending ? 'Resume release' : 'Stop managing'}
          </MenuItem>
        </Box>
      </Tooltip>,
    ];
  };

  const dialogs = (
    <>
      {importing && (
        <ImportDialog
          seedServiceId={importing.seedServiceId}
          replicaSetName={importing.replicaSetName}
          initialProjectId={activeProjectId}
          onClose={() => setImporting(null)}
        />
      )}
      {releasing && (
        <ReleaseDialog
          clusterId={releasing.clusterId}
          clusterName={releasing.clusterName}
          onClose={() => setReleasing(null)}
        />
      )}
    </>
  );

  return { operationFor, menuItemsFor, dialogs };
}
