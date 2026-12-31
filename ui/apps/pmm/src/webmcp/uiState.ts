import {
  ASSISTANT_PAGES_PATH,
  GRAFANA_SUB_PATH,
  INVESTIGATE_ALERT_PATH,
  PMM_BASE_PATH,
  PMM_LOGOUT_URL,
} from 'lib/constants';
import { RFC3339 } from './assistant/localTimes';

const DASHBOARD_PATH = /^\/graph\/d\/([^/]+)/;
const ALERT_RULE_PATH = /^\/graph\/alerting\/grafana\/([^/]+)\/view/;
const ASSISTANT_PAGE_PATH = new RegExp(`^${ASSISTANT_PAGES_PATH}/([^/]+)$`);
const QAN_UID = 'pmm-qan';
// Grafana's own rule for a UID.
export const ALERT_RULE_UID = /^[\w-]{1,40}$/;

// The rule whose page a router path opens.
export const alertRuleUidOf = (path: string) => {
  const uid = ALERT_RULE_PATH.exec(path)?.[1] ?? '';
  return ALERT_RULE_UID.test(uid) ? uid : undefined;
};

export interface UiView {
  path: string;
  title: string;
  // An assistant page is an answer of the PMM Assistant that the user keeps as a page.
  page: 'qan' | 'dashboard' | 'alert' | 'assistant_page' | 'pmm';
  dashboard_uid?: string;
  alert_rule_uid?: string;
  assistant_page_id?: string;
  // In Grafana syntax (now-6h) or RFC 3339.
  time_range?: { from: string; to: string };
  variables: Record<string, string[]>;
  qan?: {
    selected_queryid?: string;
    details_tab?: string;
    group_by?: string;
    order_by?: string;
  };
}

const pageOf = (
  dashboardUid?: string,
  alertRuleUid?: string,
  assistantPageId?: string
) => {
  if (alertRuleUid) {
    return 'alert';
  }
  if (assistantPageId) {
    return 'assistant_page';
  }
  if (!dashboardUid) {
    return 'pmm';
  }
  return dashboardUid === QAN_UID ? 'qan' : 'dashboard';
};

const UNIX_MS = /^\d{12,13}$/;

// Grafana links have Unix milliseconds, which models get wrong when they turn them into a date.
const fromGrafanaTime = (time: string) =>
  UNIX_MS.test(time) ? new Date(Number(time)).toISOString() : time;

// Grafana's links don't take an offset.
export const toGrafanaTime = (time: string) => {
  const ms = RFC3339.test(time.trim()) ? Date.parse(time) : NaN;
  return Number.isNaN(ms) ? time : String(ms);
};

// The page that a notification links to. Anyone can write such a link, so only the UID of the rule is taken from it.
const describeAlertLink = (search: string, title: string): UiView => {
  const ruleUid = new URLSearchParams(search).get('rule') ?? '';
  return {
    path: INVESTIGATE_ALERT_PATH,
    title,
    page: 'alert',
    alert_rule_uid: ALERT_RULE_UID.test(ruleUid) ? ruleUid : undefined,
    variables: {},
  };
};

// Describes the view from the router location, which mirrors the Grafana iframe's URL.
export const describeView = (
  pathname: string,
  search: string,
  title: string
): UiView => {
  if (pathname.startsWith(INVESTIGATE_ALERT_PATH)) {
    return describeAlertLink(search, title);
  }

  const params = new URLSearchParams(search);
  const dashboardUid = DASHBOARD_PATH.exec(pathname)?.[1];
  const alertRuleUid = alertRuleUidOf(pathname);
  const assistantPageId = ASSISTANT_PAGE_PATH.exec(pathname)?.[1];

  const variables: Record<string, string[]> = {};
  params.forEach((value, key) => {
    if (key.startsWith('var-')) {
      (variables[key.slice(4)] ??= []).push(value);
    }
  });

  const from = params.get('from');
  const to = params.get('to');

  const view: UiView = {
    path: pathname + search,
    title,
    page: pageOf(dashboardUid, alertRuleUid, assistantPageId),
    dashboard_uid: dashboardUid,
    alert_rule_uid: alertRuleUid,
    assistant_page_id: assistantPageId,
    time_range:
      from && to
        ? { from: fromGrafanaTime(from), to: fromGrafanaTime(to) }
        : undefined,
    variables,
  };

  if (view.page === 'qan') {
    view.qan = {
      selected_queryid:
        // The row with the totals is selected like a query.
        params.get('query_selected') === 'true' &&
        params.get('totals') !== 'true'
          ? (params.get('filter_by') ?? undefined)
          : undefined,
      details_tab: params.get('details_tab') ?? undefined,
      group_by: params.get('group_by') ?? undefined,
      order_by: params.get('order_by') ?? undefined,
    };
  }

  return view;
};

