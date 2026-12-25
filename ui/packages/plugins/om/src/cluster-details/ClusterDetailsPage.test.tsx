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

import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { OmServiceStatus, OmTopologyResponse } from '../types';
import type {
  ClusterHistory,
  ClusterMetrics,
  ClusterWorkload,
  MetricsStatus,
  ShardedMetrics,
  TopQuery,
} from './ClusterDetails.types';
import {
  cluster,
  inventoryService,
  replicaSetCluster,
  service,
  shardedCluster,
  topology,
} from '../../tests/fixtures';
import { LocationProbe, PmmTheme } from '../../tests/testUtils';
import { primitives } from '@percona/peak-ui';
import { ClusterDetailsPage } from './ClusterDetailsPage';

const {
  useOmTopology,
  useClusterMetrics,
  useClusterAlerts,
  useClusterRecommendations,
  useClusterTrends,
  useClusterHistory,
  useOmInventoryServices,
  useShardedMetrics,
  useShardedWorkload,
  useTopQuery,
} = vi.hoisted(() => ({
  useOmInventoryServices: vi.fn(),
  useOmTopology: vi.fn(),
  useClusterMetrics: vi.fn(),
  useClusterAlerts: vi.fn(),
  useClusterRecommendations: vi.fn(),
  useClusterTrends: vi.fn(),
  useClusterHistory: vi.fn(),
  useShardedMetrics: vi.fn(),
  useShardedWorkload: vi.fn(),
  useTopQuery: vi.fn(),
}));

vi.mock('../topologyHooks', () => ({ useOmTopology }));
vi.mock('./useClusterMetrics', () => ({ useClusterMetrics }));
vi.mock('./useClusterTrends', () => ({ useClusterTrends, useClusterHistory }));
vi.mock('./useShardedMetrics', () => ({
  useShardedMetrics,
  useShardedWorkload,
  useTopQuery,
}));
vi.mock('./useClusterAttention', () => ({
  useClusterAlerts,
  useClusterRecommendations,
}));
vi.mock('../inventoryHooks', () => ({
  useLastScanFinishedAt: () => ({ status: 'ready', finishedAt: null }),
  useOmBootstrapRuns: () => ({ data: [] }),
  useOmInventoryRuns: () => ({ data: [] }),
  useOmInventoryServices,
}));

const loaded = (data: OmTopologyResponse) =>
  useOmTopology.mockReturnValue({
    data,
    isPending: false,
    isError: false,
    error: null,
    dataUpdatedAt: 0,
  });

const withMetrics = (
  data: ClusterMetrics | undefined,
  rest: { status?: MetricsStatus; error?: Error | null } = {}
) =>
  useClusterMetrics.mockReturnValue({
    data,
    status: 'ready',
    error: null,
    ...rest,
  });

const tile = (title: string) =>
  screen
    .getAllByTestId('om-glance-tile')
    .find((element) => element.textContent?.includes(title)) as HTMLElement;

const withTrends = ({
  history,
  workload,
  historyError = null,
  workloadError = null,
  workloadStatus = workloadError ? 'unavailable' : 'ready',
}: {
  history?: ClusterHistory;
  workload?: ClusterWorkload;
  historyError?: Error | null;
  workloadError?: Error | null;
  workloadStatus?: MetricsStatus;
} = {}) => {
  const historyState = {
    data: history,
    status: historyError ? 'unavailable' : 'ready',
    error: historyError,
    fetchedAt: Date.UTC(2026, 11, 14),
  };
  useClusterHistory.mockReturnValue(historyState);
  useClusterTrends.mockReturnValue({
    history: historyState,
    workload: {
      data: workload,
      status: workloadStatus,
      error: workloadError,
    },
  });
};

const withSharded = (
  data: ShardedMetrics | undefined,
  rest: { status?: MetricsStatus; error?: Error | null } = {}
) =>
  useShardedMetrics.mockReturnValue({
    data,
    status: 'ready',
    error: null,
    ...rest,
  });

const withTopQuery = (data: TopQuery | null) =>
  useTopQuery.mockReturnValue({ data, isPending: false, error: null });

const shardedReadings = (): ShardedMetrics => ({
  shards: {
    'rs-a': {
      sizeBytes: 1.5 * 1024 ** 3,
      writesPerSecond: 90,
      readsPerSecond: 10,
      majorityLagMs: 4,
    },
    'rs-b': {
      sizeBytes: 4.5 * 1024 ** 3,
      writesPerSecond: 10,
      readsPerSecond: 30,
      majorityLagMs: 120,
    },
  },
  readLatencyMs: { 'shard-a-1-id': 2.5, 'mongos-1-id': 3 },
  writeLatencyMs: { 'shard-b-1-id': 42, 'mongos-1-id': 80 },
  routerPeaks: {
    'mongos-2-id': { connections: 290, at: Date.UTC(2026, 11, 14, 10) },
  },
  migrationsCommitted: 17,
  migrationsAborted: 1,
  balancerEnabled: true,
  flowControlLagged: false,
});

/** The sharded cluster with the shard-a member in this status. */
const withShardMember = (status: OmServiceStatus) =>
  loaded(
    topology([
      {
        env_name: 'production',
        clusters: [
          shardedCluster({
            id: 'sharded-id',
            services: shardedCluster().services.map((member) =>
              member.service_name === 'shard-a-1'
                ? { ...member, status }
                : member
            ),
          }),
        ],
      },
    ])
  );

const sectionOf = (testId: string) => within(screen.getByTestId(testId));

/** Shard balance's body rows, each led by its shard's link. */
const shardRows = () =>
  within(screen.getByTestId('om-shard-balance'))
    .getAllByRole('row')
    .filter((row) => within(row).queryByRole('link'));

