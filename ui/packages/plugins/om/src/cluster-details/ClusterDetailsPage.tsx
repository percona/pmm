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
import { useParams } from 'react-router-dom';
import Box from '@mui/material/Box';
import LinearProgress from '@mui/material/LinearProgress';
import Stack from '@mui/material/Stack';
import {
  clusterEvents,
  inventoryById,
  memberInventory,
  servicesByNode,
  sharedNodes,
} from '../cluster-events';
import { useClusterOperations } from '../components/ClusterOperations';
import { EmptyState } from '../components/EmptyState';
import { OmError } from '../components/OmError';
import { ReadableTheme } from '../components/ReadableTheme';
import { SnapshotBar } from '../components/SnapshotBar';
import { WINDOWED_RUN_LIMIT } from '../inventory';
import {
  useOmBootstrapRuns,
  useOmInventoryRuns,
  useOmInventoryServices,
} from '../inventoryHooks';
import { toClusterRows } from '../topology';
import { useOmTopology } from '../topologyHooks';
import type { OmClusterRow, OmTopologySnapshotEnvelope } from '../types';
import { useOmBase } from '../useOmBase';
import { restartPendingFindings } from './ClusterDetails.attention';
import { Messages } from './ClusterDetails.messages';
import { AtAGlance } from './components/at-a-glance';
import { ClusterHeader } from './components/cluster-header';
import { ClusterTrends } from './components/cluster-trends';
import { EventsTable } from './components/events-table';
import { MembersTable } from './components/members-table';
import { NeedsAttention } from './components/needs-attention';
import {
  useClusterAlerts,
  useClusterRecommendations,
} from './useClusterAttention';
import { useClusterMetrics } from './useClusterMetrics';

const ClusterDetails = ({
  cluster,
  clusters,
  snapshot,
}: {
  cluster: OmClusterRow;
  clusters: OmClusterRow[];
  snapshot: OmTopologySnapshotEnvelope;
}) => {
  const metrics = useClusterMetrics(cluster);
  const alerts = useClusterAlerts(cluster);
  const recommendations = useClusterRecommendations(cluster);
  const installs = useOmBootstrapRuns();
  const scans = useOmInventoryRuns({
    period: 'week',
    limit: WINDOWED_RUN_LIMIT,
  });
  const inventoryServices = useOmInventoryServices();
  const operations = useClusterOperations({
    services: inventoryServices.data ?? [],
  });
  const members = useMemo(
    () => memberInventory(cluster, inventoryById(inventoryServices.data ?? [])),
    [cluster, inventoryServices.data]
  );
  const events = useMemo(
    () =>
      clusterEvents({
        cluster,
        members,
        sharedNodes: sharedNodes(
          members,
          servicesByNode(inventoryServices.data ?? [])
        ),
        installs: installs.data ?? [],
        scans: scans.data ?? [],
        alerts: alerts.data,
        lastBackupAt: metrics.data?.lastBackupAt,
      }),
    [
      cluster,
      members,
      inventoryServices.data,
      installs.data,
      scans.data,
      alerts.data,
      metrics.data?.lastBackupAt,
    ]
  );
  const findings = useMemo(
    () => restartPendingFindings(cluster, members),
    [cluster, members]
  );
  const replicaSetLike = cluster.type !== 'CLUSTER_TYPE_SHARDED';

  return (
    <Stack
      gap={3}
      data-testid="om-cluster-details"
      sx={{
        scrollBehavior: 'smooth',
      }}
    >
      <ClusterHeader
        cluster={cluster}
        clusters={clusters}
        metrics={metrics.data}
        hasOperation={Boolean(operations.operationFor(cluster))}
        operationItems={(close) => operations.menuItemsFor(cluster, close)}
      />
      <Stack gap={1}>
        <SnapshotBar envelope={snapshot} />
        {metrics.error && (
          <OmError
            placement="load"
            title={Messages.metricsError}
            messages={[Messages.metricsErrorDetail, metrics.error.message]}
          />
        )}
      </Stack>
      <Box
        sx={{
          display: 'grid',
          gap: 3,
          gridTemplateColumns: {
            xs: '1fr',
            xl: replicaSetLike ? 'minmax(0, 3fr) minmax(0, 2fr)' : '1fr',
          },
          alignItems: 'start',
        }}
      >
        {replicaSetLike && (
          <AtAGlance
            cluster={cluster}
            metrics={metrics.data}
            metricsStatus={metrics.status}
          />
        )}
        <NeedsAttention
          alerts={alerts}
          findings={findings}
          events={events.filter((event) => event.category !== 'alert')}
          recommendations={recommendations}
        />
      </Box>
      <MembersTable
        cluster={cluster}
        metrics={metrics.data?.members}
        metricsStatus={metrics.status}
      />
      {replicaSetLike && <ClusterTrends cluster={cluster} />}
      <EventsTable events={events} />
      {operations.dialogs}
    </Stack>
  );
};

/** One cluster, read out of the same snapshot the Fleet list shows. */
export const ClusterDetailsPage = () => {
  const { clusterId } = useParams();
  const base = useOmBase();
  const { data, isPending, isError, error } = useOmTopology();
  const clusters = useMemo(() => toClusterRows(data), [data]);
  const cluster = clusters.find((row) => row.id === clusterId);

  if (isPending) {
    return <LinearProgress />;
  }

  if (isError) {
    return (
      <OmError
        placement="load"
        title={Messages.load.error}
        messages={(error as Error)?.message}
      />
    );
  }

  if (!cluster) {
    return (
      <EmptyState
        title={Messages.notFound.title}
        action={{ label: Messages.notFound.back, to: base }}
      >
        {Messages.notFound.body}
      </EmptyState>
    );
  }

  return (
    <ReadableTheme>
      <ClusterDetails
        cluster={cluster}
        clusters={clusters}
        snapshot={data.snapshot}
      />
    </ReadableTheme>
  );
};
