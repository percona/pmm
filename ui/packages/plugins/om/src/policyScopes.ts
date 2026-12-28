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

import { NO_BACKUP_POLICY } from './backupPolicies';
import type {
  OmBackupPolicy,
  OmBackupPolicyScope,
  OmBackupPolicyScopeChange,
} from './types';

export type ScopeKind = 'none' | 'all' | 'projects' | 'clusters';

/** Which clusters use a policy, as the form asks for it; each list is kept while another kind is chosen. */
export interface ScopeForm {
  kind: ScopeKind;
  projects: string[];
  clusters: string[];
  /** The projects and clusters with another choice of their own that are to use the policy too. */
  switched: string[];
}

/** Stands for a policy that has no id yet. */
const NEW_POLICY = 'new';

/** A scope's own id, empty for the global one. */
export const scopeId = (scope: OmBackupPolicyScope): string =>
  scope.cluster_id || scope.project_id;

export const isCluster = (scope: OmBackupPolicyScope): boolean =>
  scope.cluster_id !== '';

export const isProject = (scope: OmBackupPolicyScope): boolean =>
  !isCluster(scope) && scope.project_id !== '';

const isGlobal = (scope: OmBackupPolicyScope): boolean => scopeId(scope) === '';

const usersOf = (
  policyId: string,
  scopes: OmBackupPolicyScope[]
): OmBackupPolicyScope[] => scopes.filter((scope) => scope.policy === policyId);

export function scopeForm(
  policy: OmBackupPolicy | null,
  scopes: OmBackupPolicyScope[]
): ScopeForm {
  const users = policy ? usersOf(policy.policy_id, scopes) : [];
  const kind = users.some(isGlobal)
    ? 'all'
    : users.some(isProject)
      ? 'projects'
      : users.length > 0
        ? 'clusters'
        : 'none';
  return {
    kind,
    projects: users.filter(isProject).map(scopeId),
    clusters: users.filter(isCluster).map(scopeId),
    switched: [],
  };
}

/** What a choice means for the clusters, for the reader and for the write. */
export interface ScopePlan {
  changes: OmBackupPolicyScopeChange[];
  /** The projects and clusters that the choice covers and that have another choice of their own. */
  ownChoices: OmBackupPolicyScope[];
  /** The clusters that go on using the policy by their own choice beside the chosen projects. */
  besides: OmBackupPolicyScope[];
  /** The chosen scopes that lose another choice of theirs. */
  replaced: OmBackupPolicyScope[];
  /** How many managed clusters use the policy afterwards. */
  users: number;
  /** Whether a cluster begins to use the policy. */
  begins: boolean;
  /** The clusters that stop using the policy, with the policy each takes then. */
  leaving: { cluster: OmBackupPolicyScope; policy: string }[];
}

/** The policy of each cluster, resolved cluster, project, global. */
const policyOf =
  (own: Map<string, string>) =>
  (cluster: OmBackupPolicyScope): string =>
    own.get(cluster.cluster_id) ||
    own.get(cluster.project_id) ||
    own.get('') ||
    NO_BACKUP_POLICY;

