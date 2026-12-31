import { useAlertRule } from 'hooks/api/useAlertRule';
import { useMemo } from 'react';
import { useLocation } from 'react-router-dom';
import type { PrometheusAlertRuleItem } from 'types/alerting.types';
import { describeView, type UiView } from '../uiState';
import { Messages } from './Assistant.messages';
import { alertPrompt, alertSubject, isActive } from './problems/alerts.utils';

export interface Subject {
  // "Ask about this query".
  label: string;
  prompt: string;
  alertRuleUids?: string[];
}

interface PageContext {
  // The one thing that the open page is about.
  subject?: Subject;
  // Questions that fit the open page.
  starters: string[];
  // The service that the open page is filtered to.
  serviceName?: string;
}

const ALL_SERVICES = new Set(['All', '$__all', '']);

const onlyService = ({ variables: { service_name = [] } }: UiView) =>
  service_name.length === 1 && !ALL_SERVICES.has(service_name[0])
    ? service_name[0]
    : undefined;

// The question about the rule's alert that fires, or about the rule while that is not one alert.
const rulePrompt = (ruleUid: string, rule?: PrometheusAlertRuleItem | null) => {
  const active = rule?.alerts?.filter(({ state }) => isActive(state)) ?? [];
  return rule && active.length === 1
    ? alertPrompt(alertSubject(rule, active[0]))
    : Messages.investigateRule(ruleUid);
};

export const pageContextOf = (
  view: UiView,
  // The rule on the page, once it is read.
  rule?: PrometheusAlertRuleItem | null
): PageContext => {
  const serviceName = onlyService(view);
  const queryid = view.qan?.selected_queryid;
  // Query Analytics can also group by service, user and other dimensions, and select one of those.
  if (queryid && (view.qan?.group_by ?? 'queryid') === 'queryid') {
    return {
      subject: {
        label: Messages.askAbout.query,
        prompt: Messages.explainQuery(queryid, serviceName),
      },
      starters: Messages.starters.query,
      serviceName,
    };
  }
  if (view.alert_rule_uid) {
    return {
      subject: {
        label: Messages.askAbout.alert,
        prompt: rulePrompt(view.alert_rule_uid, rule),
        alertRuleUids: [view.alert_rule_uid],
      },
      starters: Messages.starters.alert,
    };
  }
  if (view.assistant_page_id) {
    return {
      subject: {
        label: Messages.askAbout.page,
        prompt: Messages.explainPage,
      },
      starters: Messages.starters.assistant_page,
    };
  }
  return { starters: Messages.starters[view.page], serviceName };
};

// What the assistant can offer to ask on the page that is open.
export const usePageContext = (): PageContext => {
  const { pathname, search } = useLocation();
  const view = useMemo(
    () => describeView(pathname, search, ''),
    [pathname, search]
  );
  const { data: rule } = useAlertRule(view.alert_rule_uid ?? '', {
    enabled: !!view.alert_rule_uid,
  });
  return useMemo(() => pageContextOf(view, rule), [view, rule]);
};
