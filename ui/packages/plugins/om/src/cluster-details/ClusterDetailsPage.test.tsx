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

import { fireEvent, render, screen, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { OmTopologyResponse } from '../types';
import type { ClusterMetrics, MetricsStatus } from './ClusterDetails.types';
import {
  cluster,
  replicaSetCluster,
  service,
  shardedCluster,
  topology,
} from '../../tests/fixtures';
import { LocationProbe, PmmTheme } from '../../tests/testUtils';
import { ClusterDetailsPage } from './ClusterDetailsPage';

const {
  useOmTopology,
  useClusterMetrics,
  useClusterAlerts,
  useClusterRecommendations,
} = vi.hoisted(() => ({
  useOmTopology: vi.fn(),
  useClusterMetrics: vi.fn(),
  useClusterAlerts: vi.fn(),
  useClusterRecommendations: vi.fn(),
}));

vi.mock('../topologyHooks', () => ({ useOmTopology }));
vi.mock('./useClusterMetrics', () => ({ useClusterMetrics }));
vi.mock('./useClusterAttention', () => ({
  useClusterAlerts,
  useClusterRecommendations,
}));
vi.mock('../inventoryHooks', () => ({
  useLastScanFinishedAt: () => ({ status: 'ready', finishedAt: null }),
  useOmBootstrapRuns: () => ({ data: [] }),
  useOmInventoryRuns: () => ({ data: [] }),
  useOmInventoryServices: () => ({ data: [] }),
}));
vi.mock('../operationHooks', async (importActual) => ({
  ...(await importActual<typeof import('../operationHooks')>()),
  useOmOperations: () => ({ data: [] }),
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
  lastBackupAt: null,
  pitrEnabled: true,
});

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
    expect(chips).toHaveTextContent('Replica set');
    expect(chips).toHaveTextContent('rs-reporting');
    expect(chips).toHaveTextContent('3 members');
    expect(chips).toHaveTextContent('7.0.39-21');
    expect(chips).toHaveTextContent('production');
  });

  it('counts a sharded cluster’s shards beside its members', () => {
    renderPage('sharded-id');

    expect(screen.getByTestId('om-cluster-chips')).toHaveTextContent(
      '2 shards · 5 members'
    );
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

  it('shows no cluster actions while none can run', () => {
    renderPage('rs-id');

    expect(
      screen.queryByRole('button', { name: 'Cluster actions' })
    ).toBeNull();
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
        within(memberRows()[0]).getByTestId('om-threshold-warning')
      ).toBeVisible();
    });

    it('opens a member’s dashboards from its menu, and offers nothing else yet', () => {
      renderPage('rs-id');
      fireEvent.click(
        screen.getByRole('button', { name: 'Actions for rpt-1.eu' })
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
    });
  });

  describe('metrics', () => {
    const tile = (title: string) =>
      screen
        .getAllByTestId('om-glance-tile')
        .find((element) => element.textContent?.includes(title)) as HTMLElement;

    it('adds FCV and region to the header', () => {
      renderPage('rs-id');

      const chips = screen.getByTestId('om-cluster-chips');
      expect(chips).toHaveTextContent('FCV 6.0');
      expect(chips).toHaveTextContent('eu-central-1');
    });

    it('sums up a replica set at a glance', () => {
      renderPage('rs-id');

      expect(tile('Min oplog window')).toHaveTextContent(
        /55m.*rpt-1\.eu.*target ≥ 1h/
      );
      expect(
        within(tile('Min oplog window')).getByTestId('om-glance-status-warning')
      ).toBeInTheDocument();
      expect(tile('Last successful backup')).toHaveTextContent(
        '—No PBM backup foundPITR continuous'
      );
      expect(tile('Lowest free disk')).toHaveTextContent(
        '61 GiBrpt-3.eu~26 days at current growth'
      );
      expect(tile('Write latency (avg)')).toHaveTextContent(
        '31 mslast 5 min7-day average 18 ms'
      );
      expect(tile('Failover candidate')).toHaveTextContent(
        /rpt-2\.eu.*lag 0s.*next: rpt-3\.eu \(lag 45s\)/
      );
      expect(tile('Members up')).toHaveTextContent(
        '3 / 3majority needs 2tolerates 1 failure'
      );
    });

    it('leaves the replica set tiles off a standalone, and the section off a sharded cluster', () => {
      renderPage('solo-id');
      expect(screen.getAllByTestId('om-glance-tile')).toHaveLength(4);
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
