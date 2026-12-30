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

import { useState } from 'react';
import {
  Alert,
  Autocomplete,
  Button,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  MenuItem,
  Paper,
  Stack,
  Switch,
  TextField,
  Typography,
} from '@mui/material';
import { ConfirmDeletionDialog } from './ConfirmDeletionDialog';
import { OmError } from './OmError';
import { PolicyScopeFields } from './PolicyScopeFields';
import { OmApiError } from '../api';
import {
  FREQUENCY_LABEL,
  MAX_RULES,
  MONTH_DAYS,
  WEEKDAYS,
  newRuleForm,
  policyForm,
  policyInput,
  timeZones,
  validatePolicyForm,
  type Frequency,
  type PolicyForm,
  type PolicyFormErrors,
  type RuleField,
  type RuleForm,
  type ScheduleForm,
} from '../backupPolicies';
import {
  usePreviewBackupPolicy,
  useSaveBackupPolicy,
} from '../backupPolicyHooks';
import {
  backupsText,
  deletedInStepsText,
  deletionText,
  spanText,
} from '../backupSchedule';
import {
  scopeError,
  scopeForm,
  scopePlan,
  type ScopeForm,
} from '../policyScopes';
import { writeErrorText } from '../settingsHooks';
import type {
  OmBackupPolicy,
  OmBackupPolicyPreview,
  OmBackupPolicyScope,
} from '../types';

type RuleErrors = Partial<Record<RuleField, string>>;

/** What a field shows: its error, else its hint. */
const helper = (error: string | undefined, hint = '') => ({
  error: !!error,
  helperText: error || hint,
});

/** When a rule is due: how often, and the fields that frequency needs. */
const ScheduleFields = ({
  schedule,
  errors,
  onChange,
}: {
  schedule: ScheduleForm;
  errors: RuleErrors;
  onChange: (change: Partial<ScheduleForm>) => void;
}) => (
  <>
    <TextField
      select
      size="small"
      label="Back up"
      value={schedule.frequency}
      onChange={(event) =>
        onChange({ frequency: event.target.value as Frequency })
      }
      sx={{ minWidth: 170 }}
    >
      {Object.entries(FREQUENCY_LABEL).map(([value, label]) => (
        <MenuItem key={value} value={value}>
          {label}
        </MenuItem>
      ))}
    </TextField>
    {schedule.frequency === 'weekly' && (
      <TextField
        select
        size="small"
        label="On"
        value={schedule.weekday}
        onChange={(event) => onChange({ weekday: Number(event.target.value) })}
        sx={{ minWidth: 130 }}
      >
        {WEEKDAYS.map((day, index) => (
          <MenuItem key={day} value={index}>
            {day}
          </MenuItem>
        ))}
      </TextField>
    )}
    {schedule.frequency === 'monthly' && (
      <TextField
        select
        size="small"
        label="Day of the month"
        value={schedule.monthDay}
        onChange={(event) => onChange({ monthDay: Number(event.target.value) })}
        sx={{ minWidth: 150 }}
      >
        {MONTH_DAYS.map((day) => (
          <MenuItem key={day} value={day}>
            {day}
          </MenuItem>
        ))}
      </TextField>
    )}
    {schedule.frequency === 'hourly' && (
      <TextField
        size="small"
        type="number"
        label="At minute"
        value={schedule.minute}
        onChange={(event) => onChange({ minute: event.target.value })}
        {...helper(errors.minute)}
      />
    )}
    {schedule.frequency === 'cron' && (
      <TextField
        size="small"
        label="Cron expression"
        value={schedule.cron}
        onChange={(event) => onChange({ cron: event.target.value })}
        {...helper(
          errors.cron,
          'Minute, hour, day of month, month, day of week. At most once an hour.'
        )}
        sx={{ flexGrow: 1 }}
      />
    )}
    {['daily', 'weekly', 'monthly'].includes(schedule.frequency) && (
      <TextField
        size="small"
        type="time"
        label="At"
        value={schedule.time}
        onChange={(event) => onChange({ time: event.target.value })}
        {...helper(errors.time)}
      />
    )}
  </>
);

