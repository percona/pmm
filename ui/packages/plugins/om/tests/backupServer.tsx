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

import type { ReactElement } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';
import { vi } from 'vitest';
import type {
  OmBackup,
  OmBackupPolicy,
  OmBackupPolicyScope,
  OmBackupSchedule,
  OmOperation,
  OmOperationStep,
  OmPbmSummary,
  OmScheduledBackup,
  OmSetting,
} from '../src/types';

export const CLUSTER = 'cluster-1';

export const aSummary = (
  overrides: Partial<OmPbmSummary> = {}
): OmPbmSummary => ({
  cluster_id: CLUSTER,
  state: 'read',
  reason: '',
  storage_type: 's3',
  backup_count: 1,
  stale: false,
  read_at: '2026-12-24T09:59:00Z',
  installed_by_operations: true,
  backup_owner: 'operations',
  configure: { state: 'applied', operation_id: '' },
  schedule: { state: 'BACKUP_SCHEDULE_STATE_NO_POLICY' },
  ...overrides,
});

export const anOperation = (
  overrides: Partial<OmOperation> = {}
): OmOperation => ({
  id: 'op-1',
  kind: 'backup.run',
  kind_version: 1,
  cluster_id: CLUSTER,
  status: 'running',
  version: 1,
  params_revision: 1,
  trigger: 'user',
  created_at: '2026-12-24T10:00:00Z',
  residual_hosts: [],
  ...overrides,
});

export const aStep = (
  step: string,
  status: OmOperationStep['status'],
  attempt = 1
): OmOperationStep => ({
  id: `${step}-${attempt}`,
  target_kind: 'replica_set',
  target_id: 'rs0',
  phase: 'run',
  step,
  attempt,
  status,
  epoch: 1,
});

export const aBackup = (overrides: Partial<OmBackup> = {}): OmBackup => ({
  backup_id: 'b-1',
  cluster_id: CLUSTER,
  name: '2026-12-24T08:00:00Z',
  type: 'logical',
  status: 'BACKUP_STATUS_DONE',
  origin: 'BACKUP_ORIGIN_ON_DEMAND',
  operation_id: 'op-old',
  size_bytes: '1610612736',
  started_at: '2026-12-24T08:00:00Z',
  finished_at: '2026-12-24T08:02:00Z',
  restore_to: '2026-12-24T08:01:50Z',
  pbm_version: '2.17.0',
  warnings: [],
  last_seen_at: null,
  missing_since: null,
  open_operation_id: '',
  ...overrides,
});

export const aPolicy = (
  overrides: Partial<OmBackupPolicy> = {}
): OmBackupPolicy => ({
  policy_id: 'policy-1',
  name: 'nightly',
  description: 'Every night',
  enabled: true,
  version: '3',
  rules: [
    {
      rule_id: 'rule-1',
      name: 'daily',
      enabled: true,
      cron: '0 2 * * *',
      time_zone: 'Europe/Warsaw',
      type: 'logical',
      keep_last: 7,
      keep_days: null,
      start_limit_minutes: 240,
      next_due_at: '2026-12-25T01:00:00Z',
    },
  ],
  clusters: [
    {
      cluster_id: CLUSTER,
      name: 'orders',
      source: 'OM_SETTING_SOURCE_CLUSTER',
    },
  ],
  ...overrides,
});

/** What one scope sets as its policy; without ids it is the global one. */
export const aScope = (
  overrides: Partial<OmBackupPolicyScope> = {}
): OmBackupPolicyScope => ({
  project_id: '',
  cluster_id: '',
  name: '',
  policy: '',
  ...overrides,
});

export const aSchedule = (
  overrides: Partial<OmBackupSchedule> = {}
): OmBackupSchedule => ({
  state: 'BACKUP_SCHEDULE_STATE_ACTIVE',
  policy_id: 'policy-1',
  policy_name: 'nightly',
  rules: [
    {
      rule_id: 'rule-1',
      name: 'daily',
      enabled: true,
      next_due_at: '2026-12-25T01:00:00Z',
    },
  ],
  ...overrides,
});

