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

import { describe, expect, it } from 'vitest';
import { memberHost } from '../cluster-events';
import { shardRow, toClusterRows } from '../topology';
import type { OmCluster } from '../types';
import {
  cluster,
  replicaSetCluster,
  service,
  shardedCluster,
  topology,
} from '../../tests/fixtures';
import {
  buildConnectionString,
  busiestRouter,
  clampPage,
  clusterDashboardPath,
  compareMembers,
  detailsTitle,
  failoverCandidates,
  lowestFreeDisk,
  lowestOplogMember,
  memberDashboardPath,
  memberQuorum,
  memberReplicaSet,
  memberGroup,
  memberServiceIds,
  memberLag,
  memberRole,
  qanPath,
  shardCount,
  replicaSetNames,
  shardNames,
  slowestMember,
  worstMajorityLag,
} from './ClusterDetails.utils';

const row = (source: OmCluster, envName: string | null = 'production') =>
  toClusterRows(topology([{ env_name: envName, clusters: [source] }]))[0];

describe('buildConnectionString', () => {
  it('lists a replica set’s members and names the set', () => {
    expect(buildConnectionString(row(replicaSetCluster()))).toBe(
      'mongodb://rpt-1.eu:27017,rpt-3.eu:27017,rpt-2.eu:27017/?replicaSet=rs-reporting'
    );
  });

  it('connects to a sharded cluster through its routers only', () => {
    expect(buildConnectionString(row(shardedCluster()))).toBe(
      'mongodb://mongos-1:27017,mongos-2:27017/'
    );
  });

  it('leaves arbiters and members without an address out', () => {
    const value = buildConnectionString(
      row(
        cluster({
          services: [
            service({ endpoint: 'a:27017' }),
            service({ endpoint: null }),
            service({
              endpoint: 'arb:27017',
              process_role: 'PROCESS_ROLE_ARBITER',
            }),
          ],
        })
      )
    );
    expect(value).toBe('mongodb://a:27017/?replicaSet=rs0');
  });

  it('is absent when no member has an address', () => {
    expect(
      buildConnectionString(
        row(cluster({ services: [service({ endpoint: null })] }))
      )
    ).toBeNull();
  });

  it('names no set for a standalone', () => {
    expect(
      buildConnectionString(
        row(
          cluster({
            type: 'CLUSTER_TYPE_STANDALONE',
            services: [service({ endpoint: 'solo:27017' })],
          })
        )
      )
    ).toBe('mongodb://solo:27017/');
  });
});

describe('clusterDashboardPath', () => {
  it('opens the replica set summary on this cluster', () => {
    expect(clusterDashboardPath(row(replicaSetCluster()))).toBe(
      '/graph/d/mongodb-replicaset-summary/mongodb-replset-summary?var-environment=production&var-cluster=reporting&var-rs_nm=rs-reporting'
    );
  });

  it('opens the sharded cluster summary for a sharded cluster', () => {
    expect(clusterDashboardPath(row(shardedCluster(), null))).toBe(
      '/graph/d/mongodb-cluster-summary/mongodb-sharded-cluster-summary?var-cluster=orders'
    );
  });

  it('opens the instance summary for a standalone', () => {
    expect(
      clusterDashboardPath(
        row(
          cluster({
            type: 'CLUSTER_TYPE_STANDALONE',
            services: [service({ service_name: 'solo' })],
          })
        )
      )
    ).toBe(
      '/graph/d/mongodb-instance-summary/mongodb-instance-summary?var-service_name=solo'
    );
  });
});

describe('qanPath', () => {
  it('opens the last hour of Query Analytics on every member', () => {
    expect(qanPath(row(replicaSetCluster()))).toBe(
      '/graph/d/pmm-qan/pmm-query-analytics?from=now-1h&to=now&var-service_name=rpt-1&var-service_name=rpt-3&var-service_name=rpt-2'
    );
  });
});

describe('memberServiceIds', () => {
  it('lists the members’ service ids sorted, skipping members without one', () => {
    expect(
      memberServiceIds([
        service({ service_id: 'b' }),
        service({ service_id: undefined }),
        service({ service_id: 'a' }),
      ])
    ).toEqual(['a', 'b']);
  });
});