/** The sharded cluster with this many shards of one member each, named rs-01 onwards. */
const withShards = (count: number) => {
  const [routers, config] = [
    shardedCluster().services.filter(
      (member) => member.process_role === 'PROCESS_ROLE_MONGOS'
    ),
    shardedCluster().services.filter(
      (member) => member.process_role === 'PROCESS_ROLE_CONFIGSVR'
    ),
  ];
  const names = Array.from(
    { length: count },
    (_, index) => `rs-${String(index + 1).padStart(2, '0')}`
  );
  loaded(
    topology([
      {
        env_name: 'production',
        clusters: [
          shardedCluster({
            id: 'sharded-id',
            services: [
              ...routers,
              ...config,
              ...names.map((name) =>
                service({
                  service_id: `${name}-id`,
                  service_name: name,
                  endpoint: `${name}:27018`,
                  replication_set: name,
                  process_role: 'PROCESS_ROLE_SHARDSVR',
                })
              ),
            ],
          }),
        ],
      },
    ])
  );
  return names;
};

const readings = (): ClusterMetrics => ({
  members: {
    'rpt-1-id': {
      opsPerSecond: 3100,
      errorRatio: 0.0005,
      connections: 340,
      diskFreeBytes: 180 * 1024 ** 3,
    },
    'rpt-3-id': { diskFreeBytes: 61 * 1024 ** 3, diskDaysLeft: 26.4 },
  },
  region: 'eu-central-1',
  fcv: 6,
  writeLatencyMs: 31.2,
  writeLatencyBaselineMs: 18,
  writesIdle: false,
  lastBackupAt: null,
  pitrEnabled: true,
});

/** The replica set with its third member in this status. */
const withThirdMember = (status: OmServiceStatus) =>
  loaded(
    topology([
      {
        env_name: 'production',
        clusters: [
          replicaSetCluster({
            id: 'rs-id',
            services: replicaSetCluster().services.map((member, index) =>
              index === 2 ? { ...member, status } : member
            ),
          }),
        ],
      },
    ])
  );

const estate = () =>
  topology([
    {
      env_name: 'production',
      clusters: [
        replicaSetCluster({ id: 'rs-id' }),
        shardedCluster({ id: 'sharded-id' }),
        cluster({
          id: 'solo-id',
          name: 'solo',
          type: 'CLUSTER_TYPE_STANDALONE',
          services: [service({ service_name: 'solo-1', endpoint: 'solo:1' })],
        }),
      ],
    },
  ]);

const page = (
  <>
    <ClusterDetailsPage />
    <LocationProbe />
  </>
);

/** The cluster's page, or one of its replica sets' when one is named. */
const renderPage = (clusterId: string, replicaSet?: string) =>
  render(
    <MemoryRouter
      initialEntries={[
        `/operations/clusters/${clusterId}${replicaSet ? `/shards/${replicaSet}` : ''}`,
      ]}
    >
      <Routes>
        <Route path="/operations/clusters/:clusterId" element={page} />
        <Route
          path="/operations/clusters/:clusterId/shards/:replicaSet"
          element={page}
        />
        <Route path="*" element={<LocationProbe />} />
      </Routes>
    </MemoryRouter>,
    { wrapper: PmmTheme }
  );

const memberRows = () =>
  within(screen.getByTestId('om-members-section'))
    .getAllByRole('row')
    .filter((row) => within(row).queryByTestId('om-service-status'));