const RuleFields = ({
  rule,
  errors,
  number,
  onChange,
  onRemove,
}: {
  rule: RuleForm;
  errors: RuleErrors;
  number: number;
  onChange: (change: Partial<RuleForm>) => void;
  /** None for the only rule, which a policy needs. */
  onRemove?: () => void;
}) => (
  <Paper
    variant="outlined"
    role="group"
    aria-label={`Rule ${number}`}
    data-testid={`om-policy-rule-${number}`}
    sx={{ p: 2 }}
  >
    <Stack sx={{ gap: 2 }}>
      <Stack direction="row" sx={{ gap: 2, alignItems: 'flex-start' }}>
        <TextField
          size="small"
          label="Rule name"
          value={rule.name}
          onChange={(event) => onChange({ name: event.target.value })}
          {...helper(errors.name)}
          sx={{ flexGrow: 1 }}
        />
        <FormControlLabel
          control={
            <Switch
              checked={rule.enabled}
              onChange={(event) => onChange({ enabled: event.target.checked })}
            />
          }
          label="On"
        />
        {onRemove && (
          <Button color="inherit" onClick={onRemove}>
            Remove rule
          </Button>
        )}
      </Stack>
      <Stack direction="row" sx={{ gap: 2, flexWrap: 'wrap' }}>
        <ScheduleFields
          schedule={rule.schedule}
          errors={errors}
          onChange={(change) =>
            onChange({ schedule: { ...rule.schedule, ...change } })
          }
        />
        <Autocomplete
          size="small"
          disableClearable
          options={timeZones(rule.timeZone)}
          value={rule.timeZone}
          onChange={(_event, timeZone) => onChange({ timeZone })}
          renderInput={(params) => (
            <TextField
              {...params}
              label="Time zone"
              {...helper(errors.timeZone)}
            />
          )}
          sx={{ minWidth: 220 }}
        />
      </Stack>
      <Stack direction="row" sx={{ gap: 2, flexWrap: 'wrap' }}>
        <TextField
          select
          size="small"
          label="Keep"
          value={rule.keep}
          onChange={(event) =>
            onChange({ keep: event.target.value as RuleForm['keep'] })
          }
          sx={{ minWidth: 170 }}
        >
          <MenuItem value="last">The last backups</MenuItem>
          <MenuItem value="days">Backups for days</MenuItem>
        </TextField>
        <TextField
          size="small"
          type="number"
          label={rule.keep === 'last' ? 'Number of backups' : 'Days'}
          value={rule.keepCount}
          onChange={(event) => onChange({ keepCount: event.target.value })}
          {...helper(errors.keepCount)}
        />
        <TextField
          size="small"
          type="number"
          label="Start at most this late, in minutes"
          value={rule.startLimitMinutes}
          onChange={(event) =>
            onChange({ startLimitMinutes: event.target.value })
          }
          {...helper(
            errors.startLimitMinutes,
            'Later, or once the rule is due again, the backup is skipped.'
          )}
          sx={{ minWidth: 260 }}
        />
      </Stack>
    </Stack>
  </Paper>
);

