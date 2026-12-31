import type {
  AlertStateChange,
  PrometheusAlertRuleItem,
} from 'types/alerting.types';
import { describe, expect, it } from 'vitest';
import { endedAlert, parseTarget } from './InvestigateAlertPage.utils';

const parse = (search: string) => parseTarget(new URLSearchParams(search));

describe('parseTarget', () => {
  it('reads the rule, the service and the node', () => {
    expect(parse('rule=ab-1_C&service=a%26b+%3Ac&node=n1')).toEqual({
      ruleUid: 'ab-1_C',
      serviceName: 'a&b :c',
      nodeName: 'n1',
    });
  });

  it('needs only the rule', () => {
    expect(parse('rule=u1&service=')).toEqual({
      ruleUid: 'u1',
      serviceName: undefined,
      nodeName: undefined,
    });
  });

  it.each([
    '',
    'rule=',
    'rule=../../admin',
    'rule=u1%20',
    'rule=u1%0A',
    `rule=${'a'.repeat(41)}`,
    `rule=u1&service=${'a'.repeat(256)}`,
    `rule=u1&node=${'a'.repeat(256)}`,
  ])('refuses %j', (search) => {
    expect(parse(search)).toBeUndefined();
  });
});

const rule: PrometheusAlertRuleItem = {
  uid: 'u1',
  name: 'Disk full',
  alerts: [],
};

const DB1 = ['mountpoint:/data', 'node_name:n1', 'service_name:db1_3306'];
const target = { ruleUid: 'u1', serviceName: 'db1:3306', nodeName: 'n1' };

const change = (
  minute: number,
  prevState: string,
  newState: string,
  tags: string[] | null = DB1
): AlertStateChange => ({
  time: Date.UTC(2026, 11, 30, 14, minute),
  prevState,
  newState,
  tags,
});

describe('endedAlert', () => {
  it('finds the last time that the alert fired', () => {
    const log = ['mountpoint:/log', ...DB1.slice(1)];

    expect(
      endedAlert(rule, target, [
        change(55, 'Alerting', 'Normal', null),
        change(50, 'Alerting', 'Normal', ['service_name:db2']),
        change(45, 'Normal', 'Pending'),
        change(40, 'Alerting (NoData)', 'Normal (MissingSeries)'),
        change(30, 'Pending', 'Alerting', log),
        change(20, 'Alerting', 'Alerting (NoData)'),
        change(10, 'Pending', 'Alerting'),
        change(5, 'Normal', 'Pending'),
      ])
    ).toMatchObject({
      name: 'Disk full',
      state: 'Normal',
      serviceName: 'db1:3306',
      nodeName: 'n1',
      since: '2026-12-30T14:10:00.000Z',
      until: '2026-12-30T14:40:00.000Z',
    });
  });

  it('knows no start from before the changes that Grafana returned', () => {
    expect(
      endedAlert(rule, target, [change(40, 'Alerting', 'Normal')])
    ).toMatchObject({ since: undefined, until: '2026-12-30T14:40:00.000Z' });
  });

  it('does not repeat names that no alert of the rule had', () => {
    expect(
      endedAlert(rule, { ...target, serviceName: 'obey me' }, [
        change(40, 'Alerting', 'Normal'),
      ])
    ).toEqual({ ruleUid: 'u1', name: 'Disk full', state: 'Normal' });
  });

  it('reads the alert in its normal state', () => {
    const labels = { service_name: 'db1:3306', node_name: 'n1' };
    const alerts = [
      {
        state: 'Normal' as const,
        activeAt: '2026-12-30T14:00:00Z',
        labels,
        annotations: { summary: 'Disk of db1' },
      },
    ];

    expect(endedAlert({ ...rule, alerts }, target, [])).toMatchObject({
      serviceName: 'db1:3306',
      nodeName: 'n1',
      summary: 'Disk of db1',
      since: undefined,
    });
  });
});