describe('members', () => {
  it('names each role', () => {
    expect(
      [
        service({ state: 'PRIMARY' }),
        service({ state: 'SECONDARY' }),
        service({ state: 'ARBITER' }),
        service({ state: null, process_role: 'PROCESS_ROLE_MONGOS' }),
        service({ state: 'STARTUP2' }),
      ].map(memberRole)
    ).toEqual(['primary', 'secondary', 'arbiter', 'router', null]);
  });

  it('reads the endpoint, then the host, then the service name', () => {
    expect(
      memberHost(service({ host: 'pmm-node', endpoint: 'h1:27018' }))
    ).toBe('h1:27018');
    expect(memberHost(service({ host: 'h2', endpoint: null }))).toBe('h2');
    expect(
      memberHost(service({ host: null, endpoint: null, service_name: 's' }))
    ).toBe('s');
  });

  it('orders the primary first, then secondaries by host', () => {
    expect(
      [...replicaSetCluster().services].sort(compareMembers).map(memberHost)
    ).toEqual(['rpt-1.eu:27017', 'rpt-2.eu:27017', 'rpt-3.eu:27017']);
  });

  it('groups routers, then config servers, then each shard', () => {
    const groups = new Map(
      shardedCluster().services.map((member) => {
        const group = memberGroup(member);
        return [group.key, group];
      })
    );
    expect([...groups].sort(([a], [b]) => a.localeCompare(b))).toEqual([
      ['0', { key: '0', label: 'Routers', kind: 'routers' }],
      [
        '1:configRS',
        {
          key: '1:configRS',
          label: 'Config servers',
          kind: 'config',
          replicaSet: 'configRS',
        },
      ],
      [
        '2:rs-a',
        { key: '2:rs-a', label: 'rs-a', kind: 'shard', replicaSet: 'rs-a' },
      ],
      [
        '2:rs-b',
        { key: '2:rs-b', label: 'rs-b', kind: 'shard', replicaSet: 'rs-b' },
      ],
    ]);
  });

  it('gives a primary no lag of its own', () => {
    expect(
      memberLag(service({ state: 'PRIMARY', replication_lag_seconds: 3 }))
    ).toBeNull();
    expect(
      memberLag(service({ state: 'SECONDARY', replication_lag_seconds: 3 }))
    ).toBe(3);
  });

  it('counts shards without the config servers', () => {
    expect(shardCount(row(shardedCluster()))).toBe(2);
    expect(shardNames(row(shardedCluster()))).toEqual(['rs-a', 'rs-b']);
    expect(replicaSetNames(row(shardedCluster()))).toEqual([
      'rs-a',
      'rs-b',
      'configRS',
    ]);
  });

  it('places a member in its replica set, and a router in none', () => {
    const [shard, router, config] = shardedCluster().services;
    expect(memberReplicaSet(shard)).toBe('rs-b');
    expect(memberReplicaSet(router)).toBeUndefined();
    expect(memberReplicaSet(config)).toBe('configRS');
  });

  it('links a router to Router Summary and any other member to Instance Summary', () => {
    const sharded = row(shardedCluster());
    const [shard, router] = sharded.services;
    expect(memberDashboardPath(sharded, router)).toBe(
      '/graph/d/mongodb-router-summary/mongodb-router-summary?var-environment=production&var-cluster=orders&var-service_name=mongos-1'
    );
    expect(memberDashboardPath(sharded, shard)).toBe(
      '/graph/d/mongodb-instance-summary/mongodb-instance-summary?var-service_name=shard-b-1'
    );
  });
});

describe('shard rows', () => {
  it('rolls one replica set of a sharded cluster up as a replica set', () => {
    const sharded = row(shardedCluster());
    const shard = shardRow(sharded, 'rs-a');

    expect(shard).toMatchObject({
      id: sharded.id,
      cluster_name: 'orders',
      env_name: 'production',
      type: 'CLUSTER_TYPE_REPLICA_SET',
      total_services: 1,
    });
    expect(shard?.services.map((member) => member.service_name)).toEqual([
      'shard-a-1',
    ]);
    expect(shardRow(sharded, 'configRS')?.services).toHaveLength(1);
  });

  it('finds no replica set by an unknown name, or in a replica set', () => {
    expect(shardRow(row(shardedCluster()), 'rs-z')).toBeUndefined();
    expect(shardRow(row(replicaSetCluster()), 'rs-reporting')).toBeUndefined();
  });

  it('titles a shard by its replica set and a cluster by its name', () => {
    const sharded = row(shardedCluster());
    const shard = shardRow(sharded, 'rs-a');
    expect(shard && detailsTitle(shard, sharded)).toBe('rs-a');
    expect(detailsTitle(sharded)).toBe('orders');
  });
});