/** Which backups a change deletes, now or after the next good one, for the admin who confirms it. */
const PolicyDeletions = ({ preview }: { preview: OmBackupPolicyPreview }) => {
  const clusters = preview.clusters ?? [];
  const total = (
    count: (cluster: (typeof clusters)[number]) => number | undefined
  ) => clusters.reduce((sum, cluster) => sum + (count(cluster) ?? 0), 0);
  return (
    <Alert severity="warning" data-testid="om-policy-deletions">
      <Typography variant="body2">
        The changed rules keep less.{' '}
        {deletionText({
          count: preview.total_backups,
          now: total((cluster) => cluster.backups_now),
          checked: total((cluster) => cluster.backups_checked),
        })}{' '}
        The newest good backup of a rule always stays. A deletion cannot be
        undone.
      </Typography>
      {clusters.map((cluster) => (
        <Typography key={cluster.cluster_id} variant="body2">
          {[
            `${cluster.cluster_name}: ${backupsText(cluster.backups)} (${deletedInStepsText({ count: cluster.backups, now: cluster.backups_now ?? 0, checked: cluster.backups_checked })})`,
            spanText(cluster.oldest_at, cluster.newest_at),
          ]
            .filter(Boolean)
            .join(' ')}
        </Typography>
      ))}
    </Alert>
  );
};

/** gRPC's Aborted, which PMM answers when someone else changed the policy first. */
const CODE_ABORTED = 10;
const CODE_ALREADY_EXISTS = 6;

