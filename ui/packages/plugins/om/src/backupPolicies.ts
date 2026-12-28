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

import type {
  OmBackupPolicy,
  OmBackupPolicyInput,
  OmBackupPolicyRule,
  OmBackupPolicyScopeChange,
} from './types';

/** The value of `backup.policy` for a cluster without one. */
export const NO_BACKUP_POLICY = 'none';

export const DEFAULT_START_LIMIT_MINUTES = 240;

const START_LIMIT = { min: 15, max: 1440 };
const KEEP_LAST = { min: 1, max: 1000 };
const KEEP_DAYS = { min: 1, max: 3650 };
export const MAX_RULES = 20;

export type Frequency = 'hourly' | 'daily' | 'weekly' | 'monthly' | 'cron';

export const FREQUENCY_LABEL: Record<Frequency, string> = {
  hourly: 'Every hour',
  daily: 'Every day',
  weekly: 'Every week',
  monthly: 'Every month',
  cron: 'Cron expression',
};

export const WEEKDAYS = [
  'Sunday',
  'Monday',
  'Tuesday',
  'Wednesday',
  'Thursday',
  'Friday',
  'Saturday',
];

/** Days that every month has. */
export const MONTH_DAYS = Array.from({ length: 28 }, (_, index) => index + 1);

/** When a rule is due, as the form asks for it; every field is kept while another frequency is chosen. */
export interface ScheduleForm {
  frequency: Frequency;
  /** `HH:MM`. */
  time: string;
  /** For an hourly rule. */
  minute: string;
  /** 0 is Sunday. */
  weekday: number;
  monthDay: number;
  cron: string;
}

/** A rule as the form holds it; numbers stay text until they are sent. */
export interface RuleForm {
  /** Tells the form's rules apart, new ones too. */
  key: string;
  /** Empty for a new rule. */
  ruleId: string;
  name: string;
  enabled: boolean;
  schedule: ScheduleForm;
  /** The schedule as it was read, to send a rule's expression back as it is; unset for a new rule. */
  readSchedule?: ScheduleForm;
  timeZone: string;
  keep: 'last' | 'days';
  keepCount: string;
  startLimitMinutes: string;
}

export interface PolicyForm {
  name: string;
  description: string;
  enabled: boolean;
  rules: RuleForm[];
}

const DEFAULT_SCHEDULE: ScheduleForm = {
  frequency: 'daily',
  time: '02:00',
  minute: '0',
  weekday: 0,
  monthDay: 1,
  cron: '',
};

const clock = (hour: string, minute: string): string =>
  `${hour.padStart(2, '0')}:${minute.padStart(2, '0')}`;

/** A cron expression as the form shows it: one of its choices where it says the same, else the expression. */
export function scheduleOfCron(cron: string): ScheduleForm {
  const custom: ScheduleForm = { ...DEFAULT_SCHEDULE, frequency: 'cron', cron };
  const fields = cron.trim().split(/\s+/);
  const [minute, hour, day, month, weekday] = fields;
  if (
    fields.length !== 5 ||
    month !== '*' ||
    !/^\d{1,2}$/.test(minute) ||
    Number(minute) > 59
  ) {
    return custom;
  }
  const base = { ...DEFAULT_SCHEDULE, cron };
  if (hour === '*') {
    return day === '*' && weekday === '*'
      ? { ...base, frequency: 'hourly', minute: String(Number(minute)) }
      : custom;
  }
  if (!/^\d{1,2}$/.test(hour) || Number(hour) > 23) {
    return custom;
  }
  const time = clock(hour, minute);
  if (day === '*' && weekday === '*') {
    return { ...base, frequency: 'daily', time };
  }
  if (day === '*' && /^[0-6]$/.test(weekday)) {
    return { ...base, frequency: 'weekly', time, weekday: Number(weekday) };
  }
  if (
    weekday === '*' &&
    /^\d{1,2}$/.test(day) &&
    MONTH_DAYS.includes(Number(day))
  ) {
    return { ...base, frequency: 'monthly', time, monthDay: Number(day) };
  }
  return custom;
}

