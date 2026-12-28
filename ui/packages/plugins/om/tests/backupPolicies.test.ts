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
  cronOfSchedule,
  deletedWhenText,
  policyForm,
  policyInput,
  retentionText,
  scheduleOfCron,
  scheduleText,
  timeZones,
  validatePolicyForm,
} from '../src/backupPolicies';
import { aPolicy } from './backupServer';

describe('the schedule of a rule', () => {
  it.each([
    ['5 * * * *', 'hourly', 'Every hour at minute 5 (UTC)'],
    ['30 2 * * *', 'daily', 'Every day at 02:30 (UTC)'],
    ['0 14 * * 1', 'weekly', 'Every Monday at 14:00 (UTC)'],
    ['0 0 28 * *', 'monthly', 'On day 28 of every month at 00:00 (UTC)'],
    ['0 0 31 * *', 'cron', 'Cron 0 0 31 * * (UTC)'],
    ['0 */6 * * *', 'cron', 'Cron 0 */6 * * * (UTC)'],
    ['0 2 * 1 *', 'cron', 'Cron 0 2 * 1 * (UTC)'],
    ['0 2 1 * 1', 'cron', 'Cron 0 2 1 * 1 (UTC)'],
    ['0 2 * * 1-5', 'cron', 'Cron 0 2 * * 1-5 (UTC)'],
    ['75 2 * * *', 'cron', 'Cron 75 2 * * * (UTC)'],
  ])('reads %s as %s and writes it back', (cron, frequency, text) => {
    const schedule = scheduleOfCron(cron);
    expect(schedule.frequency).toBe(frequency);
    expect(cronOfSchedule(schedule)).toBe(cron);
    expect(scheduleText({ cron, time_zone: 'UTC' })).toBe(text);
  });
});

describe('what a rule keeps', () => {
  it.each([
    [{ keep_last: 1 }, 'keeps the last 1 backup', '1 newer good backup.'],
    [{ keep_last: 7 }, 'keeps the last 7 backups', '7 newer good backups.'],
    [
      { keep_last: null, keep_days: 30 },
      'keeps 30 days of backups',
      'more than 30 days newer.',
    ],
  ])('says it for %o', (rule, kept, deleted) => {
    expect(retentionText(rule)).toBe(kept);
    expect(deletedWhenText(rule).endsWith(deleted)).toBe(true);
  });
});

describe('the policy form', () => {
  it('sends an unchanged policy back as it was, with the ids of its rules', () => {
    const policy = aPolicy();
    expect(policyInput(policyForm(policy), [])).toEqual({
      scopes: [],
      name: 'nightly',
      description: 'Every night',
      enabled: true,
      rules: [
        {
          rule_id: 'rule-1',
          name: 'daily',
          enabled: true,
          cron: '0 2 * * *',
          time_zone: 'Europe/Warsaw',
          type: 'logical',
          keep_last: 7,
          start_limit_minutes: 240,
        },
      ],
    });
  });

  it('keeps the spelling of an expression until its schedule changes', () => {
    const [rule] = aPolicy().rules ?? [];
    const form = policyForm(
      aPolicy({ rules: [{ ...rule, cron: '00 02 * * *' }] })
    );
    expect(policyInput(form, []).rules[0].cron).toBe('00 02 * * *');
    const [read] = form.rules;
    const changed = { ...read, schedule: { ...read.schedule, time: '03:00' } };
    expect(policyInput({ ...form, rules: [changed] }, []).rules[0].cron).toBe(
      '0 3 * * *'
    );
  });

  it('starts a new policy with a daily rule that has no id', () => {
    const form = policyForm(null);
    expect(form.rules).toHaveLength(1);
    expect(policyInput(form, []).rules[0]).toMatchObject({
      rule_id: '',
      cron: '0 2 * * *',
      keep_last: 7,
    });
  });

  it('finds what is wrong before PMM is asked', () => {
    const form = policyForm(aPolicy());
    expect(validatePolicyForm(form)).toBeNull();
    const [rule] = form.rules;
    expect(
      validatePolicyForm({
        ...form,
        name: ' ',
        rules: [
          { ...rule, keepCount: '0', startLimitMinutes: '14' },
          {
            ...rule,
            key: 'b',
            schedule: { ...rule.schedule, frequency: 'cron', cron: '0 2 *' },
          },
          {
            ...rule,
            key: 'c',
            name: 'hourly',
            keep: 'days',
            keepCount: '1.5',
            schedule: { ...rule.schedule, frequency: 'hourly', minute: '60' },
          },
        ],
      })
    ).toEqual({
      name: 'Enter a name.',
      rules: {
        'rule-1': {
          name: 'Another rule has this name.',
          keepCount: 'Enter a whole number from 1 to 1000.',
          startLimitMinutes: 'Enter a whole number from 15 to 1440.',
        },
        b: {
          name: 'Another rule has this name.',
          cron: 'Enter five fields: minute, hour, day of month, month and day of week.',
        },
        c: {
          minute: 'Enter a whole number from 0 to 59.',
          keepCount: 'Enter a whole number from 1 to 3650.',
        },
      },
    });
  });

  it('offers a zone the browser does not know when a rule has it', () => {
    expect(timeZones('Mars/Base')).toContain('Mars/Base');
    expect(timeZones('UTC').filter((zone) => zone === 'UTC')).toHaveLength(1);
  });
});