export function scopePlan(
  policy: OmBackupPolicy | null,
  form: ScopeForm,
  scopes: OmBackupPolicyScope[]
): ScopePlan {
  const self = policy?.policy_id ?? NEW_POLICY;
  const isChosen = (scope: OmBackupPolicyScope): boolean =>
    isGlobal(scope)
      ? form.kind === 'all'
      : isProject(scope)
        ? form.kind === 'projects' && form.projects.includes(scopeId(scope))
        : form.kind === 'clusters' && form.clusters.includes(scopeId(scope));
  // A narrower choice of the policy itself stays beside a wider one.
  const stays = (scope: OmBackupPolicyScope): boolean =>
    scope.policy === self &&
    ((form.kind === 'all' && !isGlobal(scope)) ||
      (form.kind === 'projects' && isCluster(scope)));
  const ownChoices = scopes.filter(
    (scope) =>
      scope.policy !== '' &&
      scope.policy !== self &&
      ((form.kind === 'all' && !isGlobal(scope)) ||
        (form.kind === 'projects' &&
          isCluster(scope) &&
          form.projects.includes(scope.project_id)))
  );
  const switched = ownChoices.filter((scope) =>
    form.switched.includes(scopeId(scope))
  );

  const before = new Map(scopes.map((scope) => [scopeId(scope), scope.policy]));
  const after = new Map(before);
  scopes.forEach((scope) => {
    if (isChosen(scope)) {
      after.set(scopeId(scope), self);
    } else if (
      switched.includes(scope) ||
      (scope.policy === self && !stays(scope))
    ) {
      after.set(scopeId(scope), '');
    }
  });
  // A switched cluster whose project keeps another policy needs the choice itself.
  switched.filter(isCluster).forEach((cluster) => {
    if (policyOf(after)(cluster) !== self) {
      after.set(cluster.cluster_id, self);
    }
  });

  const changes = scopes
    .filter((scope) => after.get(scopeId(scope)) !== scope.policy)
    .map((scope) => ({
      ...(isCluster(scope)
        ? { cluster_id: scope.cluster_id }
        : isProject(scope)
          ? { project_id: scope.project_id }
          : {}),
      use: after.get(scopeId(scope)) === self,
      previous: scope.policy,
    }));
  const clusters = scopes.filter(isCluster);
  const usedBefore = clusters.filter(
    (cluster) => policyOf(before)(cluster) === self
  );
  const usedAfter = clusters.filter(
    (cluster) => policyOf(after)(cluster) === self
  );
  return {
    changes,
    ownChoices,
    besides:
      form.kind === 'projects'
        ? scopes.filter(
            (scope) => stays(scope) && !form.projects.includes(scope.project_id)
          )
        : [],
    replaced: scopes.filter(
      (scope) => isChosen(scope) && scope.policy !== '' && scope.policy !== self
    ),
    users: usedAfter.length,
    begins: usedAfter.some((cluster) => !usedBefore.includes(cluster)),
    leaving: usedBefore
      .filter((cluster) => !usedAfter.includes(cluster))
      .map((cluster) => ({ cluster, policy: policyOf(after)(cluster) })),
  };
}

/** How many scopes one write may change. */
const MAX_CHANGES = 5000;

/** What is wrong with the choice, or empty. */
export function scopeError(
  { kind, projects, clusters }: ScopeForm,
  { changes }: ScopePlan,
  scopes: OmBackupPolicyScope[]
): string {
  // Without the global scope nothing would make the policy the default.
  if (kind === 'all' && !scopes.some(isGlobal)) {
    return 'PMM did not say which policy the clusters use now. Close this dialog and open it again.';
  }
  if (kind === 'projects' && projects.length === 0) {
    return 'Choose at least one project.';
  }
  if (kind === 'clusters' && clusters.length === 0) {
    return 'Choose at least one cluster.';
  }
  return changes.length > MAX_CHANGES
    ? `This changes ${changes.length} projects and clusters, and PMM takes at most ${MAX_CHANGES} in one save. Choose fewer.`
    : '';
}

export const policyLabel = (
  policyId: string,
  policies: OmBackupPolicy[]
): string =>
  policyId === NO_BACKUP_POLICY
    ? 'No scheduled backups'
    : (policies.find((policy) => policy.policy_id === policyId)?.name ??
      'Unknown policy');

export const scopeLabel = (scope: OmBackupPolicyScope): string =>
  isProject(scope) ? `Project ${scope.name}` : scope.name;

/** Which scopes name a policy, the widest first, in words; empty for none. */
export const usedByText = (
  policy: OmBackupPolicy,
  scopes: OmBackupPolicyScope[]
): string =>
  usersOf(policy.policy_id, scopes)
    .map((scope) => (isGlobal(scope) ? 'All clusters' : scopeLabel(scope)))
    .join(', ');