export interface QanQueryTarget {
  // Left out, QAN opens on the ranking of the service.
  queryid?: string;
  from: string;
  to: string;
  serviceName?: string;
  detailsTab?: string;
}

// A QAN path, built as pmm-managed's MCP links build it.
export const qanQueryPath = ({
  queryid,
  from,
  to,
  serviceName,
  detailsTab,
}: QanQueryTarget): string => {
  const params = new URLSearchParams({ from, to });
  if (serviceName) {
    params.set('var-service_name', serviceName);
  }
  if (queryid) {
    params.set('filter_by', queryid);
    params.set('query_selected', 'true');
  }
  if (detailsTab) {
    params.set('details_tab', detailsTab);
  }
  return `${GRAFANA_SUB_PATH}/d/${QAN_UID}/pmm-query-analytics?${params.toString()}`;
};

export interface ExploreTarget {
  datasourceUid: string;
  // MetricsQL expressions.
  exprs: string[];
  // RFC 3339.
  from: string;
  to: string;
  // Reads the values at the end of the period instead of over it.
  instant?: boolean;
}

// The path of Grafana Explore with the queries on the metrics data source.
export const explorePath = ({
  datasourceUid,
  exprs,
  from,
  to,
  instant = false,
}: ExploreTarget): string => {
  const panes = {
    a: {
      datasource: datasourceUid,
      queries: exprs.map((expr, i) => ({
        refId: String.fromCharCode(65 + i),
        datasource: { type: 'prometheus', uid: datasourceUid },
        editorMode: 'code',
        expr,
        instant,
        range: !instant,
      })),
      range: { from: String(Date.parse(from)), to: String(Date.parse(to)) },
    },
  };
  const params = new URLSearchParams({
    schemaVersion: '1',
    panes: JSON.stringify(panes),
  });
  return `${GRAFANA_SUB_PATH}/explore?${params.toString()}`;
};

// A pmm_url carries the public address, which can differ from this tab's host behind a proxy.
const PATH_BASE = 'http://pmm.invalid';

// Turns a PMM path or link (such as an MCP result's pmm_url) into a router path, or null.
// Only the path is kept, so the tab never leaves PMM.
export const toRouterPath = (target: string): string | null => {
  let url: URL;
  try {
    url = new URL(target.trim(), PATH_BASE);
  } catch {
    return null;
  }

  if (url.protocol !== 'http:' && url.protocol !== 'https:') {
    return null;
  }

  let path = url.pathname;
  if (path === PMM_BASE_PATH || path.startsWith(`${PMM_BASE_PATH}/`)) {
    path = path.slice(PMM_BASE_PATH.length) || '/';
  }

  if (
    path === PMM_LOGOUT_URL ||
    path.startsWith(`${PMM_LOGOUT_URL}/`) ||
    // A browser reads what follows as another host.
    path.startsWith('//')
  ) {
    return null;
  }

  return path + url.search + url.hash;
};

export const isGrafanaPath = (pathname: string) =>
  pathname === GRAFANA_SUB_PATH || pathname.startsWith(`${GRAFANA_SUB_PATH}/`);