/** The cron expression of what the form asks for. */
export function cronOfSchedule(schedule: ScheduleForm): string {
  const [hour, minute] = schedule.time.split(':').map(Number);
  switch (schedule.frequency) {
    case 'hourly':
      return `${Number(schedule.minute)} * * * *`;
    case 'daily':
      return `${minute} ${hour} * * *`;
    case 'weekly':
      return `${minute} ${hour} * * ${schedule.weekday}`;
    case 'monthly':
      return `${minute} ${hour} ${schedule.monthDay} * *`;
    default:
      return schedule.cron.trim();
  }
}

/** When a rule is due, in words. */
export function scheduleText({
  cron,
  time_zone: zone,
}: Pick<OmBackupPolicyRule, 'cron' | 'time_zone'>): string {
  const schedule = scheduleOfCron(cron);
  switch (schedule.frequency) {
    case 'hourly':
      return `Every hour at minute ${schedule.minute} (${zone})`;
    case 'daily':
      return `Every day at ${schedule.time} (${zone})`;
    case 'weekly':
      return `Every ${WEEKDAYS[schedule.weekday]} at ${schedule.time} (${zone})`;
    case 'monthly':
      return `On day ${schedule.monthDay} of every month at ${schedule.time} (${zone})`;
    default:
      return `Cron ${cron} (${zone})`;
  }
}

const counted = (count: number, one: string, many = `${one}s`): string =>
  `${count} ${count === 1 ? one : many}`;

/** What a rule keeps, in words. */
export const retentionText = ({
  keep_last: last,
  keep_days: days,
}: Pick<OmBackupPolicyRule, 'keep_last' | 'keep_days'>): string =>
  last
    ? `keeps the last ${counted(last, 'backup')}`
    : `keeps ${counted(days ?? 0, 'day')} of backups`;

/** When PMM deletes a backup of a rule, in words. */
export const deletedWhenText = ({
  keep_last: last,
  keep_days: days,
}: Pick<OmBackupPolicyRule, 'keep_last' | 'keep_days'>): string =>
  last
    ? `PMM deletes it once the rule has ${counted(last, 'newer good backup')}.`
    : `PMM deletes it once the rule's newest good backup is more than ${counted(days ?? 0, 'day')} newer.`;

/** The reader's own time zone, or UTC where the browser does not tell. */
export const localTimeZone = (): string =>
  Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';

/** The time zones the browser knows, with UTC and the one given. */
export function timeZones(current: string): string[] {
  const known =
    (
      Intl as typeof Intl & {
        supportedValuesOf?: (key: 'timeZone') => string[];
      }
    ).supportedValuesOf?.('timeZone') ?? [];
  return [...new Set(['UTC', ...known, ...(current ? [current] : [])])];
}

let ruleKeys = 0;

export function newRuleForm(name = ''): RuleForm {
  ruleKeys += 1;
  return {
    key: `new-${ruleKeys}`,
    ruleId: '',
    name,
    enabled: true,
    schedule: DEFAULT_SCHEDULE,
    timeZone: localTimeZone(),
    keep: 'last',
    keepCount: '7',
    startLimitMinutes: String(DEFAULT_START_LIMIT_MINUTES),
  };
}

/** The form of a policy, or of a new one with a daily rule. */
export function policyForm(policy: OmBackupPolicy | null): PolicyForm {
  if (!policy) {
    return {
      name: '',
      description: '',
      enabled: true,
      rules: [newRuleForm('daily')],
    };
  }
  return {
    name: policy.name,
    description: policy.description,
    enabled: policy.enabled,
    rules: (policy.rules ?? []).map((rule) => {
      const schedule = scheduleOfCron(rule.cron);
      return {
        key: rule.rule_id,
        ruleId: rule.rule_id,
        name: rule.name,
        enabled: rule.enabled,
        schedule,
        readSchedule: schedule,
        timeZone: rule.time_zone,
        keep: rule.keep_last ? 'last' : 'days',
        keepCount: String(rule.keep_last ?? rule.keep_days ?? ''),
        startLimitMinutes: String(rule.start_limit_minutes),
      };
    }),
  };
}

