import {
  PMM_AI_AUDIT_PATH,
  PMM_AI_DATA_PATH,
  PMM_AI_OVERVIEW_PATH,
  PMM_AI_SETTINGS_PATH,
} from 'lib/constants';
import type { FC } from 'react';
import { Navigate, useLocation, useParams } from 'react-router-dom';

// The tabs of the old single AI agents page, mapped to the pages that replaced them.
const OLD_TABS: Record<string, string> = {
  approvals: `${PMM_AI_DATA_PATH}/approvals`,
  evals: `${PMM_AI_DATA_PATH}/quality`,
  rca: `${PMM_AI_DATA_PATH}/rca`,
  audit: PMM_AI_AUDIT_PATH,
  gateway: `${PMM_AI_SETTINGS_PATH}/gateway`,
};

export const aiAgentsRedirectTarget = (tab?: string) =>
  (tab && OLD_TABS[tab]) || PMM_AI_OVERVIEW_PATH;

export const AiAgentsRedirect: FC = () => {
  const { tab } = useParams<{ tab?: string }>();
  const { search } = useLocation();
  return <Navigate to={`${aiAgentsRedirectTarget(tab)}${search}`} replace />;
};
