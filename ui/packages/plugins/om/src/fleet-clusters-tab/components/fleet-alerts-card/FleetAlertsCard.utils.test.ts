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
import type {
  OmAlertRule,
  OmClusterRow,
  OmFiringAlert,
  OmService,
} from '../../../types';
import {
  ruleFilters,
  summarizeFiring,
  summarizeRules,
} from './FleetAlertsCard.utils';

const NOW = Date.parse('2026-12-01T12:00:00Z');

const member = (service_name: string, service_id: string) =>
  ({ service_name, service_id, host: `${service_name}-node` }) as OmService;

const row = (
  id: string,
  env_name: string,
  ...services: OmService[]
): OmClusterRow =>
  ({ id, env_name, cluster_name: id, services }) as OmClusterRow;

const ROWS = [
  row('rs-prod', 'prod', member('prod-1', 'id-p1'), member('prod-2', 'id-p2')),
  row('rs-dev', 'dev', member('dev-1', 'id-d1')),
];

const alert = (
  labels: Record<string, string>,
  startsAt = '2026-12-01T09:00:00Z'
): OmFiringAlert => ({
  fingerprint: `${labels.alertname}-${startsAt}`,
  labels,
  startsAt,
});

const TEMPLATE = { percona_alerting: '1', template_name: 'pmm_mongodb_down' };

const rule = (query: string, labels: Record<string, string> = TEMPLATE) =>
  ({ name: 'rule', query, labels }) as OmAlertRule;

const rulesOf = (...rules: OmAlertRule[]) => [{ rules }];

describe('summarizeFiring', () => {
  it('counts alerts matched by service id or name, and their clusters', () => {
    expect(
      summarizeFiring(
        [
          alert({ ...TEMPLATE, service_id: 'id-p1' }),
          alert({ ...TEMPLATE, service_name: 'prod-2' }),
          alert({ service_name: 'dev-1' }),
        ],
        ROWS,
        NOW
      )
    ).toEqual({
      firing: 3,
      clusters: 2,
      fromTemplates: 2,
      custom: 1,
      lastHour: 0,
      bySeverity: { critical: 0, warning: 0, info: 3 },
    });
  });

  it('splits the alerts by severity, with error as critical and no label as info', () => {
    expect(
      summarizeFiring(
        [
          alert({ service_id: 'id-p1', severity: 'critical' }),
          alert({ service_id: 'id-p2', severity: 'error' }),
          alert({ service_id: 'id-d1', severity: 'warning' }),
          alert({ service_name: 'dev-1' }),
        ],
        ROWS,
        NOW
      ).bySeverity
    ).toEqual({ critical: 2, warning: 1, info: 1 });
  });

  it('leaves out an alert on no om member', () => {
    expect(
      summarizeFiring(
        [alert({ service_name: 'mysql-1' }), alert({ alertname: 'VM down' })],
        ROWS,
        NOW
      ).firing
    ).toBe(0);
  });

  it('counts alerts that started in the last hour', () => {
    expect(
      summarizeFiring(
        [
          alert({ service_id: 'id-p1' }, '2026-12-01T11:30:00Z'),
          alert({ service_id: 'id-p2' }, '2026-12-01T10:59:00Z'),
        ],
        ROWS,
        NOW
      ).lastHour
    ).toBe(1);
  });
});

describe('ruleFilters', () => {
  it("reads PMM's filter wrappers, outermost last, and selectors", () => {
    expect(
      ruleFilters(
        'label_mismatch(label_match(max by (service_name) (mongodb_up{cluster=~"rs.*"}) == 0, "environment", "(prod)|"), "service_name", "prod-2")'
      )
    ).toEqual([
      { label: 'service_name', regex: 'prod-2', negate: true },
      { label: 'environment', regex: '(prod)|', negate: false },
      { label: 'cluster', regex: 'rs.*', negate: false },
    ]);
  });
});

describe('summarizeRules', () => {
  it('reads no MongoDB rules when every rule is about something else', () => {
    expect(
      summarizeRules(
        rulesOf(
          rule('pg_up == 0', {
            percona_alerting: '1',
            template_name: 'pmm_postgresql_down',
          })
        ),
        ROWS
      )
    ).toEqual({ rules: 0, clusters: 0, fromTemplates: 0, custom: 0 });
  });

  it('counts a rule watching every cluster, and a custom one', () => {
    expect(
      summarizeRules(
        rulesOf(rule('mongodb_up == 0'), rule('mongodb_up == 0', {})),
        ROWS
      )
    ).toEqual({ rules: 2, clusters: 2, fromTemplates: 1, custom: 1 });
  });

  it('watches only the clusters an environment filter admits', () => {
    expect(
      summarizeRules(
        rulesOf(rule('label_match(mongodb_up == 0, "environment", "(dev)|")')),
        ROWS
      )
    ).toEqual({ rules: 1, clusters: 1, fromTemplates: 1, custom: 0 });
  });

  it('drops a cluster whose every member a mismatch filter excludes', () => {
    expect(
      summarizeRules(
        rulesOf(
          rule('label_mismatch(mongodb_up == 0, "service_name", "dev-.*")')
        ),
        ROWS
      ).clusters
    ).toBe(1);
  });

  it('reads a hand-written selector', () => {
    expect(
      summarizeRules(
        rulesOf(rule('mongodb_up{service_name=~"prod-1"} == 0', {})),
        ROWS
      ).clusters
    ).toBe(1);
  });

  it('counts a filter on a label om does not know as passing', () => {
    expect(
      summarizeRules(
        rulesOf(rule('label_match(mongodb_up == 0, "region", "(eu)|")')),
        ROWS
      ).clusters
    ).toBe(2);
  });

  it('leaves out a rule whose filters admit no om member', () => {
    expect(
      summarizeRules(
        rulesOf(
          rule('label_match(mongodb_up == 0, "environment", "(staging)|")')
        ),
        ROWS
      ).rules
    ).toBe(0);
  });
});