export const aScheduledBackup = (
  overrides: Partial<OmScheduledBackup> = {}
): OmScheduledBackup => ({
  run_id: 'run-1',
  rule_id: 'rule-1',
  rule_name: 'daily',
  due_at: '2026-12-24T01:00:00Z',
  start_by: '2026-12-24T05:00:00Z',
  state: 'SCHEDULED_BACKUP_STATE_STARTED',
  reason: '',
  detail: '',
  operation_id: 'op-1',
  operation_status: 'succeeded',
  ...overrides,
});

export const SCHEDULE_PATH = `/clusters/${CLUSTER}/backupSchedule`;

export const setting = (key: string, value: unknown): OmSetting =>
  ({ key, value, is_set: true }) as unknown as OmSetting;

export const BACKUP_ON = [
  setting('backup.allowed', true),
  setting('backup.enabled', true),
];

/** What the stand-in server holds; a path in `failing` answers 500 with its text. */
export interface FakeServer {
  summaries: OmPbmSummary[];
  settings: OmSetting[];
  operations: OmOperation[];
  steps: OmOperationStep[];
  backups: OmBackup[];
  /** What any other read answers, by its path. */
  answers: Record<string, unknown>;
  failing: Record<string, string>;
  /** The failing paths that answer 404 instead. */
  missing: string[];
  /** The failing paths that answer as gRPC's Aborted instead. */
  aborted: string[];
  /** The failing paths that answer 504, as a proxy does when PMM does not answer. */
  unanswered: string[];
  /** Every write, as `POST /path`. */
  writes: string[];
  /** The body of every write, beside it. */
  bodies: unknown[];
  /** Every read's path. */
  reads: string[];
  /** Called on a write before it is answered; its result is the body. */
  onWrite: (write: string, body: unknown) => unknown;
}

export const server: FakeServer = {} as FakeServer;

const answer = (path: string, query: URLSearchParams): unknown => {
  if (path === '/clusters/pbmSummaries') {
    return { summaries: server.summaries };
  }
  if (path === '/settings' || path === '/adminSettings') {
    return { settings: server.settings };
  }
  if (path === '/operations') {
    return { operations: server.operations };
  }
  if (path.startsWith('/operations/')) {
    const operation = server.operations.find((op) => path.endsWith(op.id));
    return { operation, steps: server.steps };
  }
  if (path.endsWith('/backups')) {
    const size = Number(query.get('page_size')) || server.backups.length || 1;
    const index = Number(query.get('page_index'));
    return {
      backups: server.backups.slice(index * size, (index + 1) * size),
      total_items: server.backups.length,
      total_pages: Math.ceil(server.backups.length / size),
    };
  }
  return server.answers[path] ?? {};
};

export const resetServer = () => {
  Object.assign(server, {
    summaries: [aSummary()],
    settings: BACKUP_ON,
    operations: [],
    steps: [],
    backups: [],
    answers: {},
    failing: {},
    missing: [],
    aborted: [],
    unanswered: [],
    writes: [],
    bodies: [],
    reads: [],
    onWrite: () => ({}),
  } satisfies FakeServer);
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), 'http://pmm');
      const path = url.pathname.replace('/v1/om', '');
      const method = init?.method ?? 'GET';
      const body: unknown = init?.body
        ? JSON.parse(String(init.body))
        : undefined;
      if (method === 'GET') {
        server.reads.push(path + url.search);
      } else {
        server.writes.push(`${method} ${path}`);
        server.bodies.push(body);
      }
      const failure = server.failing[path];
      return failure
        ? server.aborted.includes(path)
          ? new Response(JSON.stringify({ message: failure, code: 10 }), {
              status: 409,
            })
          : new Response(JSON.stringify({ message: failure }), {
              status: server.missing.includes(path)
                ? 404
                : server.unanswered.includes(path)
                  ? 504
                  : 500,
            })
        : new Response(
            JSON.stringify(
              method === 'GET'
                ? await answer(path, url.searchParams)
                : await server.onWrite(`${method} ${path}`, body)
            ),
            { status: 200 }
          );
    })
  );
};

export const newClient = () =>
  new QueryClient({ defaultOptions: { queries: { retry: false } } });

export const renderWithClient = (ui: ReactElement, client = newClient()) =>
  render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>);
