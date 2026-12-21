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
import type { OmClusterRow, OmInventoryService } from '../types';
import { clusterOperation } from './ClusterOperations';

const row = (serviceIds: string[], managed = false): OmClusterRow =>
  ({
    id: 'topology-snapshot-hash',
    cluster_name: 'rs0',
    managed,
    services: serviceIds.map((service_id) => ({ service_id })),
  }) as unknown as OmClusterRow;

const invService = (over: Partial<OmInventoryService>): OmInventoryService =>
  ({ service_id: 's1', replication_set: 'rs0', ...over }) as OmInventoryService;

describe('clusterOperation', () => {
  it('offers release for a managed replica set, keyed off the om_cluster_id and not the row id', () => {
    const op = clusterOperation(row(['s1'], true), [
      invService({
        service_id: 's1',
        om_cluster_id: 'uuid-1',
        cluster_status: 'managed',
        cluster_kind: 'replica_set',
      }),
    ]);
    expect(op).toEqual({
      kind: 'release',
      clusterId: 'uuid-1',
      clusterName: 'rs0',
    });
  });

  it('offers import for a monitored replica set, seeded from a monitored service', () => {
    const op = clusterOperation(row(['s1']), [
      invService({ service_id: 's1', cluster_status: 'monitored' }),
    ]);
    expect(op).toEqual({
      kind: 'import',
      seedServiceId: 's1',
      replicaSetName: 'rs0',
    });
  });

  it('offers nothing when no inventory service joins the row by service id', () => {
    const op = clusterOperation(row(['s1']), [
      invService({ service_id: 'other', cluster_status: 'monitored' }),
    ]);
    expect(op).toBeNull();
  });

  it('offers nothing for a sharded cluster', () => {
    const op = clusterOperation(row(['s1']), [
      invService({
        service_id: 's1',
        cluster_status: 'monitored',
        cluster_kind: 'sharded',
      }),
    ]);
    expect(op).toBeNull();
  });
});
