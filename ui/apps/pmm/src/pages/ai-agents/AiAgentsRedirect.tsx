import {
  AI_DASHBOARD_UIDS,
  aiDashboardUrl,
  GRAFANA_SUB_PATH,
  PMM_AI_APPROVALS_PATH,
  PMM_AI_AUDIT_PATH,
  PMM_AI_CONTENT_SETTINGS_PATH,
  PMM_AI_ROLES_PATH,
  PMM_AI_SETTINGS_PATH,
  PMM_INVENTORY_AI_AGENTS_PATH,
} from 'lib/constants';
import type { FC } from 'react';
import { Navigate, useLocation, useParams } from 'react-router-dom';

// Old AI agents URLs, mapped to the pages and dashboards that replaced them.
const OLD_TABS: Record<string, string> = {
  overview: aiDashboardUrl(AI_DASHBOARD_UIDS.overview),
  usage: aiDashboardUrl(AI_DASHBOARD_UIDS.coding),
  approvals: PMM_AI_APPROVALS_PATH,
  evals: aiDashboardUrl(AI_DASHBOARD_UIDS.sql),
  // Root cause is a tab of each agent's page now, so the old page opens the agents.
  rca: PMM_INVENTORY_AI_AGENTS_PATH,
  audit: PMM_AI_AUDIT_PATH,
  gateway: `${PMM_AI_SETTINGS_PATH}#gateway`,
};

// The tabs of the old Data access page.
const DATA_TABS: Record<string, string> = {
  actions: `${PMM_AI_AUDIT_PATH}?type=data`,
  approvals: PMM_AI_APPROVALS_PATH,
  roles: PMM_AI_ROLES_PATH,
  quality: aiDashboardUrl(AI_DASHBOARD_UIDS.sql),
  rca: PMM_INVENTORY_AI_AGENTS_PATH,
};

// The tabs of the old AI settings page, now sections of Settings.
const SETTINGS_TABS: Record<string, string> = {
  gateway: `${PMM_AI_SETTINGS_PATH}#gateway`,
  content: `${PMM_AI_CONTENT_SETTINGS_PATH}#content`,
  alerts: `${PMM_AI_SETTINGS_PATH}#alerts`,
  identity: `${PMM_AI_SETTINGS_PATH}#identity`,
  database: `${PMM_AI_SETTINGS_PATH}#database`,
};

export const aiAgentsRedirectTarget = (tab?: string) =>
  (tab && OLD_TABS[tab]) || aiDashboardUrl(AI_DASHBOARD_UIDS.overview);

export const aiDataRedirectTarget = (tab?: string) =>
  (tab && DATA_TABS[tab]) || DATA_TABS.actions;

export const aiSettingsRedirectTarget = (tab?: string) =>
  (tab && SETTINGS_TABS[tab]) || PMM_AI_SETTINGS_PATH;

// The old pages' query (range, filters) means nothing to a dashboard or a page with its own.
const go = (target: string, search: string) =>
  target.startsWith(GRAFANA_SUB_PATH) || target.includes('?') || !search
    ? target
    : target.replace(/(#.*)?$/, `${search}$1`);

export const AiAgentsRedirect: FC = () => {
  const { tab } = useParams<{ tab?: string }>();
  const { search } = useLocation();
  return <Navigate to={go(aiAgentsRedirectTarget(tab), search)} replace />;
};

export const AiDataRedirect: FC = () => {
  const { tab } = useParams<{ tab?: string }>();
  const { search } = useLocation();
  return <Navigate to={go(aiDataRedirectTarget(tab), search)} replace />;
};

export const AiSettingsRedirect: FC = () => {
  const { tab } = useParams<{ tab?: string }>();
  return <Navigate to={aiSettingsRedirectTarget(tab)} replace />;
};

export const AiAgentsListRedirect: FC = () => {
  const { search } = useLocation();
  return <Navigate to={`${PMM_INVENTORY_AI_AGENTS_PATH}${search}`} replace />;
};
