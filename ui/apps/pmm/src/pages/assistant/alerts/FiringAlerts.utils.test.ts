import type { Investigation } from 'types/assistant.types';
import { describe, expect, it } from 'vitest';
import { INVESTIGATION } from 'webmcp/assistant/investigations/testInvestigation';
import type { AlertSubject } from 'webmcp/assistant/problems/alerts.utils';
import { findSighting } from './FiringAlerts.utils';

const investigation = (...serviceNames: string[]): Investigation => ({
  ...INVESTIGATION,
  alertRuleUids: ['u1'],
  serviceNames,
});

const alert: AlertSubject = { ruleUid: 'u1', name: 'Slow', state: 'Alerting' };

describe('findSighting', () => {
  it.each<[string, Partial<AlertSubject>, Investigation, boolean | undefined]>([
    ['its service', { serviceName: 'db1' }, investigation('db1'), false],
    ['another service', { serviceName: 'db1' }, investigation('db2'), true],
    ['no known service', { serviceName: 'db1' }, investigation(), false],
    ['any service, for an alert without one', {}, investigation('db2'), false],
    ['another rule', { ruleUid: 'u2' }, investigation('db1'), undefined],
    [
      'a rule, for one without a UID',
      { ruleUid: undefined },
      investigation(),
      undefined,
    ],
  ])('tells an investigation of %s', (_name, fields, saved, isElsewhere) => {
    expect(findSighting({ ...alert, ...fields }, [saved])?.isElsewhere).toBe(
      isElsewhere
    );
  });
});