/** The dialog that creates a backup policy, or changes the one given after it named the backups the change deletes. */
export const BackupPolicyDialog = ({
  policy,
  policies,
  scopes,
  onClose,
}: {
  /** The policy to change, as it was read; null creates one. */
  policy: OmBackupPolicy | null;
  policies: OmBackupPolicy[];
  /** What each scope set when the dialog opened. */
  scopes: OmBackupPolicyScope[];
  onClose: () => void;
}) => {
  const [form, setForm] = useState<PolicyForm>(() => policyForm(policy));
  const [scopeChoice, setScopeChoice] = useState<ScopeForm>(() =>
    scopeForm(policy, scopes)
  );
  const plan = scopePlan(policy, scopeChoice, scopes);
  const [errors, setErrors] = useState<PolicyFormErrors | null>(null);
  const [scopesWrong, setScopesWrong] = useState('');
  const [deletions, setDeletions] = useState<OmBackupPolicyPreview | null>(
    null
  );
  const preview = usePreviewBackupPolicy();
  const save = useSaveBackupPolicy();
  const [changed, setChanged] = useState(false);
  const busy = preview.isPending || save.isPending;
  const failure = preview.error ?? save.error;
  // Set once a save got no answer from PMM itself, so that the next refusal can come from that save.
  const [maybeSaved, setMaybeSaved] = useState(false);
  const code = failure instanceof OmApiError ? failure.code : undefined;
  const outdated = code === CODE_ABORTED;
  const savedBefore =
    maybeSaved && (outdated || (!policy && code === CODE_ALREADY_EXISTS));

  const touch = () => {
    setChanged(true);
    preview.reset();
    save.reset();
  };
  const change = (next: Partial<PolicyForm>) => {
    setForm((before) => ({ ...before, ...next }));
    setErrors(null);
    touch();
  };
  const changeScopes = (next: Partial<ScopeForm>) => {
    setScopeChoice((before) => ({ ...before, ...next }));
    setScopesWrong('');
    touch();
  };
  const changeRule = (key: string, next: Partial<RuleForm>) =>
    change({
      rules: form.rules.map((rule) =>
        rule.key === key ? { ...rule, ...next } : rule
      ),
    });

  const input = policyInput(form, plan.changes);
  const write = (confirmedDigest: string) =>
    save.mutate(
      { policy, input, confirmedDigest },
      // A refusal may mean that other backups go by now, so they are asked for again.
      {
        onSuccess: onClose,
        onError: (error) => {
          setDeletions(null);
          if (!(error instanceof OmApiError) || error.code === undefined) {
            setMaybeSaved(true);
          }
        },
      }
    );

  const onSave = () => {
    const found = validatePolicyForm(form);
    const wrong = scopeError(scopeChoice, plan, scopes);
    setErrors(found);
    setScopesWrong(wrong);
    if (found || wrong) {
      return;
    }
    save.reset();
    if (!policy) {
      write('');
      return;
    }
    preview.mutate(
      { policy, input },
      {
        onSuccess: (answer) =>
          answer.total_backups > 0 ? setDeletions(answer) : write(''),
      }
    );
  };

  return (
    <Dialog
      open
      // A click beside the dialog or Esc must not drop what was entered.
      onClose={busy || changed ? undefined : onClose}
      maxWidth="md"
      fullWidth
    >
      <DialogTitle>
        {policy ? `Edit backup policy ${policy.name}` : 'New backup policy'}
      </DialogTitle>
      <DialogContent dividers>
        <Stack
          component="fieldset"
          disabled={busy}
          sx={{ gap: 2, border: 0, p: 0, m: 0, minWidth: 0 }}
        >
          <TextField
            size="small"
            label="Policy name"
            value={form.name}
            onChange={(event) => change({ name: event.target.value })}
            {...helper(errors?.name)}
          />
          <TextField
            size="small"
            label="Description"
            value={form.description}
            onChange={(event) => change({ description: event.target.value })}
          />
          <FormControlLabel
            control={
              <Switch
                checked={form.enabled}
                onChange={(event) => change({ enabled: event.target.checked })}
              />
            }
            label="Take backups by this policy"
          />
          {form.rules.map((rule, index) => (
            <RuleFields
              key={rule.key}
              rule={rule}
              number={index + 1}
              errors={errors?.rules[rule.key] ?? {}}
              onChange={(next) => changeRule(rule.key, next)}
              onRemove={
                form.rules.length > 1
                  ? () =>
                      change({
                        rules: form.rules.filter(
                          (other) => other.key !== rule.key
                        ),
                      })
                  : undefined
              }
            />
          ))}
          {policy && (
            <Typography variant="body2" color="text.secondary">
              PMM keeps the backups of a rule that you remove until you delete
              them.
            </Typography>
          )}
          <Button
            sx={{ alignSelf: 'flex-start' }}
            disabled={form.rules.length >= MAX_RULES}
            onClick={() => change({ rules: [...form.rules, newRuleForm()] })}
          >
            Add rule
          </Button>
          <PolicyScopeFields
            form={scopeChoice}
            plan={plan}
            error={scopesWrong}
            disabled={busy}
            policies={policies}
            scopes={scopes}
            onChange={changeScopes}
          />
        </Stack>
      </DialogContent>
      <DialogContent
        sx={{
          flexShrink: 0,
          py: failure ? 2 : 0,
          overflow: 'visible',
        }}
      >
        {failure && (
          <OmError
            placement="item"
            title="Could not save the backup policy"
            messages={
              savedBefore
                ? 'PMM did not answer an earlier try, so that one may have been saved. Close this dialog and look at the policy in the list before you try again.'
                : outdated
                  ? [
                      policy
                        ? 'Someone changed the policy, or which clusters use it, after you opened it, so your changes are not saved. Close this dialog, open the policy again and repeat them.'
                        : 'Someone changed which policy these clusters use after you opened this dialog, so the policy is not saved. Close the dialog and create the policy again.',
                      `PMM says: ${failure.message}`,
                    ]
                  : writeErrorText(
                      failure,
                      preview.error && !maybeSaved
                        ? 'PMM did not answer, so nothing was saved. Try again.'
                        : undefined
                    )
            }
          />
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose} disabled={busy}>
          Cancel
        </Button>
        <Button
          variant="contained"
          disabled={busy || !!deletions}
          onClick={onSave}
          startIcon={
            busy ? <CircularProgress size={16} color="inherit" /> : undefined
          }
        >
          Save
        </Button>
      </DialogActions>
      {deletions && (
        <ConfirmDeletionDialog
          title={`Delete backups of policy ${policy?.name}?`}
          confirmLabel={`Save and allow deletion of ${backupsText(deletions.total_backups)}`}
          pending={save.isPending}
          onKeep={() => setDeletions(null)}
          onConfirm={() => write(deletions.digest)}
        >
          <PolicyDeletions preview={deletions} />
        </ConfirmDeletionDialog>
      )}
    </Dialog>
  );
};