describe('glance readings', () => {
  it('offers healthy secondaries as failover candidates, least behind first', () => {
    const candidates = failoverCandidates(
      row(
        replicaSetCluster({
          services: [
            ...replicaSetCluster().services,
            service({
              service_name: 'rpt-4',
              host: 'rpt-4.eu',
              state: 'SECONDARY',
              status: 'SERVICE_STATUS_DOWN',
              replication_lag_seconds: 0,
            }),
          ],
        })
      )
    );
    expect(candidates.map((member) => member.host)).toEqual([
      'rpt-2.eu',
      'rpt-3.eu',
    ]);
  });

  it('weighs members up against the majority an election needs', () => {
    const quorum = memberQuorum(
      row(
        cluster({
          services: [
            service({}),
            service({}),
            service({ status: 'SERVICE_STATUS_DOWN' }),
            service({ process_role: 'PROCESS_ROLE_MONGOS' }),
          ],
        })
      )
    );
    expect(quorum).toEqual({ up: 2, total: 3, majority: 2, tolerates: 0 });
  });

  it('finds the member with the least free disk', () => {
    const rs = row(replicaSetCluster());
    expect(
      lowestFreeDisk(rs, {
        'rpt-1-id': { diskFreeBytes: 500 },
        'rpt-2-id': { diskFreeBytes: 100, diskDaysLeft: 12 },
      })
    ).toMatchObject({
      bytes: 100,
      service: { service_name: 'rpt-2' },
      daysLeft: 12,
    });
    expect(lowestFreeDisk(rs, undefined)).toBeNull();
  });
});

describe('sharded glance readings', () => {
  const sharded = row(
    shardedCluster({
      services: shardedCluster().services.map((member) =>
        member.service_name === 'shard-a-1'
          ? { ...member, oplog_window_seconds: 3600 }
          : member.service_name === 'cfg-1'
            ? { ...member, oplog_window_seconds: 7200 }
            : member
      ),
    })
  );

  it('finds the member with the shortest oplog window', () => {
    expect(lowestOplogMember(sharded)?.service_name).toBe('shard-a-1');
    expect(lowestOplogMember(row(shardedCluster()))).toBeNull();
  });

  it('finds the slowest data member, leaving routers out', () => {
    expect(
      slowestMember(sharded, {
        'mongos-1-id': 76,
        'shard-a-1-id': 9,
        'shard-b-1-id': 12,
      })
    ).toMatchObject({ ms: 12, service: { service_name: 'shard-b-1' } });
    expect(slowestMember(sharded, { 'mongos-1-id': 76 })).toBeNull();
  });

  it('finds the shard whose majority commit trails furthest, and the next one', () => {
    expect(
      worstMajorityLag(sharded, {
        'rs-a': { majorityLagMs: 15 },
        'rs-b': { majorityLagMs: 120 },
        configRS: { majorityLagMs: 500 },
      })
    ).toEqual({ shard: 'rs-b', ms: 120, othersMs: 15 });
    expect(worstMajorityLag(sharded, { 'rs-a': { majorityLagMs: 4 } })).toEqual(
      { shard: 'rs-a', ms: 4, othersMs: undefined }
    );
    expect(worstMajorityLag(sharded, undefined)).toBeNull();
  });

  it('finds the router with the most connections, with its 24-hour peak', () => {
    expect(
      busiestRouter(
        sharded,
        {
          'mongos-1-id': { connections: 11 },
          'mongos-2-id': { connections: 40 },
          'shard-a-1-id': { connections: 900 },
        },
        { 'mongos-2-id': { connections: 290, at: 1000 } }
      )
    ).toMatchObject({
      connections: 40,
      service: { service_name: 'mongos-2' },
      peak: { connections: 290, at: 1000 },
    });
    expect(busiestRouter(sharded, undefined, undefined)).toBeNull();
  });

  it('breaks a tie between routers by host', () => {
    expect(
      busiestRouter(
        sharded,
        {
          'mongos-2-id': { connections: 11 },
          'mongos-1-id': { connections: 11 },
        },
        undefined
      )?.service.service_name
    ).toBe('mongos-1');
  });
});

describe('clampPage', () => {
  it('moves a page past the rows back to the last page', () => {
    expect(clampPage({ pageIndex: 4, pageSize: 5 }, 12)).toEqual({
      pageIndex: 2,
      pageSize: 5,
    });
    expect(clampPage({ pageIndex: 3, pageSize: 10 }, 0)).toEqual({
      pageIndex: 0,
      pageSize: 10,
    });
  });

  it('keeps a page that still has rows', () => {
    const pagination = { pageIndex: 1, pageSize: 5 };
    expect(clampPage(pagination, 6)).toBe(pagination);
  });
});