describe('ClusterDetailsPage', () => {
  beforeEach(() => {
    loaded(estate());
    withMetrics(readings());
    withTrends();
    withSharded(undefined);
    withTopQuery(null);
    useShardedWorkload.mockReturnValue({
      data: undefined,
      status: 'ready',
      error: null,
      fetchedAt: Date.UTC(2026, 11, 14),
      rangeMs: 6 * 3_600_000,
      stepMs: 180_000,
    });
    useOmInventoryServices.mockReturnValue({ data: [] });
    useClusterAlerts.mockReturnValue({
      data: [],
      isPending: false,
      error: null,
    });
    useClusterRecommendations.mockReturnValue({
      data: [],
      notRun: 0,
      isPending: false,
      forbidden: false,
      error: null,
    });
  });

  it('shows progress while the snapshot loads', () => {
    useOmTopology.mockReturnValue({ isPending: true });
    renderPage('rs-id');

    expect(screen.getByRole('progressbar')).toBeInTheDocument();
  });

  it('says why when the snapshot cannot be read', () => {
    useOmTopology.mockReturnValue({
      isPending: false,
      isError: true,
      error: new Error('boom'),
    });
    renderPage('rs-id');

    expect(screen.getByText('Could not load the cluster')).toBeInTheDocument();
    expect(screen.getByText('boom')).toBeInTheDocument();
  });

  it('leads back to Fleet for an id no cluster has', () => {
    renderPage('gone');

    expect(screen.getByText('Cluster not found')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Back to Fleet' })).toHaveAttribute(
      'href',
      '/operations'
    );
  });

  it('heads a replica set with its name, health and facts', () => {
    renderPage('rs-id');

    expect(
      screen.getByRole('heading', { level: 1, name: 'reporting' })
    ).toBeInTheDocument();
    expect(screen.getByTestId('om-cluster-health')).toHaveTextContent(
      'Healthy'
    );
    const chips = screen.getByTestId('om-cluster-chips');
    expect(chips).toHaveTextContent('Replica setrs-reporting');
    expect(chips).toHaveTextContent('3 members');
    expect(chips).toHaveTextContent('7.0.39-21');
    expect(chips).toHaveTextContent('production');
  });

  it('counts a sharded cluster’s shards beside its members', () => {
    renderPage('sharded-id');

    expect(screen.getByTestId('om-cluster-chips')).toHaveTextContent(
      '2 shards5 members'
    );
  });

  it('leads back through Operations and Fleet to the cluster switcher', () => {
    renderPage('rs-id');

    const crumbs = within(screen.getByTestId('om-breadcrumbs'));
    expect(
      crumbs.getAllByRole('link').map((link) => link.getAttribute('href'))
    ).toEqual(['/operations', '/operations']);
    expect(crumbs.getByRole('link', { name: 'Fleet' })).toBeVisible();
    expect(
      crumbs.getByRole('button', { name: 'Switch cluster' })
    ).toBeVisible();
  });

  describe('one replica set of a sharded cluster', () => {
    it('heads the page with the replica set, under its cluster', () => {
      renderPage('sharded-id', 'rs-a');

      expect(
        screen.getByRole('heading', { level: 1, name: 'rs-a' })
      ).toBeInTheDocument();
      const crumbs = within(screen.getByTestId('om-breadcrumbs'));
      expect(
        crumbs.getAllByRole('link').map((link) => link.getAttribute('href'))
      ).toEqual([
        '/operations',
        '/operations',
        '/operations/clusters/sharded-id',
      ]);
      expect(crumbs.getByRole('link', { name: 'orders' })).toBeVisible();
      expect(
        crumbs.queryByRole('button', { name: 'Switch cluster' })
      ).not.toBeInTheDocument();
      expect(
        crumbs.getByRole('button', { name: 'Switch replica set' })
      ).toHaveTextContent('rs-a');
      const chips = screen.getByTestId('om-cluster-chips');
      expect(chips).toHaveTextContent('Replica setrs-a');
      expect(chips).toHaveTextContent('1 member');
      expect(
        screen.getByRole('link', { name: 'Monitoring dashboard' })
      ).toHaveAttribute(
        'href',
        '/graph/d/mongodb-replicaset-summary/mongodb-replset-summary?var-environment=production&var-cluster=orders&var-rs_nm=rs-a'
      );
    });

    it('shows only its members, with the replica set’s sections', () => {
      renderPage('sharded-id', 'configRS');

      expect(memberRows().map((row) => row.textContent)).toEqual([
        expect.stringContaining('cfg-1:27019'),
      ]);
      expect(screen.queryByTestId('om-member-group')).not.toBeInTheDocument();
      expect(screen.getByTestId('om-workload')).toBeInTheDocument();
      expect(screen.queryByTestId('om-shard-balance')).not.toBeInTheDocument();
    });

    it('switches to another replica set of the cluster', () => {
      renderPage('sharded-id', 'rs-a');
      fireEvent.click(
        screen.getByRole('button', { name: 'Switch replica set' })
      );

      const items = screen.getAllByRole('menuitem');
      expect(items.map((item) => item.textContent)).toEqual([
        'Healthyrs-aShard',
        'Healthyrs-bShard',
        'HealthyconfigRSConfig servers',
      ]);
      expect(items[0]).toHaveClass('Mui-selected');
      fireEvent.click(items[2]);
      expect(screen.getByTestId('location')).toHaveTextContent(
        '/operations/clusters/sharded-id/shards/configRS'
      );
    });

    it('leads back to its cluster for a name it has no replica set by', () => {
      renderPage('sharded-id', 'rs-z');

      expect(screen.getByText('Replica set not found')).toBeInTheDocument();
      expect(
        screen.getByRole('link', { name: 'Back to orders' })
      ).toHaveAttribute('href', '/operations/clusters/sharded-id');
    });
  });

  it('links to the cluster’s monitoring dashboard', () => {
    renderPage('rs-id');

    expect(
      screen.getByRole('link', { name: 'Monitoring dashboard' })
    ).toHaveAttribute(
      'href',
      '/graph/d/mongodb-replicaset-summary/mongodb-replset-summary?var-environment=production&var-cluster=reporting&var-rs_nm=rs-reporting'
    );
  });

  it('offers the connection string to copy', () => {
    renderPage('rs-id');

    expect(screen.getByTestId('om-connection-string-value')).toHaveTextContent(
      'mongodb://rpt-1.eu:27017,rpt-3.eu:27017,rpt-2.eu:27017/?replicaSet=rs-reporting'
    );
    expect(
      within(screen.getByTestId('om-connection-string')).getByRole('button', {
        name: /copy/i,
      })
    ).toBeInTheDocument();
  });

  describe('switcher', () => {
    const open = () =>
      fireEvent.click(screen.getByRole('button', { name: 'Switch cluster' }));

    it('lists every cluster by name and marks the current one', () => {
      renderPage('rs-id');
      open();

      const items = screen.getAllByRole('menuitem');
      expect(items.map((item) => item.textContent)).toEqual([
        'HealthyordersSharded · production',
        'HealthyreportingReplica set · production',
        'HealthysoloStandalone · production',
      ]);
      expect(items[1]).toHaveClass('Mui-selected');
    });

    it('narrows the list as the reader types', () => {
      renderPage('rs-id');
      open();
      fireEvent.change(
        screen.getByRole('textbox', { name: 'Find a cluster' }),
        {
          target: { value: 'ORD' },
        }
      );

      expect(screen.getAllByRole('menuitem')).toHaveLength(1);
      fireEvent.change(
        screen.getByRole('textbox', { name: 'Find a cluster' }),
        {
          target: { value: 'nothing' },
        }
      );
      expect(screen.getByText('No clusters match')).toBeInTheDocument();
    });

    it('opens the picked cluster', () => {
      renderPage('rs-id');
      open();
      fireEvent.click(screen.getByRole('menuitem', { name: /orders/ }));

      expect(screen.getByTestId('location')).toHaveTextContent(
        '/operations/clusters/sharded-id'
      );
    });
  });

  describe('members', () => {
    it('sums up how many are reachable', () => {
      renderPage('rs-id');

      expect(screen.getByTestId('om-members-reachable')).toHaveTextContent(
        '3 / 3 reachable'
      );
      expect(screen.getByText('all healthy')).toBeInTheDocument();
    });

    it('lists the primary first, with its role and no lag of its own', () => {
      renderPage('rs-id');

      const rows = memberRows();
      expect(rows.map((row) => row.textContent)).toEqual([
        expect.stringContaining('rpt-1.eu'),
        expect.stringContaining('rpt-2.eu'),
        expect.stringContaining('rpt-3.eu'),
      ]);
      expect(rows[0]).toHaveTextContent('Primary');
      expect(rows[1]).toHaveTextContent('Secondary');
      expect(within(rows[2]).getByTestId('om-threshold-error')).toBeVisible();
    });

    it('flags an oplog window below an hour', () => {
      renderPage('rs-id');

      expect(
        within(memberRows()[0]).getByTestId('om-threshold-error')
      ).toBeVisible();
    });

    it('links each hostname to the member’s dashboard', () => {
      renderPage('rs-id');

      expect(
        screen.getByRole('link', { name: 'rpt-2.eu:27017' })
      ).toHaveAttribute(
        'href',
        '/graph/d/mongodb-instance-summary/mongodb-instance-summary?var-service_name=rpt-2'
      );
    });

    it('opens a member’s dashboards from its menu', () => {
      renderPage('rs-id');
      fireEvent.click(
        screen.getByRole('button', { name: 'Actions for rpt-1.eu:27017' })
      );

      const items = screen.getAllByRole('menuitem');
      expect(items).toHaveLength(1);
      expect(items[0]).toHaveTextContent('Open in PMM dashboards');
      expect(items[0]).toHaveAttribute(
        'href',
        '/graph/d/mongodb-instance-summary/mongodb-instance-summary?var-service_name=rpt-1'
      );
    });

    it('links a router to its Router Summary dashboard, from its hostname and its menu', () => {
      renderPage('sharded-id');
      const routerDashboard =
        '/graph/d/mongodb-router-summary/mongodb-router-summary?var-environment=production&var-cluster=orders&var-service_name=mongos-1';

      expect(
        screen.getByRole('link', { name: 'mongos-1:27017' })
      ).toHaveAttribute('href', routerDashboard);
      fireEvent.click(
        screen.getByRole('button', { name: 'Actions for mongos-1:27017' })
      );
      expect(screen.getByRole('menuitem')).toHaveAttribute(
        'href',
        routerDashboard
      );
    });

    it('groups a sharded cluster into routers, config servers and shards', () => {
      renderPage('sharded-id');

      expect(
        screen
          .getAllByTestId('om-member-group')
          .map((group) => group.textContent)
      ).toEqual([
        'Routers2 routers',
        'Config serversconfigRS1 member',
        'rs-a1 member',
        'rs-b1 member',
      ]);
      const [expandHeader] = within(
        screen.getByTestId('om-members-section')
      ).getAllByRole('columnheader');
      expect(expandHeader).not.toHaveTextContent('Expand');
      expect(
        within(expandHeader).getByRole('button', {
          name: /^(Expand|Collapse) all$/,
        })
      ).toBeVisible();
    });

    it('keeps the groups in order while sorting the members', () => {
      renderPage('sharded-id');
      const groups = () =>
        screen
          .getAllByTestId('om-member-group')
          .map((group) => group.textContent);
      const order = groups();

      for (const column of ['Role', 'Oplog window']) {
        const header = screen.getByRole('columnheader', {
          name: new RegExp(`^${column}`),
        });
        fireEvent.click(within(header).getByRole('button', { name: /Sort/ }));
        expect(groups()).toEqual(order);
        fireEvent.click(within(header).getByRole('button', { name: /Sort/ }));
        expect(groups()).toEqual(order);
      }
    });
  });

  describe('trends', () => {
    it('shows the history and workload for a replica set, and the shards’ sections for a sharded cluster', () => {
      const { unmount } = renderPage('rs-id');
      expect(
        within(screen.getByTestId('om-history')).getByRole('heading', {
          name: 'Oplog window vs replication lag',
        })
      ).toBeVisible();
      expect(
        within(screen.getByTestId('om-workload')).getByRole('heading', {
          name: 'Workload and read routing',
        })
      ).toBeVisible();
      unmount();

      renderPage('sharded-id');
      expect(screen.getByTestId('om-history')).toBeInTheDocument();
      expect(screen.getByTestId('om-shard-balance')).toBeInTheDocument();
      expect(screen.getByTestId('om-sharded-workload')).toBeInTheDocument();
      expect(screen.queryByTestId('om-workload')).not.toBeInTheDocument();
    });

    it('splits the reads by member and sums up the workload', () => {
      withTrends({
        workload: {
          readsByMember: { 'rpt-1-id': 120, 'rpt-3-id': 30, 'rpt-2-id': 0 },
          operationsPerSecond: 200,
          readsPerSecond: 150,
          writesPerSecond: 50,
        },
      });
      renderPage('rs-id');

      const workload = within(screen.getByTestId('om-workload'));
      expect(
        workload.getByRole('list', { name: 'Reads by member' })
      ).toBeInTheDocument();
      expect(
        workload.getByText('rpt-1.eu:27017 (primary) · 120/s')
      ).toBeVisible();
      expect(
        workload.getByText('rpt-3.eu:27017 (secondary) · 30/s')
      ).toBeVisible();
      expect(workload.getByText('150 reads')).toBeVisible();
      expect(workload.getByText('50 writes')).toBeVisible();
    });

    it('shows no reads in both the routing and the latency, whatever the oplog fetches took', () => {
      withTrends({
        workload: {
          readsByMember: { 'rpt-1-id': 0 },
          readsPerSecond: 0,
          readLatencyMs: 1.2,
        },
      });
      renderPage('rs-id');

      expect(
        within(screen.getByTestId('om-workload')).getByText(
          'No reads in the last hour.'
        )
      ).toBeVisible();
      expect(tile('Read latency (avg)')).toHaveTextContent('No reads');
      expect(tile('Read latency (avg)')).not.toHaveTextContent('1.2 ms');
    });

    it('shows the read latency of a cluster that served reads', () => {
      withTrends({
        workload: {
          readsByMember: { 'rpt-1-id': 3 },
          readsPerSecond: 3,
          readLatencyMs: 1.2,
        },
      });
      renderPage('rs-id');

      expect(tile('Read latency (avg)')).toHaveTextContent('1.2 ms');
    });

    it('holds the read routing place while the workload loads', () => {
      withTrends({ workloadStatus: 'pending' });
      renderPage('rs-id');

      expect(
        screen.getByTestId('om-read-routing').querySelector('.MuiSkeleton-root')
      ).not.toBeNull();
    });

    it('marks the read routing unavailable when the workload fails', () => {
      withTrends({ workloadError: new Error('workload failed') });
      renderPage('rs-id');

      expect(
        within(screen.getByTestId('om-read-routing')).getByLabelText(
          /^Metrics unavailable/
        )
      ).toBeInTheDocument();
    });

    it('marks the read routing not collected rather than idle without read counters', () => {
      withTrends({ workload: { readsByMember: {} } });
      renderPage('rs-id');

      const routing = within(screen.getByTestId('om-read-routing'));
      expect(routing.getByLabelText(/^Not collected/)).toBeInTheDocument();
      expect(routing.queryByText('No reads in the last hour.')).toBeNull();
    });

    it('opens Query Analytics on the cluster’s members', () => {
      renderPage('rs-id');

      expect(
        screen.getByRole('link', {
          name: 'Analyze slow queries in Query Analytics (QAN)',
        })
      ).toHaveAttribute(
        'href',
        '/graph/d/pmm-qan/pmm-query-analytics?from=now-1h&to=now&var-service_name=rpt-1&var-service_name=rpt-3&var-service_name=rpt-2'
      );
    });

    it('explains a history or workload that could not be read', () => {
      withTrends({
        historyError: new Error('history failed'),
        workloadError: new Error('workload failed'),
      });
      renderPage('rs-id');

      expect(
        within(screen.getByTestId('om-history')).getByTestId('om-error')
      ).toHaveTextContent(
        'Could not read the oplog window and lag history: history failed'
      );
      expect(
        within(screen.getByTestId('om-workload')).getByTestId('om-error')
      ).toHaveTextContent("Couldn't load the workload: workload failed");
    });
  });

  describe('metrics', () => {
    it('adds FCV and region to the header', () => {
      renderPage('rs-id');

      const chips = screen.getByTestId('om-cluster-chips');
      expect(chips).toHaveTextContent('FCV 6.0');
      expect(
        within(chips).getByTitle('Feature compatibility version (FCV)')
      ).toBeInTheDocument();
      expect(chips).toHaveTextContent('eu-central-1');
    });

    it('sums up a replica set at a glance', () => {
      renderPage('rs-id');

      expect(tile('Min oplog window')).toHaveTextContent(
        /55m.*rpt-1\.eu:27017.*target ≥ 1h/
      );
      expect(
        within(tile('Min oplog window')).getByTestId('om-glance-status-error')
      ).toBeInTheDocument();
      expect(tile('Last successful backup')).toHaveTextContent(
        'No Percona Backup for MongoDB (PBM) backup foundPoint-in-time recovery (PITR) on'
      );
      expect(tile('Lowest free disk')).toHaveTextContent(
        '61 GiBrpt-3.eu:27017full in about 26 days, based on disk use in the last 6 hours'
      );
      expect(tile('Write latency (avg)')).toHaveTextContent(
        '31 mslast 5 min7-day average 18 ms'
      );
      expect(tile('Failover candidate')).toHaveTextContent(
        /rpt-2\.eu:27017.*lag 0s.*next: rpt-3\.eu:27017 \(lag 45s\)/
      );
      expect(tile('Members up')).toHaveTextContent(
        '3 / 3majority needs 2tolerates 1 failure'
      );
    });

    it('marks Members up as critical once any member is down', () => {
      withThirdMember('SERVICE_STATUS_DOWN');
      renderPage('rs-id');

      expect(tile('Members up')).toHaveTextContent('2 / 3');
      expect(
        within(tile('Members up')).getByTestId('om-glance-status-error')
      ).toBeInTheDocument();
      expect(screen.getByTestId('om-cluster-diagram')).toHaveStyle({
        color: primitives.tech.redis[500],
      });
    });

    it('draws a healthy cluster in the neutral tone', () => {
      renderPage('rs-id');

      expect(screen.getByTestId('om-cluster-diagram')).not.toHaveStyle({
        color: primitives.tech.redis[500],
      });
      expect(screen.getByTestId('om-cluster-diagram')).toHaveTextContent(
        'reporting'
      );
    });

    it('draws an unknown cluster in the same neutral tone as a healthy one', () => {
      const { unmount } = renderPage('rs-id');
      const healthy = getComputedStyle(
        screen.getByTestId('om-cluster-diagram')
      ).color;
      unmount();
      withThirdMember('SERVICE_STATUS_UNSPECIFIED');
      renderPage('rs-id');

      expect(screen.getByTestId('om-cluster-diagram')).toHaveStyle({
        color: healthy,
      });
    });

    it('says an idle cluster has no writes rather than an uncollected latency', () => {
      withMetrics({
        ...readings(),
        writeLatencyMs: undefined,
        writesIdle: true,
      });
      renderPage('rs-id');

      expect(tile('Write latency (avg)')).toHaveTextContent('No writes');
      expect(
        within(tile('Write latency (avg)')).queryByLabelText(/^Not collected/)
      ).toBeNull();
    });

    it('leaves the replica set tiles off a standalone', () => {
      renderPage('solo-id');
      expect(
        within(screen.getByTestId('om-at-a-glance')).getAllByTestId(
          'om-glance-tile'
        )
      ).toHaveLength(4);
      expect(screen.getByText('Standalone at a glance')).toBeInTheDocument();
    });

    it('shows a sharded cluster’s tiles, each naming its host and shard', () => {
      withMetrics({
        ...readings(),
        members: {
          'mongos-1-id': { connections: 11 },
          'mongos-2-id': { connections: 40 },
        },
        lastBackupAt: '2026-12-14T08:00:00Z',
        lastBackupType: 'logical',
      });
      withSharded(shardedReadings());
      renderPage('sharded-id');

      expect(
        within(screen.getByTestId('om-at-a-glance')).getAllByTestId(
          'om-glance-tile'
        )
      ).toHaveLength(6);
      expect(screen.queryByText('Failover candidate')).toBeNull();
      expect(tile('Min oplog window')).toBeInTheDocument();
      expect(tile('Last successful backup')).toHaveTextContent(
        'logical backup'
      );

      const latency = tile('Highest latency (avg)');
      expect(latency).toHaveTextContent('Read 2.5 ms · Write 42 ms');
      const [read, write] =
        within(latency).getAllByTestId('om-member-location');
      expect(read).toHaveTextContent('host-a1:27018rs-a');
      expect(write).toHaveTextContent('host-b1:27018rs-b');
      expect(
        within(latency).getByTestId('om-glance-status-error')
      ).toBeInTheDocument();

      const commitLag = tile('Majority commit lag');
      expect(commitLag).toHaveTextContent('120 ms');
      expect(commitLag).toHaveTextContent('rs-b');
      expect(commitLag).toHaveTextContent('other shards up to 4 ms');
      expect(commitLag).toHaveTextContent("flow control isn't slowing writes");

      const routers = tile('Router connections');
      expect(routers).toHaveTextContent('40');
      expect(routers).toHaveTextContent('mongos-2:27017');
      expect(routers).toHaveTextContent('24 h peak 290');
    });

    it('waits for the shards’ readings before filling their tiles', () => {
      withSharded(undefined, { status: 'pending' });
      renderPage('sharded-id');

      expect(
        within(tile('Majority commit lag')).queryByLabelText(/^Not collected/)
      ).toBeNull();
      expect(tile('Majority commit lag')).not.toHaveTextContent('ms');
    });

    it('fills the members’ database readings, and says what was not collected', () => {
      renderPage('rs-id');

      const [primary, secondary] = memberRows();
      expect(primary).toHaveTextContent('3.1K');
      expect(primary).toHaveTextContent('0.05%');
      expect(primary).toHaveTextContent('340');
      expect(
        within(secondary).getAllByLabelText(/^Not collected/).length
      ).toBeGreaterThan(0);
    });

    it('switches the members to infrastructure readings, kept in the URL', () => {
      renderPage('rs-id');
      fireEvent.click(
        screen.getByRole('button', { name: 'Infrastructure metrics' })
      );

      expect(screen.getByRole('columnheader', { name: /^CPU/ })).toBeVisible();
      expect(
        screen.queryByRole('columnheader', { name: /^Ops\/s/ })
      ).toBeNull();
      expect(memberRows()[0]).toHaveTextContent('1.0%');
      expect(memberRows()[0]).toHaveTextContent('180 GiB');
      expect(screen.getByTestId('location')).toHaveTextContent(
        'members.view=infrastructure'
      );
    });

    it('shows placeholders while the readings load', () => {
      withMetrics(undefined, { status: 'pending' });
      renderPage('rs-id');

      expect(
        within(tile('Write latency (avg)')).queryByText('31 ms')
      ).toBeNull();
      expect(memberRows()[0].querySelector('.MuiSkeleton-root')).not.toBeNull();
      expect(
        screen.queryByText('No Percona Backup for MongoDB (PBM) backup found')
      ).toBeNull();
    });

    it('warns when the readings cannot be read, and keeps the rest of the page', () => {
      withMetrics(undefined, {
        status: 'unavailable',
        error: new Error('Forbidden'),
      });
      renderPage('rs-id');

      expect(
        screen.getByText('Could not read the cluster’s metrics')
      ).toBeInTheDocument();
      expect(screen.getByText('Forbidden')).toBeInTheDocument();
      expect(
        within(memberRows()[0]).getAllByLabelText(/^Metrics unavailable/).length
      ).toBeGreaterThan(0);
      expect(memberRows()).toHaveLength(3);
      expect(
        screen.queryByText('No Percona Backup for MongoDB (PBM) backup found')
      ).toBeNull();
    });

    it('keeps the details of readings that loaded when another read fails', () => {
      withMetrics(readings(), {
        status: 'unavailable',
        error: new Error('baseline timed out'),
      });
      renderPage('rs-id');

      expect(tile('Lowest free disk')).toHaveTextContent(
        '61 GiBrpt-3.eu:27017full in about 26 days, based on disk use in the last 6 hours'
      );
      expect(tile('Last successful backup')).toHaveTextContent(
        'No Percona Backup for MongoDB (PBM) backup foundPoint-in-time recovery (PITR) on'
      );
    });
  });

  describe('needs attention and events', () => {
    const recentAlert = (id: string, severity: 'critical' | 'warning') => ({
      id,
      title: `Alert ${id}`,
      severity,
      entity: 'rpt-1',
      startsAt: new Date().toISOString(),
    });

    const section = (title: string) =>
      within(screen.getByTestId('om-needs-attention'))
        .getByRole('heading', { name: title })
        .closest('section') as HTMLElement;

    it('lists the three worst firing alerts and counts them all', () => {
      useClusterAlerts.mockReturnValue({
        data: ['a', 'b', 'c', 'd'].map((id) => recentAlert(id, 'warning')),
        isPending: false,
        error: null,
      });
      renderPage('rs-id');

      const alerts = section('Firing alerts');
      expect(alerts).toHaveTextContent('4');
      expect(within(alerts).getAllByTestId('om-attention-item')).toHaveLength(
        3
      );
      expect(
        within(alerts).getByRole('link', { name: 'All alerts' })
      ).toHaveAttribute('href', '/alerting/status');
    });

    it('says so when nothing needs attention', () => {
      renderPage('rs-id');

      expect(
        screen.getByText('No alerts firing for this cluster.')
      ).toBeInTheDocument();
      expect(
        screen.getByText('Every advisor check passes.')
      ).toBeInTheDocument();
    });

    it('lists a member waiting for a restart under host findings', () => {
      useOmInventoryServices.mockReturnValue({
        data: [
          inventoryService({
            server_running: true,
            installed_version: '8.0.4-1',
            running_version: '8.0.3-1',
          }),
        ],
      });
      renderPage('rs-id');

      expect(section('Host findings')).toHaveTextContent(
        'Restart pending after upgraderpt-1.eu:27017 · 8.0.4-1 installed, 8.0.3-1 running'
      );
    });

    it('leaves host findings out when there are none', () => {
      renderPage('rs-id');

      expect(
        within(screen.getByTestId('om-needs-attention')).queryByRole(
          'heading',
          { name: 'Host findings' }
        )
      ).toBeNull();
    });

    it('lists failed advisor checks', () => {
      useClusterRecommendations.mockReturnValue({
        data: [
          {
            id: 'r1',
            title: 'Resize the oplog',
            description: 'The window is short.',
            severity: 'warning',
            entity: 'rpt-1',
            readMoreUrl: 'https://docs.percona.com/oplog',
          },
        ],
        isPending: false,
        forbidden: false,
        error: null,
      });
      renderPage('rs-id');

      const recommendations = section('Recommendations');
      expect(recommendations).toHaveTextContent(
        'Resize the oplogrpt-1 · The window is short.Read more'
      );
    });

    it('tells a reader who may not see advisors why there are no recommendations', () => {
      useClusterRecommendations.mockReturnValue({
        data: [],
        notRun: 0,
        isPending: false,
        forbidden: true,
        error: null,
      });
      renderPage('rs-id');

      const recommendations = section('Recommendations');
      expect(recommendations).toHaveTextContent(
        'To see advisor results, ask a PMM admin to change your role to Editor.'
      );
      expect(recommendations).not.toHaveTextContent(
        'Every advisor check passes'
      );
      expect(
        within(recommendations).queryByRole('link', { name: 'All advisors' })
      ).toBeNull();
    });

    it('says when checks could not run rather than that every check passes', () => {
      useClusterRecommendations.mockReturnValue({
        data: [],
        notRun: 3,
        isPending: false,
        forbidden: false,
        error: null,
      });
      renderPage('rs-id');

      expect(section('Recommendations')).toHaveTextContent(
        'No check failed, but 3 checks could not run.'
      );
    });

    it('jumps from Important events to the Events table and focuses its heading', async () => {
      renderPage('rs-id');

      const link = screen.getByRole('link', { name: 'All events' });
      expect(link).toHaveAttribute('href', '#om-events-table');
      fireEvent.click(link);

      await waitFor(() =>
        expect(
          screen.getByRole('heading', { level: 2, name: 'Events' })
        ).toHaveFocus()
      );
      expect(screen.getByTestId('om-events')).toHaveAttribute(
        'id',
        'om-events-table'
      );
    });

    it('lists the week’s events, alerts included, in the Events table', () => {
      useClusterAlerts.mockReturnValue({
        data: [recentAlert('a', 'critical')],
        isPending: false,
        error: null,
      });
      renderPage('rs-id');

      const events = screen.getByTestId('om-events');
      expect(events).toHaveTextContent('1 event in the last 7 days');
      expect(events).toHaveTextContent('Alert a');
      expect(section('Important events')).toHaveTextContent(
        'Nothing happened in the last 7 days.'
      );
    });
  });

  describe('sharded sections', () => {
    it('tints the cells of a down member, whose row peak-ui paints over', () => {
      withShardMember('SERVICE_STATUS_DOWN');
      renderPage('sharded-id');
      const cellColor = (host: string) =>
        getComputedStyle(
          screen.getByRole('link', { name: host }).closest('td') as HTMLElement
        ).backgroundColor;

      expect(cellColor('host-a1:27018')).toMatch(/^rgba\(.+, 0\.08\)$/);
      expect(cellColor('host-b1:27018')).not.toMatch(/0\.08\)$/);
    });

    it('heads each shard group with its size, its down members and a link to its replica set', () => {
      withShardMember('SERVICE_STATUS_DOWN');
      withSharded(shardedReadings());
      renderPage('sharded-id');

      const shard = screen
        .getAllByTestId('om-member-group')
        .find((group) => group.textContent?.startsWith('rs-a')) as HTMLElement;
      expect(shard).toHaveTextContent('1 member');
      expect(shard).toHaveTextContent('1.5 GiB');
      expect(
        within(shard).getByTestId('om-member-group-critical')
      ).toHaveTextContent('1 down');
      expect(
        within(shard).getByRole('link', { name: 'Open the rs-a replica set' })
      ).toHaveAttribute('href', '/operations/clusters/sharded-id/shards/rs-a');
      const config = screen
        .getAllByTestId('om-member-group')
        .find((group) =>
          group.textContent?.startsWith('Config servers')
        ) as HTMLElement;
      expect(
        within(config).getByRole('link', {
          name: 'Open the configRS replica set',
        })
      ).toHaveAttribute(
        'href',
        '/operations/clusters/sharded-id/shards/configRS'
      );
      expect(
        screen
          .getAllByTestId('om-member-group')
          .filter((group) =>
            within(group).queryByTestId('om-member-group-critical')
          )
      ).toHaveLength(1);
    });

    it('counts only down members as critical, not those whose status is unknown', () => {
      withShardMember('SERVICE_STATUS_UNSPECIFIED');
      renderPage('sharded-id');

      expect(screen.queryByTestId('om-member-group-critical')).toBeNull();
    });

    it('never shows a 24-hour router peak below the current connections', () => {
      withMetrics({
        ...readings(),
        members: { 'mongos-2-id': { connections: 320 } },
      });
      withSharded(shardedReadings());
      renderPage('sharded-id');

      expect(tile('Router connections')).toHaveTextContent(
        '24 h peak 320, now'
      );
    });

    it('sets each shard’s data beside its writes and reads, and flags a hot one', () => {
      withSharded(shardedReadings());
      renderPage('sharded-id');

      const balance = sectionOf('om-shard-balance');
      const rows = shardRows();
      expect(rows.map((row) => row.textContent)).toEqual([
        'rs-aTakes the most writes, far more than its share of the data1.5 GiB (25%)90/s (90%)10/s (25%)',
        'rs-b4.5 GiB (75%)10/s (10%)30/s (75%)',
      ]);
      expect(within(rows[0]).getByTestId('om-shard-hot')).toBeInTheDocument();
      expect(within(rows[1]).queryByTestId('om-shard-hot')).toBeNull();
      expect(balance.getByTestId('om-shard-insight')).toHaveTextContent(
        'rs-a serves 90% of writes with only 25% of the data. Check its shard key for values that get most of the traffic.'
      );
      expect(balance.getByText('17 completed · 1 failed')).toBeInTheDocument();
      expect(tile('Balancer').textContent).toBe('BalancerEnabled');
    });

    it('says no chunks moved, rather than a count of zero', () => {
      withSharded({
        ...shardedReadings(),
        migrationsCommitted: 0,
        migrationsAborted: 0,
      });
      renderPage('sharded-id');

      const migrations = within(tile('Chunk migrations in 24 hours'));
      expect(migrations.getByText('None')).toBeInTheDocument();
      expect(
        migrations.getByText('No chunks moved between shards')
      ).toBeInTheDocument();
      expect(migrations.queryByTestId(/^om-glance-status-/)).toBeNull();
    });

    it('sets the snapshot’s age beside the cluster’s chips', () => {
      renderPage('sharded-id');
      const chips = screen.getByTestId('om-cluster-chips');
      expect(chips.parentElement).toHaveTextContent(/Data from/);
      expect(chips).not.toHaveTextContent(/Data from/);
    });

    it('says when the shards’ readings cannot be read', () => {
      withSharded(undefined, {
        status: 'unavailable',
        error: new Error('down'),
      });
      renderPage('sharded-id');

      const balance = sectionOf('om-shard-balance');
      expect(balance.getByTestId('om-error')).toHaveTextContent(
        "Couldn't load the shards' metrics: down"
      );
      expect(balance.queryByTestId('om-shard-insight')).toBeNull();
    });

    it('shows the top query and opens QAN on the cluster', () => {
      withTopQuery({
        label: 'load.insert',
        fingerprint: 'db.load.insert(?)',
        loadShare: 0.54,
      });
      renderPage('sharded-id');

      const topQuery = sectionOf('om-top-query');
      expect(topQuery.getByText('load.insert')).toHaveAttribute(
        'title',
        'db.load.insert(?)'
      );
      expect(topQuery.getByText('54% of cluster load')).toBeInTheDocument();
      expect(
        topQuery.getByRole('link', { name: /Analyze in Query Analytics/ })
      ).toHaveAttribute(
        'href',
        expect.stringContaining('var-service_name=mongos-1')
      );
    });

    it('says when QAN saw no queries', () => {
      renderPage('sharded-id');
      expect(
        sectionOf('om-top-query').getByText('No queries in the last hour')
      ).toBeInTheDocument();
    });

    it('reads the workload over the chosen period', () => {
      renderPage('sharded-id');
      expect(useShardedWorkload).toHaveBeenLastCalledWith(
        expect.objectContaining({ id: 'sharded-id' }),
        '6h'
      );

      fireEvent.mouseDown(
        sectionOf('om-sharded-workload').getByRole('combobox', {
          name: 'Period',
        })
      );
      fireEvent.click(screen.getByRole('option', { name: 'Last 24 hours' }));

      expect(useShardedWorkload).toHaveBeenLastCalledWith(
        expect.objectContaining({ id: 'sharded-id' }),
        '24h'
      );
    });

    it('pages the shard balance five shards at a time, sharing across them all', () => {
      const names = withShards(6);
      withSharded({
        ...shardedReadings(),
        shards: Object.fromEntries(
          names.map((name) => [name, { sizeBytes: 100, writesPerSecond: 10 }])
        ),
      });
      renderPage('sharded-id');

      const balance = sectionOf('om-shard-balance');
      const rows = () =>
        shardRows().map((row) => within(row).getByRole('link').textContent);
      expect(rows()).toEqual(['rs-01', 'rs-02', 'rs-03', 'rs-04', 'rs-05']);
      expect(within(shardRows()[0]).getByRole('link')).toHaveAttribute(
        'href',
        '/operations/clusters/sharded-id/shards/rs-01'
      );
      expect(shardRows()[0]).toHaveTextContent('(17%)');

      fireEvent.click(balance.getByRole('button', { name: 'Go to next page' }));
      expect(rows()).toEqual(['rs-06']);
    });

    it('leaves the shard balance unpaged at five shards or fewer', () => {
      withShards(5);
      renderPage('sharded-id');
      expect(
        sectionOf('om-shard-balance').queryByRole('button', {
          name: 'Go to next page',
        })
      ).toBeNull();
    });
  });

  describe('members pages', () => {
    const groups = () =>
      screen
        .getAllByTestId('om-member-group')
        .map((group) => within(group).getByRole('heading').textContent);

    it('pages a sharded cluster’s members five whole groups at a time', () => {
      withShards(6);
      renderPage('sharded-id');

      expect(groups()).toEqual([
        'Routers',
        'Config servers',
        'rs-01',
        'rs-02',
        'rs-03',
      ]);
      // Two routers, one config server and one member in each of the three shards.
      expect(memberRows()).toHaveLength(6);
      const members = sectionOf('om-members-section');
      expect(members.getByText('Groups per page')).toBeInTheDocument();

      fireEvent.click(members.getByRole('button', { name: 'Go to next page' }));
      expect(groups()).toEqual(['rs-04', 'rs-05', 'rs-06']);
    });

    it('shows no pages for a cluster whose members fit on one, every group open', () => {
      renderPage('sharded-id');
      expect(memberRows()).toHaveLength(5);
      expect(
        sectionOf('om-members-section').queryByRole('button', {
          name: 'Go to next page',
        })
      ).toBeNull();
    });

    it('pages a replica set’s members ten at a time', () => {
      loaded(
        topology([
          {
            env_name: 'production',
            clusters: [
              replicaSetCluster({
                id: 'rs-id',
                services: Array.from({ length: 12 }, (_, index) =>
                  service({
                    service_id: `m${index}-id`,
                    service_name: `m${index}`,
                    endpoint: `m${String(index).padStart(2, '0')}:27017`,
                    state: index ? 'SECONDARY' : 'PRIMARY',
                  })
                ),
              }),
            ],
          },
        ])
      );
      renderPage('rs-id');

      expect(memberRows()).toHaveLength(10);
      fireEvent.click(
        sectionOf('om-members-section').getByRole('button', {
          name: 'Go to next page',
        })
      );
      expect(memberRows()).toHaveLength(2);
    });

    it('ends a long hostname in an ellipsis, with the whole name on hover', () => {
      renderPage('rs-id');
      const [primary] = memberRows();
      const link = within(primary).getByRole('link', {
        name: 'rpt-1.eu:27017',
      });
      expect(link).toHaveAttribute('title', 'rpt-1.eu:27017');
      expect(link).toHaveClass('MuiTypography-noWrap');
    });
  });
});
