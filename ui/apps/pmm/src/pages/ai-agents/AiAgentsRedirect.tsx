import {
  AI_DASHBOARD_UIDS,
  aiDashboardUrl,
  GRAFANA_SUB_PATH,
  PMM_AI_AUDIT_PATH,
  PMM_AI_DATA_PATH,
  PMM_AI_SETTINGS_PATH,
} from 'lib/constants';
import type { FC } from 'react';
import { Navigate, useLocation, useParams } from 'react-router-dom';

// Old AI agents URLs, mapped to the pages and dashboards that replaced them.
const OLD_TABS: Record<string, string> = {
  overview: aiDashboardUrl(AI_DASHBOARD_UIDS.overview),
  usage: aiDashboardUrl(AI_DASHBOARD_UIDS.coding),
  approvals: `${PMM_AI_DATA_PATH}/approvals`,
  evals: `${PMM_AI_DATA_PATH}/quality`,
  rca: `${PMM_AI_DATA_PATH}/rca`,
  audit: PMM_AI_AUDIT_PATH,
  gateway: `${PMM_AI_SETTINGS_PATH}/gateway`,
};

export const aiAgentsRedirectTarget = (tab?: string) =>
  (tab && OLD_TABS[tab]) || aiDashboardUrl(AI_DASHBOARD_UIDS.overview);

export const AiAgentsRedirect: FC = () => {
  const { tab } = useParams<{ tab?: string }>();
  const { search } = useLocation();
  const target = aiAgentsRedirectTarget(tab);
  // The old pages' query (range, filters) means nothing to a dashboard.
  const keepSearch = !target.startsWith(GRAFANA_SUB_PATH);
  return <Navigate to={keepSearch ? `${target}${search}` : target} replace />;
};

export const AiSettingsRedirect: FC = () => {
  const { tab } = useParams<{ tab?: string }>();
  const { search } = useLocation();
  return (
    <Navigate
      to={`${PMM_AI_SETTINGS_PATH}${tab ? `/${tab}` : ''}${search}`}
      replace
    />
  );
};
