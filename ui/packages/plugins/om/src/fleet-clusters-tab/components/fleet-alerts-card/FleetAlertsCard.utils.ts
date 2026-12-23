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
  ALERT_SEVERITIES,
  type AlertSeverity,
  alertSeverity,
} from '../../../alertSeverity';
import type {
  OmAlertRule,
  OmAlertRuleGroup,
  OmClusterRow,
  OmFiringAlert,
  OmService,
} from '../../../types';
import { Messages } from '../../FleetClustersTab.messages';

const { alertsCard } = Messages;

const HOUR_MS = 60 * 60 * 1000;

/** A label condition a rule puts on the series it alerts on. */
interface LabelFilter {
  label: string;
  regex: string;
  negate: boolean;
}

export interface FiringSummary {
  firing: number;
  clusters: number;
  fromTemplates: number;
  custom: number;
  lastHour: number;
  bySeverity: Record<AlertSeverity, number>;
}

export interface RulesSummary {
  rules: number;
  clusters: number;
  fromTemplates: number;
  custom: number;
}

/** Rules made from a Percona template carry this label; custom rules don't. */
const isFromTemplate = (labels?: Record<string, string>) =>
  labels?.percona_alerting === '1';

/** Each om member's cluster id, by service id and by service name. */
const clusterIndex = (rows: OmClusterRow[]) => {
  const byId = new Map<string, string>();
  const byName = new Map<string, string>();
  for (const row of rows) {
    for (const service of row.services) {
      if (service.service_id) {
        byId.set(service.service_id, row.id);
      }
      byName.set(service.service_name, row.id);
    }
  }
  return (labels: Record<string, string>) =>
    (labels.service_id && byId.get(labels.service_id)) ||
    (labels.service_name && byName.get(labels.service_name)) ||
    undefined;
};

/** The firing alerts on om members, and the clusters they're on. */
export const summarizeFiring = (
  alerts: OmFiringAlert[],
  rows: OmClusterRow[],
  now: number
): FiringSummary => {
  const clusterOf = clusterIndex(rows);
  const matched = alerts.filter((alert) => clusterOf(alert.labels));
  const fromTemplates = matched.filter((a) => isFromTemplate(a.labels)).length;
  return {
    firing: matched.length,
    clusters: new Set(matched.map((alert) => clusterOf(alert.labels))).size,
    fromTemplates,
    custom: matched.length - fromTemplates,
    lastHour: matched.filter(
      (alert) => now - Date.parse(alert.startsAt) < HOUR_MS
    ).length,
    bySeverity: Object.fromEntries(
      ALERT_SEVERITIES.map((severity) => [
        severity,
        matched.filter(
          (alert) => alertSeverity(alert.labels.severity) === severity
        ).length,
      ])
    ) as Record<AlertSeverity, number>,
  };
};

/** A PromQL string literal's value, or undefined for anything else. */
const unquote = (text: string): string | undefined => {
  if (!text.startsWith('"')) {
    return undefined;
  }
  try {
    return JSON.parse(text) as string;
  } catch {
    return undefined;
  }
};

/** The top-level arguments of the call whose `(` ends just before `start`. */
const callArguments = (text: string, start: number): string[] => {
  const args: string[] = [];
  let depth = 0;
  let quoted = false;
  let from = start;
  for (let i = start; i < text.length; i++) {
    const char = text[i];
    if (quoted) {
      if (char === '\\') {
        i++;
      } else if (char === '"') {
        quoted = false;
      }
    } else if (char === '"') {
      quoted = true;
    } else if ('({['.includes(char)) {
      depth++;
    } else if (')}]'.includes(char)) {
      if (depth === 0) {
        args.push(text.slice(from, i).trim());
        return args;
      }
      depth--;
    } else if (char === ',' && depth === 0) {
      args.push(text.slice(from, i).trim());
      from = i + 1;
    }
  }
  return [];
};

