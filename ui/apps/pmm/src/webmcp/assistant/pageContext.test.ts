import type {
  AlertStatus,
  PrometheusAlertRuleItem,
} from 'types/alerting.types';
import { describe, expect, it } from 'vitest';
import { describeView } from '../uiState';
import { Messages } from './Assistant.messages';
import { pageContextOf } from './pageContext';
import { alertPrompt, alertSubject } from './problems/alerts.utils';

const QAN = '/graph/d/pmm-qan/pmm-query-analytics';

const RULE_PAGE = '/graph/alerting/grafana/u1/view';

const ruleWith = (...states: AlertStatus[]): PrometheusAlertRuleItem => ({
  uid: 'u1',
  name: 'MySQL down',
  alerts: states.map((state, i) => ({
    state,
    labels: { service_name: `db${i}` },
    annotations: {},
  })),
});

const at = (
  pathname: string,
  search = '',
  rule?: PrometheusAlertRuleItem | null
) => pageContextOf(describeView(pathname, search, ''), rule);

describe('pageContextOf', () => {
  it('asks about the query selected in Query Analytics', () => {
    expect(
      at(QAN, '?var-service_name=db1&filter_by=-39&query_selected=true')
    ).toEqual({
      subject: {
        label: 'Ask about this query',
        prompt:
          'Explain the query -39 on db1: what it does, why it is slow and how to fix it.',
      },
      starters: Messages.starters.query,
      serviceName: 'db1',
    });
  });

  it.each([
    '?',
    '?var-service_name=All&',
    '?var-service_name=a&var-service_name=b&',
  ])('names no service when %s keeps several', (search) => {
    expect(
      at(QAN, `${search}filter_by=-39&query_selected=true`).subject?.prompt
    ).toBe(
      'Explain the query -39 selected in Query Analytics: what it does, why it is slow and how to fix it.'
    );
  });

  it.each([
    ['no row is selected', ''],
    [
      'the row is no query',
      '&filter_by=db1&query_selected=true&group_by=service_name',
    ],
    [
      'the row is the total',
      '&filter_by=TOTAL&query_selected=true&totals=true',
    ],
  ])('asks about nothing in Query Analytics when %s', (_name, search) => {
    expect(at(QAN, `?var-service_name=db1${search}`)).toEqual({
      starters: Messages.starters.qan,
      serviceName: 'db1',
    });
  });

  it.each([
    ['is not read yet', undefined],
    ['can not be read', null],
    ['has no alert that fires', ruleWith('Normal')],
    ['has several alerts that fire', ruleWith('Alerting', 'Pending')],
  ])('asks about the rule on its page when it %s', (_name, rule) => {
    expect(at(RULE_PAGE, '', rule)).toEqual({
      subject: {
        label: 'Investigate this alert',
        prompt:
          'Investigate the alert rule on this page (UID u1): which of its alerts fire and since when, their likely cause with data from before and after they started, and the fix.',
        alertRuleUids: ['u1'],
      },
      starters: Messages.starters.alert,
    });
  });

  it('asks about the one alert that fires as the page of the alert does', () => {
    const rule = ruleWith('Normal', 'Alerting');

    expect(at(RULE_PAGE, '', rule).subject).toEqual({
      label: 'Investigate this alert',
      prompt: alertPrompt(alertSubject(rule, rule.alerts[1])),
      alertRuleUids: ['u1'],
    });
  });

  it('asks about a page of the assistant', () => {
    expect(at('/assistant/pages/p1')).toEqual({
      subject: {
        label: 'Ask about this page',
        prompt:
          'What does this page show now, and does anything on it need attention?',
      },
      starters: Messages.starters.assistant_page,
    });
  });

  it.each([
    ['/graph/d/mysql-instance-summary/x', Messages.starters.dashboard],
    ['/graph/alerting/list', Messages.starters.pmm],
    ['/inventory/services', Messages.starters.pmm],
  ])('has starters and no subject on %s', (pathname, starters) => {
    expect(at(pathname)).toEqual({ starters });
  });
});
