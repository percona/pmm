import {
  getSeverityBand,
  SEVERITY_BAND_ORDER,
} from 'pages/alerting/status/alert-severity';
import {
  buildSilenceMap,
  flattenAlertRules,
} from 'pages/alerting/status/AlertsPage.utils';
import type {
  AlertmanagerAlert,
  PrometheusAlertRulesResponse,
} from 'types/alerting.types';
import type { Investigation } from 'types/assistant.types';
import {
  alertSubject,
  statusOf,
  type AlertSubject,
} from 'webmcp/assistant/problems/alerts.utils';

export interface FiringAlert {
  id: string;
  subject: AlertSubject;
}

const severityRank = ({ subject: { severity } }: FiringAlert) => {
  const band = getSeverityBand(severity);
  return band ? SEVERITY_BAND_ORDER.indexOf(band) : SEVERITY_BAND_ORDER.length;
};

const startOf = ({ subject: { since } }: FiringAlert) =>
  since ? Date.parse(since) : 0;

// The alerts that fire and are not silenced: the most severe first, then the newest.
export const firingAlerts = (
  rules?: PrometheusAlertRulesResponse,
  silencedAlerts?: AlertmanagerAlert[]
): FiringAlert[] =>
  flattenAlertRules(rules, buildSilenceMap(silencedAlerts))
    .flatMap(({ id, rule, rawAlert, silenced }) =>
      rule && !silenced ? [{ id, subject: alertSubject(rule, rawAlert) }] : []
    )
    .filter(({ subject: { state } }) =>
      ['Alerting', 'Recovering'].includes(statusOf(state))
    )
    .sort(
      (a, b) => severityRank(a) - severityRank(b) || startOf(b) - startOf(a)
    );

export interface Sighting {
  investigation: Investigation;
  // The rule had an alert on another service, not on that of this alert.
  isElsewhere: boolean;
}

// The first investigation about the alert's rule and service, or else about its rule.
export const findSighting = (
  { ruleUid, serviceName }: AlertSubject,
  investigations: Investigation[]
): Sighting | undefined => {
  const ofRule = investigations.filter(
    ({ alertRuleUids }) => ruleUid && alertRuleUids.includes(ruleUid)
  );
  const ofService = ofRule.find(
    ({ serviceNames }) => !serviceName || serviceNames.includes(serviceName)
  );
  const investigation = ofService ?? ofRule[0];
  return (
    investigation && {
      investigation,
      // One without services doesn't tell where it was.
      isElsewhere: !ofService && investigation.serviceNames.length > 0,
    }
  );
};
