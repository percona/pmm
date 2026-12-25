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
import { shardRow, toClusterRows } from '../topology';
import { useOmTopology } from '../topologyHooks';
import type { OmClusterRow, OmTopologySnapshotEnvelope } from '../types';
import { clusterPath } from '../constants';
import { useOmBase } from '../useOmBase';
import { restartPendingFindings } from './ClusterDetails.attention';
import { Messages } from './ClusterDetails.messages';
import { detailsTitle } from './ClusterDetails.utils';
import { AtAGlance } from './components/at-a-glance';
import { ClusterHeader } from './components/cluster-header';
import { ClusterTrends, ShardedTrends } from './components/cluster-trends';
import { EventsTable } from './components/events-table';
import { MembersTable } from './components/members-table';
import { NeedsAttention } from './components/needs-attention';
import {
  useClusterAlerts,
  useClusterRecommendations,
} from './useClusterAttention';
import { useClusterMetrics } from './useClusterMetrics';
import { useShardedMetrics } from './useShardedMetrics';

const ClusterDetails = ({
  cluster,
  clusters,
  snapshot,
  parent,
}: {
  cluster: OmClusterRow;
  clusters: OmClusterRow[];
  snapshot: OmTopologySnapshotEnvelope;
  /** The sharded cluster, when this page shows one of its replica sets. */
  parent?: OmClusterRow;
}) => {
  const metrics = useClusterMetrics(cluster);
  const sharded = useShardedMetrics(cluster);
  const alerts = useClusterAlerts(cluster);
  const recommendations = useClusterRecommendations(cluster);
  const installs = useOmBootstrapRuns();
  const scans = useOmInventoryRuns({
    period: 'week',
    limit: WINDOWED_RUN_LIMIT,
  });
  const inventoryServices = useOmInventoryServices();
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
  const isSharded = cluster.type === 'CLUSTER_TYPE_SHARDED';
  const title = detailsTitle(cluster, parent);

  return (
    <Stack gap={3} data-testid="om-cluster-details">
      <ClusterHeader
        cluster={cluster}
        clusters={clusters}
        parent={parent}
        title={title}
        metrics={metrics.data}
        aside={<SnapshotBar envelope={snapshot} />}
      />
      {metrics.error && (
        <OmError
          placement="load"
          title={Messages.metricsError}
          messages={[Messages.metricsErrorDetail, metrics.error.message]}
        />
      )}
      <Box
        sx={{
          display: 'grid',
          gap: 3,
          gridTemplateColumns: {
            xs: '1fr',
            xl: 'minmax(0, 3fr) minmax(0, 2fr)',
          },
        }}
      >
        <AtAGlance
          cluster={cluster}
          title={title}
          metrics={metrics.data}
          metricsStatus={metrics.status}
          sharded={sharded}
        />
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
        shards={sharded.data?.shards}
      />
      {isSharded ? (
        <ShardedTrends cluster={cluster} sharded={sharded} />
      ) : (
        <ClusterTrends cluster={cluster} />
      )}
      <EventsTable events={events} />
    </Stack>
  );
};

/** One cluster, or one replica set of a sharded cluster, read out of the same snapshot the Fleet list shows. */
export const ClusterDetailsPage = () => {
  const { clusterId, replicaSet } = useParams();
  const base = useOmBase();
  const { data, isPending, isError, error } = useOmTopology();
  const clusters = useMemo(() => toClusterRows(data), [data]);
  const found = clusters.find((row) => row.id === clusterId);
  const cluster = useMemo(
    () => (found && replicaSet ? shardRow(found, replicaSet) : found),
    [found, replicaSet]
  );
  const parent = replicaSet ? found : undefined;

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

  if (parent && !cluster) {
    return (
      <EmptyState
        title={Messages.notFound.shardTitle}
        action={{
          label: Messages.notFound.backTo(detailsTitle(parent)),
          to: clusterPath(base, parent.id),
        }}
      >
        {Messages.notFound.shardBody}
      </EmptyState>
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
        parent={parent}
      />
    </ReadableTheme>
  );
};
