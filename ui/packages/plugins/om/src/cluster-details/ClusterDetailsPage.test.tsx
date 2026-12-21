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
  useOmInventoryServices,
} = vi.hoisted(() => ({
  useOmInventoryServices: vi.fn(),
  useOmTopology: vi.fn(),
  useClusterMetrics: vi.fn(),
  useClusterAlerts: vi.fn(),
  useClusterRecommendations: vi.fn(),
  useClusterTrends: vi.fn(),
}));

vi.mock('../topologyHooks', () => ({ useOmTopology }));
vi.mock('./useClusterMetrics', () => ({ useClusterMetrics }));
vi.mock('./useClusterTrends', () => ({ useClusterTrends }));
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
} = {}) =>
  useClusterTrends.mockReturnValue({
    history: {
      data: history,
      status: historyError ? 'unavailable' : 'ready',
      error: historyError,
      fetchedAt: Date.UTC(2026, 11, 14),
    },
    workload: {
      data: workload,
      status: workloadStatus,
      error: workloadError,
    },
  });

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

const renderPage = (clusterId: string) =>
  render(
    <MemoryRouter initialEntries={[`/operations/clusters/${clusterId}`]}>
      <Routes>
        <Route
          path="/operations/clusters/:clusterId"
          element={
            <>
              <ClusterDetailsPage />
              <LocationProbe />
            </>
          }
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
    useOmInventoryServices.mockReturnValue({ data: [] });
    useClusterAlerts.mockReturnValue({
      data: [],
      isPending: false,
      error: null,
    });
    useClusterRecommendations.mockReturnValue({
      data: [],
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

    it('groups a sharded cluster into routers, config servers and shards', () => {
      renderPage('sharded-id');

      expect(
        screen
          .getAllByTestId('om-member-group')
          .map((group) => group.textContent)
      ).toEqual([
        'Routers2 members',
        'Config servers1 member',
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
    it('shows the history and workload for a replica set, and leaves them off a sharded cluster', () => {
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
      expect(screen.queryByTestId('om-history')).not.toBeInTheDocument();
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
        screen.getByRole('link', { name: 'Analyze slow queries in QAN' })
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
      ).toHaveTextContent('Could not read the workload: workload failed');
    });
  });

  describe('metrics', () => {
    it('adds FCV and region to the header', () => {
      renderPage('rs-id');

      const chips = screen.getByTestId('om-cluster-chips');
      expect(chips).toHaveTextContent('FCV 6.0');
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
        'No PBM backup foundPITR continuous'
      );
      expect(tile('Lowest free disk')).toHaveTextContent(
        '61 GiBrpt-3.eu:27017~26 days at current growth'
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

    it('leaves the replica set tiles off a standalone, and the section off a sharded cluster', () => {
      renderPage('solo-id');
      expect(
        within(screen.getByTestId('om-at-a-glance')).getAllByTestId(
          'om-glance-tile'
        )
      ).toHaveLength(4);
      expect(screen.getByText('Standalone at a glance')).toBeInTheDocument();
    });

    it('shows no at-a-glance section for a sharded cluster', () => {
      renderPage('sharded-id');
      expect(screen.queryByTestId('om-at-a-glance')).toBeNull();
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
      expect(screen.queryByText('No PBM backup found')).toBeNull();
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
      expect(screen.queryByText('No PBM backup found')).toBeNull();
    });

    it('keeps the details of readings that loaded when another read fails', () => {
      withMetrics(readings(), {
        status: 'unavailable',
        error: new Error('baseline timed out'),
      });
      renderPage('rs-id');

      expect(tile('Lowest free disk')).toHaveTextContent(
        '61 GiBrpt-3.eu:27017~26 days at current growth'
      );
      expect(tile('Last successful backup')).toHaveTextContent(
        'No PBM backup foundPITR continuous'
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

    it('leaves recommendations out for a reader who may not see advisors', () => {
      useClusterRecommendations.mockReturnValue({
        data: [],
        isPending: false,
        forbidden: true,
        error: null,
      });
      renderPage('rs-id');

      expect(
        within(screen.getByTestId('om-needs-attention')).queryByRole(
          'heading',
          {
            name: 'Recommendations',
          }
        )
      ).toBeNull();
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
});
