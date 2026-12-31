import {
  AlertEvalResponse,
  AlertmanagerAlert,
  AlertmanagerSilence,
  AlertStateChange,
  GrafanaAlertQuery,
  GrafanaRulerRuleDTO,
  BatchUpdateThresholdsResponse,
  ListThresholdsResponse,
  PrometheusAlertRulesResponse,
  ThresholdScope,
  ThresholdUpdate,
} from 'types/alerting.types';
import { api, grafanaApi } from './api';

export const getPrometheusAlertRules = async () => {
  const response = await grafanaApi.get<PrometheusAlertRulesResponse>(
    '/prometheus/grafana/api/v1/rules'
  );
  return response.data;
};

// One rule with its alerts, or null without one that the user can read.
export const getAlertRule = async (uid: string, signal?: AbortSignal) => {
  const response = await grafanaApi.get<PrometheusAlertRulesResponse>(
    '/prometheus/grafana/api/v1/rules',
    { params: { rule_uid: uid }, signal }
  );
  return (
    response.data.data.groups
      .flatMap(({ rules }) => rules)
      .find((rule) => rule.uid === uid) ?? null
  );
};

// The last state changes of a rule's alerts, newest first.
export const getAlertStateChanges = async (
  ruleUid: string,
  signal?: AbortSignal
) => {
  const response = await grafanaApi.get<AlertStateChange[]>('/annotations', {
    params: { alertUID: ruleUid, limit: 100 },
    signal,
  });
  return response.data;
};

// Fetch only the suppressed (silenced) alerts from Grafana's internal
// Alertmanager. Each carries `status.silencedBy`, which we correlate onto the
// rules-API rows by labels to flag them as silenced.
export const getAlertmanagerAlerts = async () => {
  const response = await grafanaApi.get<AlertmanagerAlert[]>(
    '/alertmanager/grafana/api/v2/alerts',
    {
      params: {
        silenced: true,
        active: false,
        inhibited: false,
        unprocessed: false,
      },
    }
  );
  return response.data;
};

// Fetch the configured silences; joined to an alert's `silencedBy` ids to derive
// how long the alert has been silenced.
export const getAlertmanagerSilences = async () => {
  const response = await grafanaApi.get<AlertmanagerSilence[]>(
    '/alertmanager/grafana/api/v2/silences'
  );
  return response.data;
};

export const evalAlertQueries = async (data: GrafanaAlertQuery[]) => {
  const response = await grafanaApi.post<AlertEvalResponse>('/v1/eval', {
    data,
  });
  return response.data;
};

export const getRulerRule = async (uid: string) => {
  const res = await grafanaApi.get<GrafanaRulerRuleDTO>(
    `/ruler/grafana/api/v1/rule/${uid}`
  );
  return res.data;
};

export const getThresholds = async (
  scope: ThresholdScope,
  target: string,
  ruleId?: string
) => {
  const res = await api.get<ListThresholdsResponse>('alerting/thresholds', {
    params: { scope, target, ruleId },
  });
  return res.data;
};

export const batchUpdateThresholds = async (updates: ThresholdUpdate[]) => {
  const res = await api.post<BatchUpdateThresholdsResponse>(
    'alerting/thresholds:batchUpdate',
    { updates }
  );
  return res.data;
};