const SELECTOR_MATCHER =
  /\b([a-zA-Z_]\w*)\s*(=~|!~|!=|=)\s*("(?:[^"\\]|\\.)*")/g;

/**
 * The label filters in a rule's query: PMM's rule filters, which wrap the
 * expression in `label_match` / `label_mismatch`, and hand-written selectors.
 */
export const ruleFilters = (query: string): LabelFilter[] => {
  // The query text may carry the expression JSON-escaped.
  const text = query.replace(/\\"/g, '"');
  const filters: LabelFilter[] = [];
  for (const call of text.matchAll(/\blabel_(match|mismatch)\(/g)) {
    const args = callArguments(text, (call.index ?? 0) + call[0].length);
    const label = unquote(args[1] ?? '');
    const regex = unquote(args[2] ?? '');
    if (args.length === 3 && label !== undefined && regex !== undefined) {
      filters.push({ label, regex, negate: call[1] === 'mismatch' });
    }
  }
  for (const [, label, op, literal] of text.matchAll(SELECTOR_MATCHER)) {
    const value = unquote(literal);
    if (value === undefined || label === '__name__') {
      continue;
    }
    const isRegex = op.endsWith('~');
    filters.push({
      label,
      regex: isRegex ? value : value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'),
      negate: op.startsWith('!'),
    });
  }
  return filters;
};

/** A member's value for each series label om knows. */
const memberLabels = (
  row: OmClusterRow,
  service: OmService
): Record<string, string> => ({
  service_name: service.service_name,
  service_id: service.service_id ?? '',
  replication_set: service.replication_set ?? '',
  node_name: service.host ?? '',
  cluster: row.cluster_name ?? '',
  environment: row.env_name ?? '',
});

/** Whether a member's series pass a filter. A label om doesn't know passes. */
const passes = (labels: Record<string, string>, filter: LabelFilter) => {
  if (!(filter.label in labels)) {
    return true;
  }
  try {
    const matches = new RegExp(`^(?:${filter.regex})$`).test(
      labels[filter.label]
    );
    return matches !== filter.negate;
  } catch {
    return true;
  }
};

const isMongoRule = (rule: OmAlertRule) =>
  rule.type !== 'recording' &&
  (rule.labels?.template_name?.startsWith('pmm_mongodb_') ||
    /\bmongodb_/.test(rule.query ?? ''));

/** The clusters a rule watches: those with a member its filters admit. */
const watchedClusters = (rule: OmAlertRule, rows: OmClusterRow[]) => {
  if (!isMongoRule(rule)) {
    return [];
  }
  const filters = ruleFilters(rule.query ?? '');
  return rows
    .filter((row) =>
      row.services.some((service) => {
        const labels = memberLabels(row, service);
        return filters.every((filter) => passes(labels, filter));
      })
    )
    .map((row) => row.id);
};

/** The MongoDB rules that watch an om cluster, and the clusters they watch. */
export const summarizeRules = (
  groups: OmAlertRuleGroup[],
  rows: OmClusterRow[]
): RulesSummary => {
  const watched = new Set<string>();
  let rules = 0;
  let fromTemplates = 0;
  for (const rule of groups.flatMap((group) => group.rules)) {
    const clusters = watchedClusters(rule, rows);
    if (clusters.length === 0) {
      continue;
    }
    rules++;
    if (isFromTemplate(rule.labels)) {
      fromTemplates++;
    }
    clusters.forEach((id) => watched.add(id));
  }
  return {
    rules,
    clusters: watched.size,
    fromTemplates,
    custom: rules - fromTemplates,
  };
};

/** "5 from Percona templates · 1 custom", leaving out a zero. */
export const ruleKinds = (fromTemplates: number, custom: number) =>
  [
    fromTemplates > 0 && alertsCard.fromTemplates(fromTemplates),
    custom > 0 && alertsCard.custom(custom),
  ]
    .filter(Boolean)
    .join(' · ');
