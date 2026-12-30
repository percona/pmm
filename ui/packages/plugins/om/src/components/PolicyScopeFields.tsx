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
  Autocomplete,
  Box,
  Checkbox,
  FormControl,
  FormControlLabel,
  FormHelperText,
  FormLabel,
  Paper,
  Radio,
  RadioGroup,
  Stack,
  TextField,
  Typography,
} from '@mui/material';
import { NO_BACKUP_POLICY } from '../backupPolicies';
import {
  isCluster,
  isProject,
  policyLabel,
  scopeId,
  scopeLabel,
  type ScopeForm,
  type ScopeKind,
  type ScopePlan,
} from '../policyScopes';
import type { OmBackupPolicy, OmBackupPolicyScope } from '../types';

const KINDS: { kind: ScopeKind; label: string; hint: string }[] = [
  {
    kind: 'none',
    label: 'No clusters yet',
    hint: 'The policy takes no backups until a cluster uses it.',
  },
  {
    kind: 'all',
    label: 'All clusters',
    hint: 'The default for every managed cluster, also for the ones you add later.',
  },
  {
    kind: 'projects',
    label: 'Projects',
    hint: 'Every managed cluster of these projects, also the ones you add later.',
  },
  {
    kind: 'clusters',
    label: 'Selected clusters',
    hint: 'Only the managed clusters you choose.',
  },
];

/** A searchable list of projects or clusters with several choices. */
const ScopePicker = ({
  label,
  noOptionsText,
  scopes,
  value,
  invalid,
  disabled,
  detail,
  onChange,
}: {
  label: string;
  noOptionsText: string;
  scopes: OmBackupPolicyScope[];
  value: string[];
  invalid: boolean;
  disabled: boolean;
  /** What tells a scope from another one with its name. */
  detail: (scope: OmBackupPolicyScope) => string;
  onChange: (value: string[]) => void;
}) => (
  <Autocomplete
    multiple
    size="small"
    disableCloseOnSelect
    disabled={disabled}
    options={scopes}
    value={scopes.filter((scope) => value.includes(scopeId(scope)))}
    onChange={(_event, chosen) => onChange(chosen.map(scopeId))}
    getOptionKey={scopeId}
    getOptionLabel={(scope) => scope.name}
    isOptionEqualToValue={(a, b) => scopeId(a) === scopeId(b)}
    noOptionsText={noOptionsText}
    renderOption={({ key, ...props }, scope, { selected }) => (
      <li key={key} {...props}>
        <Checkbox size="small" checked={selected} sx={{ p: 0, mr: 1 }} />
        <Stack>
          <span>{scope.name}</span>
          <Typography variant="caption" color="text.secondary">
            {detail(scope)}
          </Typography>
        </Stack>
      </li>
    )}
    renderInput={(params) => (
      <TextField {...params} label={label} error={invalid} />
    )}
  />
);

/** The projects and clusters that keep another choice of their own, each with a box to switch it to this policy. */
const OwnChoices = ({
  scopes,
  policies,
  switched,
  onChange,
}: {
  scopes: OmBackupPolicyScope[];
  policies: OmBackupPolicy[];
  switched: string[];
  onChange: (switched: string[]) => void;
}) => {
  const ids = scopes.map(scopeId);
  const chosen = ids.filter((id) => switched.includes(id));
  return (
    <Paper variant="outlined" sx={{ p: 2 }} data-testid="om-policy-own-choices">
      <Typography variant="body2">
        These have a choice of their own and keep it. Tick the ones that are to
        use this policy too.
      </Typography>
      {ids.length > 1 && (
        <FormControlLabel
          control={
            <Checkbox
              size="small"
              checked={chosen.length === ids.length}
              indeterminate={chosen.length > 0 && chosen.length < ids.length}
              onChange={(event) => onChange(event.target.checked ? ids : [])}
            />
          }
          label="Switch all of them"
        />
      )}
      <Stack sx={{ maxHeight: 200, overflowY: 'auto', pl: 2 }}>
        {scopes.map((scope) => (
          <FormControlLabel
            key={scopeId(scope)}
            control={
              <Checkbox
                size="small"
                checked={switched.includes(scopeId(scope))}
                onChange={(event) =>
                  onChange(
                    event.target.checked
                      ? [...chosen, scopeId(scope)]
                      : chosen.filter((id) => id !== scopeId(scope))
                  )
                }
              />
            }
            label={`${scopeLabel(scope)}: ${policyLabel(scope.policy, policies)}`}
          />
        ))}
      </Stack>
    </Paper>
  );
};

