import type {
  AlertStatus,
  PrometheusAlertItem,
  PrometheusAlertRuleItem,
} from 'types/alerting.types';
import { formatDurationSeconds } from 'utils/duration.utils';
import { describePlace, quote } from './prompts.utils';

// What Grafana puts into a label whose template found no value.
const NO_VALUE = '[no value]';

// An alert to ask about.
export interface AlertSubject {
  name: string;
  // Grafana's state, which can carry a reason: "Alerting", "Alerting (NoData)", "Pending", "Normal".
  state: string;
  severity?: string;
  summary?: string;
  description?: string;
  serviceName?: string;
  nodeName?: string;
  // When its state began; for an alert that ended, when it fired last. RFC 3339.
  since?: string;
  until?: string;
  // How long its condition has to be true before it fires.
  pendingSeconds?: number;
}

const VERBS: Partial<Record<AlertStatus, string>> = {
  Alerting: 'firing',
  Pending: 'pending',
  Recovering: 'recovering',
};

// The state without its reason.
export const statusOf = (state: string) => state.split(' ')[0] as AlertStatus;

export const isActive = (state?: string) =>
  !!state && statusOf(state) !== 'Normal';

const labelOf = (labels: Record<string, string> | undefined, name: string) =>
  labels?.[name] === NO_VALUE ? undefined : labels?.[name] || undefined;

// A rule's own annotations are templates, which only an alert fills in.
const annotationOf = (
  annotations: Record<string, string> | undefined,
  name: string
) => annotations?.[name]?.replace(/\{\{.*?\}\}/gs, '…').trim() || undefined;

// An alert of the rule; without one, what the rule itself tells.
export const alertSubject = (
  rule: PrometheusAlertRuleItem,
  alert?: PrometheusAlertItem
): AlertSubject => {
  const annotations = alert?.annotations ?? rule.annotations;
  const state = alert?.state ?? 'Normal';
  return {
    name: rule.name,
    state,
    severity: labelOf(alert?.labels ?? rule.labels, 'severity'),
    summary: annotationOf(annotations, 'summary'),
    description: annotationOf(annotations, 'description'),
    serviceName: labelOf(alert?.labels, 'service_name'),
    nodeName: labelOf(alert?.labels, 'node_name'),
    since: isActive(state) ? alert?.activeAt : undefined,
    pendingSeconds: rule.duration,
  };
};

const utc = (time: string) =>
  new Date(time).toISOString().replace(/\.\d+Z$/, 'Z');

const describeState = ({ state, since, until }: AlertSubject) => {
  if (!isActive(state)) {
    if (!until) {
      return "It is not firing now, and PMM doesn't know when it last fired: look at the last 24 hours.";
    }
    return since
      ? `It is not firing now. It last fired from ${utc(since)} until ${utc(until)}.`
      : `It is not firing now. It last fired until ${utc(until)}.`;
  }
  const verb = VERBS[statusOf(state)] ?? 'firing';
  return [
    since ? `It has been ${verb} since ${utc(since)}.` : `It is ${verb} now.`,
    !(state in VERBS) && `Its state in Grafana is ${quote(state)}.`,
  ]
    .filter(Boolean)
    .join(' ');
};

// The question that every button to investigate an alert sends.
export const alertPrompt = (alert: AlertSubject) => {
  const { name, summary, state, pendingSeconds } = alert;
  return [
    `Investigate the alert ${quote(name)}${describePlace(alert)}.`,
    summary && summary !== name && `Its summary is ${quote(summary)}.`,
    describeState(alert),
    pendingSeconds &&
      `Its condition has to be true for ${formatDurationSeconds(pendingSeconds)} before it fires.`,
    isActive(state)
      ? 'Tell me what fires and since when, its likely cause and the fix.'
      : 'Tell me what happened, its likely cause and how to keep it from happening again.',
    'Back the cause with data from before and after it started: health signals, metrics and, for a database, its top queries.',
  ]
    .filter(Boolean)
    .join(' ');
};
