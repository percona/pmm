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
import {
  scopeError,
  scopeForm,
  scopePlan,
  usedByText,
} from '../src/policyScopes';
import type { ScopeForm } from '../src/policyScopes';
import type { OmBackupPolicyScope } from '../src/types';
import { aPolicy, aScope } from './backupServer';

const policy = aPolicy();
const SELF = policy.policy_id;

/** The global scope, projects shop (orders, carts) and crm (users), with what each sets. */
const scopes = (own: Record<string, string> = {}): OmBackupPolicyScope[] => [
  aScope({ policy: own.global ?? '' }),
  aScope({ project_id: 'shop', name: 'shop', policy: own.shop ?? '' }),
  aScope({ project_id: 'crm', name: 'crm', policy: own.crm ?? '' }),
  ...[
    ['orders', 'shop'],
    ['carts', 'shop'],
    ['users', 'crm'],
  ].map(([name, project]) =>
    aScope({
      project_id: project,
      cluster_id: name,
      name,
      policy: own[name] ?? '',
    })
  ),
];

const plan = (own: Record<string, string>, form: Partial<ScopeForm>) =>
  scopePlan(
    policy,
    { kind: 'none', projects: [], clusters: [], switched: [], ...form },
    scopes(own)
  );

const names = (found: OmBackupPolicyScope[]) => found.map(({ name }) => name);

describe('scopeForm', () => {
  it.each([
    [{}, 'none', [], []],
    [{ global: SELF, orders: SELF }, 'all', [], ['orders']],
    [{ shop: SELF, users: SELF }, 'projects', ['shop'], ['users']],
    [{ orders: SELF, carts: 'other' }, 'clusters', [], ['orders']],
  ] as const)('reads %o as %s', (own, kind, projects, clusters) => {
    expect(scopeForm(policy, scopes(own))).toEqual({
      kind,
      projects,
      clusters,
      switched: [],
    });
  });

  it('starts a new policy without clusters', () => {
    expect(scopeForm(null, scopes({ global: 'other' })).kind).toBe('none');
  });
});

describe('scopePlan', () => {
  it('changes nothing for the choice as it was read', () => {
    const choices: Record<string, string>[] = [
      {},
      { global: SELF, shop: SELF, users: 'other' },
      { shop: SELF, users: SELF },
      { orders: SELF, carts: 'none' },
    ];
    for (const own of choices) {
      const read = scopes(own);
      expect(scopePlan(policy, scopeForm(policy, read), read).changes).toEqual(
        []
      );
    }
  });

  it('makes a policy the default and leaves other choices alone', () => {
    const all = plan(
      { global: 'other', crm: 'none', carts: 'other' },
      { kind: 'all' }
    );
    expect(all.changes).toEqual([{ use: true, previous: 'other' }]);
    expect(names(all.ownChoices)).toEqual(['crm', 'carts']);
    expect(all.replaced).toHaveLength(1);
    expect(all.users).toBe(1);
    expect(all.begins).toBe(true);
  });

  it('switches other choices by removing them, or in the cluster where its project keeps its own', () => {
    const own = { crm: 'none', carts: 'other', users: 'other' };
    expect(
      plan(own, { kind: 'all', switched: ['crm', 'carts', 'users'] }).changes
    ).toEqual([
      { use: true, previous: '' },
      { project_id: 'crm', use: false, previous: 'none' },
      { cluster_id: 'carts', use: false, previous: 'other' },
      { cluster_id: 'users', use: false, previous: 'other' },
    ]);
    const { changes, users } = plan(own, { kind: 'all', switched: ['users'] });
    expect(changes).toContainEqual({
      cluster_id: 'users',
      use: true,
      previous: 'other',
    });
    expect(users).toBe(2);
  });

  it('forgets a switch that the choice no longer covers', () => {
    expect(
      plan(
        { carts: 'other', users: 'other' },
        { kind: 'projects', projects: ['shop'], switched: ['carts', 'users'] }
      ).changes
    ).toEqual([
      { project_id: 'shop', use: true, previous: '' },
      { cluster_id: 'carts', use: false, previous: 'other' },
    ]);
  });

  it('keeps a cluster that uses the policy itself beside the projects', () => {
    const projects = plan(
      { global: SELF, users: SELF },
      { kind: 'projects', projects: ['shop'] }
    );
    expect(projects.changes).toEqual([
      { use: false, previous: SELF },
      { project_id: 'shop', use: true, previous: '' },
    ]);
    expect(names(projects.besides)).toEqual(['users']);
    expect(projects.users).toBe(3);
    expect(projects.begins).toBe(false);
  });

  it('names what a cluster that is taken off goes back to', () => {
    const own = { global: 'other', crm: 'none', orders: SELF, users: SELF };
    const none = plan(own, { kind: 'none' });
    expect(none.changes).toEqual([
      { cluster_id: 'orders', use: false, previous: SELF },
      { cluster_id: 'users', use: false, previous: SELF },
    ]);
    expect(
      none.leaving.map(({ cluster, policy: next }) => [cluster.name, next])
    ).toEqual([
      ['orders', 'other'],
      ['users', 'none'],
    ]);
  });

  it('replaces the own choice of a cluster', () => {
    const chosen = plan(
      { orders: 'none', carts: SELF },
      { kind: 'clusters', clusters: ['orders', 'carts'] }
    );
    expect(chosen.changes).toEqual([
      { cluster_id: 'orders', use: true, previous: 'none' },
    ]);
    expect(names(chosen.replaced)).toEqual(['orders']);
  });
});

describe('scopeError', () => {
  const all: ScopeForm = {
    kind: 'all',
    projects: [],
    clusters: [],
    switched: [],
  };
  const errorOf = (read: OmBackupPolicyScope[], form = all) =>
    scopeError(form, scopePlan(null, form, read), read);

  it('refuses all clusters when the global scope was not read', () => {
    expect(errorOf([])).toBe(
      'PMM did not say which policy the clusters use now. Close this dialog and open it again.'
    );
    expect(errorOf(scopes())).toBe('');
  });

  it('refuses more changes than PMM takes in one save', () => {
    const clusters = Array.from({ length: 5001 }, (_, index) =>
      aScope({ cluster_id: `c${index}`, name: `c${index}` })
    );
    const chosen = (count: number): ScopeForm => ({
      ...all,
      kind: 'clusters',
      clusters: clusters.slice(0, count).map((scope) => scope.cluster_id),
    });
    expect(errorOf(clusters, chosen(5000))).toBe('');
    expect(errorOf(clusters, chosen(5001))).toBe(
      'This changes 5001 projects and clusters, and PMM takes at most 5000 in one save. Choose fewer.'
    );
  });
});

it('names what uses a policy, the widest first', () => {
  expect(
    usedByText(policy, scopes({ global: SELF, crm: SELF, orders: SELF }))
  ).toBe('All clusters, Project crm, orders');
  expect(usedByText(policy, scopes())).toBe('');
});
