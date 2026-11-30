import { GRAFANA_SUB_PATH, PMM_BASE_PATH, PMM_LOGOUT_URL } from 'lib/constants';

const DASHBOARD_PATH = /^\/graph\/d\/([^/]+)/;
const QAN_UID = 'pmm-qan';

export interface UiView {
  path: string;
  title: string;
  page: 'qan' | 'dashboard' | 'pmm';
  dashboard_uid?: string;
  time_range?: { from: string; to: string };
  variables: Record<string, string[]>;
  qan?: {
    selected_queryid?: string;
    details_tab?: string;
    group_by?: string;
    order_by?: string;
  };
}

// Describes the view from the router location, which mirrors the Grafana iframe's URL.
export const describeView = (
  pathname: string,
  search: string,
  title: string
): UiView => {
  const params = new URLSearchParams(search);
  const dashboardUid = DASHBOARD_PATH.exec(pathname)?.[1];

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
    page: dashboardUid === QAN_UID ? 'qan' : dashboardUid ? 'dashboard' : 'pmm',
    dashboard_uid: dashboardUid,
    time_range: from && to ? { from, to } : undefined,
    variables,
  };

  if (view.page === 'qan') {
    view.qan = {
      selected_queryid:
        params.get('query_selected') === 'true'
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
  queryid: string;
  from: string;
  to: string;
  serviceName?: string;
  detailsTab?: string;
}

// The QAN path with one query selected, built as pmm-managed's MCP links build it.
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
  params.set('filter_by', queryid);
  params.set('query_selected', 'true');
  if (detailsTab) {
    params.set('details_tab', detailsTab);
  }
  return `${GRAFANA_SUB_PATH}/d/${QAN_UID}/pmm-query-analytics?${params.toString()}`;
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

  if (path === PMM_LOGOUT_URL || path.startsWith(`${PMM_LOGOUT_URL}/`)) {
    return null;
  }

  return path + url.search + url.hash;
};

export const isGrafanaPath = (pathname: string) =>
  pathname === GRAFANA_SUB_PATH || pathname.startsWith(`${GRAFANA_SUB_PATH}/`);