/** What saving the choice changes for the clusters, in words. */
const planTexts = (
  { besides, replaced, users, begins, leaving }: ScopePlan,
  policies: OmBackupPolicy[]
): string[] => {
  const named = (scopes: OmBackupPolicyScope[]) =>
    scopes.map((scope) => scope.name).join(', ');
  const nextPolicies = [...new Set(leaving.map(({ policy }) => policy))];
  const [global] = replaced.filter((scope) => !scopeId(scope));
  const others = replaced.filter((scope) => scopeId(scope));
  return [
    global
      ? `The default for all clusters is now: ${policyLabel(global.policy, policies)}. This policy takes its place.`
      : '',
    others.length > 0
      ? `This policy takes the place of another choice: ${others.map((scope) => `${scopeLabel(scope)} (${policyLabel(scope.policy, policies)})`).join(', ')}.`
      : '',
    besides.length > 0
      ? `Also used by a choice of the cluster itself, which stays: ${named(besides)}.`
      : '',
    ...nextPolicies.map(
      (policy) =>
        `${policy === NO_BACKUP_POLICY ? 'Goes back to no scheduled backups' : `Goes back to the policy ${policyLabel(policy, policies)}`}, which it inherits: ${named(
          leaving
            .filter((left) => left.policy === policy)
            .map(({ cluster }) => cluster)
        )}.`
    ),
    leaving.length > 0
      ? 'The backups that this policy took there stay until you delete them.'
      : '',
    begins
      ? 'Where the policy begins to apply, PMM takes no backup for a time that has passed, and deletes no old backup before an admin allows it for that cluster.'
      : '',
    `Managed clusters that use the policy once you save: ${users}.`,
  ].filter(Boolean);
};

/** Which clusters use the policy, and what the choice means for them. */
export const PolicyScopeFields = ({
  form,
  plan,
  error,
  disabled,
  policies,
  scopes,
  onChange,
}: {
  form: ScopeForm;
  plan: ScopePlan;
  error: string;
  disabled: boolean;
  policies: OmBackupPolicy[];
  scopes: OmBackupPolicyScope[];
  onChange: (change: Partial<ScopeForm>) => void;
}) => {
  const projects = scopes.filter(isProject);
  const present = (scope: OmBackupPolicyScope) =>
    scope.policy
      ? `Now: ${policyLabel(scope.policy, policies)}`
      : 'No choice of its own';
  return (
    <FormControl component="fieldset" data-testid="om-policy-scopes">
      <FormLabel component="legend">Clusters that use this policy</FormLabel>
      <RadioGroup
        value={form.kind}
        onChange={(event) =>
          onChange({ kind: event.target.value as ScopeKind })
        }
      >
        {KINDS.map(({ kind, label, hint }) => (
          <Box key={kind}>
            <FormControlLabel
              value={kind}
              control={<Radio size="small" />}
              label={label}
            />
            {form.kind === kind && (
              <Stack sx={{ gap: 1.5, pl: 3.5, pb: 1 }}>
                <FormHelperText sx={{ m: 0 }}>{hint}</FormHelperText>
                {kind === 'projects' && (
                  <ScopePicker
                    label="Projects"
                    noOptionsText="No project matches"
                    scopes={projects}
                    value={form.projects}
                    invalid={error !== ''}
                    disabled={disabled}
                    detail={present}
                    onChange={(chosen) => onChange({ projects: chosen })}
                  />
                )}
                {kind === 'clusters' && (
                  <ScopePicker
                    label="Clusters"
                    noOptionsText="No managed cluster matches"
                    scopes={scopes.filter(isCluster)}
                    value={form.clusters}
                    invalid={error !== ''}
                    disabled={disabled}
                    detail={(cluster) =>
                      [
                        projects.find(
                          (project) => project.project_id === cluster.project_id
                        )?.name,
                        present(cluster),
                      ]
                        .filter(Boolean)
                        .join(' - ')
                    }
                    onChange={(chosen) => onChange({ clusters: chosen })}
                  />
                )}
                {error && (
                  <FormHelperText error sx={{ m: 0 }}>
                    {error}
                  </FormHelperText>
                )}
                {plan.ownChoices.length > 0 && (
                  <OwnChoices
                    scopes={plan.ownChoices}
                    policies={policies}
                    switched={form.switched}
                    onChange={(switched) => onChange({ switched })}
                  />
                )}
              </Stack>
            )}
          </Box>
        ))}
      </RadioGroup>
      <Stack data-testid="om-policy-scope-plan" sx={{ gap: 0.5, mt: 1 }}>
        {planTexts(plan, policies).map((text) => (
          <Typography key={text} variant="body2" color="text.secondary">
            {text}
          </Typography>
        ))}
      </Stack>
    </FormControl>
  );
};
