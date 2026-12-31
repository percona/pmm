import type {
  AlertStateChange,
  PrometheusAlertItem,
  PrometheusAlertRuleItem,
} from 'types/alerting.types';
import {
  alertSubject,
  isActive,
  statusOf,
  type AlertSubject,
} from 'webmcp/assistant/problems/alerts.utils';
import { ALERT_RULE_UID } from 'webmcp/uiState';

const MAX_NAME_LENGTH = 255;

// What the address of the page asks for, which only picks among the alerts that PMM reads, because anyone can write one.
export interface AlertTarget {
  ruleUid: string;
  serviceName?: string;
  nodeName?: string;
}

// The link in an alert's investigate_url annotation carries these parameters.
export const parseTarget = (
  params: URLSearchParams
): AlertTarget | undefined => {
  const ruleUid = params.get('rule') ?? '';
  const serviceName = params.get('service') || undefined;
  const nodeName = params.get('node') || undefined;
  const isValid =
    ALERT_RULE_UID.test(ruleUid) &&
    [serviceName, nodeName].every(
      (name = '') => name.length <= MAX_NAME_LENGTH
    );
  return isValid ? { ruleUid, serviceName, nodeName } : undefined;
};

export const matchesTarget = (
  { labels }: PrometheusAlertItem,
  { serviceName, nodeName }: AlertTarget
) =>
  (!serviceName || labels.service_name === serviceName) &&
  (!nodeName || labels.node_name === nodeName);

const isFiring = (state: string) =>
  isActive(state) && statusOf(state) !== 'Pending';

const lastFiring = (
  changes: AlertStateChange[],
  { serviceName, nodeName }: AlertTarget
) => {
  const wanted = Object.entries({
    service_name: serviceName,
    node_name: nodeName,
  }).flatMap(([label, value]) =>
    value ? [`${label}:${value.replace(/:/g, '_')}`] : []
  );
  const end = changes.findIndex(
    ({ prevState, newState, tags }) =>
      isFiring(prevState) &&
      !isFiring(newState) &&
      wanted.every((tag) => tags?.includes(tag))
  );
  if (end === -1) {
    return undefined;
  }
  const labels = JSON.stringify(changes[end].tags);
  const start = changes
    .slice(end + 1)
    .find(
      ({ prevState, newState, tags }) =>
        !isFiring(prevState) &&
        isFiring(newState) &&
        JSON.stringify(tags) === labels
    );
  const toTime = ({ time }: AlertStateChange) => new Date(time).toISOString();
  return { since: start && toTime(start), until: toTime(changes[end]) };
};

// The alert after it stopped firing. A name of the target counts only once PMM has an alert of the rule with it.
export const endedAlert = (
  rule: PrometheusAlertRuleItem,
  target: AlertTarget,
  changes: AlertStateChange[]
): AlertSubject => {
  const known = (rule.alerts ?? []).filter((alert) =>
    matchesTarget(alert, target)
  );
  const firing = lastFiring(changes, target);
  const subject = alertSubject(rule, known.length === 1 ? known[0] : undefined);
  return {
    ...subject,
    ...((known.length > 0 || firing) && {
      serviceName: target.serviceName ?? subject.serviceName,
      nodeName: target.nodeName ?? subject.nodeName,
    }),
    ...firing,
    state: 'Normal',
  };
};