/** The expression a rule was read with while the form asks for the same, as another spelling would count as a change. */
const ruleCron = ({ schedule, readSchedule }: RuleForm): string => {
  const cron = cronOfSchedule(schedule);
  return readSchedule && cron === cronOfSchedule(readSchedule)
    ? readSchedule.cron
    : cron;
};

/** What a policy write sends; the ids keep a changed rule the one its backups name. */
export const policyInput = (
  form: PolicyForm,
  scopes: OmBackupPolicyScopeChange[]
): OmBackupPolicyInput => ({
  scopes,
  name: form.name.trim(),
  description: form.description.trim(),
  enabled: form.enabled,
  rules: form.rules.map((rule) => ({
    rule_id: rule.ruleId,
    name: rule.name.trim(),
    enabled: rule.enabled,
    cron: ruleCron(rule),
    time_zone: rule.timeZone,
    type: 'logical',
    ...(rule.keep === 'last'
      ? { keep_last: Number(rule.keepCount) }
      : { keep_days: Number(rule.keepCount) }),
    start_limit_minutes: Number(rule.startLimitMinutes),
  })),
});

export type RuleField =
  | 'name'
  | 'time'
  | 'minute'
  | 'cron'
  | 'timeZone'
  | 'keepCount'
  | 'startLimitMinutes';

export interface PolicyFormErrors {
  name?: string;
  /** By the rule's key. */
  rules: Record<string, Partial<Record<RuleField, string>>>;
}

const wholeNumber = (
  text: string,
  { min, max }: { min: number; max: number }
): string => {
  const value = Number(text);
  return /^\d+$/.test(text.trim()) && value >= min && value <= max
    ? ''
    : `Enter a whole number from ${min} to ${max}.`;
};

const scheduleErrors = (
  schedule: ScheduleForm
): Partial<Record<RuleField, string>> => {
  switch (schedule.frequency) {
    case 'hourly':
      return { minute: wholeNumber(schedule.minute, { min: 0, max: 59 }) };
    case 'cron':
      return {
        cron:
          schedule.cron.trim().split(/\s+/).length === 5
            ? ''
            : 'Enter five fields: minute, hour, day of month, month and day of week.',
      };
    default:
      return {
        time: /^\d{2}:\d{2}$/.test(schedule.time) ? '' : 'Enter a time.',
      };
  }
};

/** What the form can tell is wrong before PMM checks it, or null for nothing. */
export function validatePolicyForm(form: PolicyForm): PolicyFormErrors | null {
  const errors: PolicyFormErrors = { rules: {} };
  if (!form.name.trim()) {
    errors.name = 'Enter a name.';
  }
  form.rules.forEach((rule) => {
    const name = rule.name.trim();
    const taken = form.rules.some(
      (other) => other !== rule && other.name.trim() === name
    );
    const nameError = name
      ? taken
        ? 'Another rule has this name.'
        : ''
      : 'Enter a name.';
    const found = Object.entries({
      name: nameError,
      ...scheduleErrors(rule.schedule),
      timeZone: rule.timeZone ? '' : 'Choose a time zone.',
      keepCount: wholeNumber(
        rule.keepCount,
        rule.keep === 'last' ? KEEP_LAST : KEEP_DAYS
      ),
      startLimitMinutes: wholeNumber(rule.startLimitMinutes, START_LIMIT),
    }).filter(([, text]) => text);
    if (found.length > 0) {
      errors.rules[rule.key] = Object.fromEntries(found);
    }
  });
  return errors.name || Object.keys(errors.rules).length > 0 ? errors : null;
}
