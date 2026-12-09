import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Tab from '@mui/material/Tab';
import Tabs from '@mui/material/Tabs';
import Typography from '@mui/material/Typography';
import { Page } from 'components/page';
import {
  AI_AGENTS_DASHBOARDS,
  PMM_AI_AGENTS_PATH,
  PMM_NEW_NAV_GRAFANA_PATH,
} from 'lib/constants';
import type { FC } from 'react';
import { Link as RouterLink, useNavigate, useParams } from 'react-router-dom';
import { OrgRole } from 'types/user.types';
import { Messages } from './AiAgentsPage.messages';
import { AgentsTab } from './components/AgentsTab';
import { ApprovalsTab } from './components/ApprovalsTab';
import { AuditTab } from './components/AuditTab';
import { EvalsTab } from './components/EvalsTab';
import { GatewayTab } from './components/GatewayTab';
import { RcaTab } from './components/RcaTab';

const TABS = [
  'agents',
  'approvals',
  'evals',
  'audit',
  'rca',
  'gateway',
] as const;

type AiAgentsTab = (typeof TABS)[number];

const isTab = (tab?: string): tab is AiAgentsTab =>
  TABS.includes(tab as AiAgentsTab);

export const AiAgentsPage: FC = () => {
  const { tab } = useParams<{ tab?: string }>();
  const activeTab: AiAgentsTab = isTab(tab) ? tab : 'agents';
  const navigate = useNavigate();

  return (
    <Page title={Messages.title} maxWidth="full" roles={[OrgRole.Admin]}>
      <Stack sx={{ gap: 3, flex: 1 }}>
        <Stack
          direction="row"
          sx={{ gap: 2, alignItems: 'center', flexWrap: 'wrap' }}
          data-testid="ai-agents-dashboards"
        >
          <Typography variant="body2" color="text.secondary">
            {Messages.dashboards}
          </Typography>
          {AI_AGENTS_DASHBOARDS.map(({ uid, title }) => (
            <Link
              key={uid}
              component={RouterLink}
              to={`${PMM_NEW_NAV_GRAFANA_PATH}/d/${uid}`}
              variant="body2"
            >
              {title}
            </Link>
          ))}
        </Stack>
        <Tabs
          data-testid="ai-agents-tabs"
          value={activeTab}
          onChange={(_, value: AiAgentsTab) =>
            navigate(`${PMM_AI_AGENTS_PATH}/${value}`)
          }
          variant="scrollable"
          sx={{ borderBottom: 1, borderColor: 'divider' }}
        >
          {TABS.map((value) => (
            <Tab
              key={value}
              value={value}
              label={Messages.tabs[value]}
              data-testid={`ai-agents-tab-${value}`}
            />
          ))}
        </Tabs>
        {activeTab === 'agents' && <AgentsTab />}
        {activeTab === 'approvals' && <ApprovalsTab />}
        {activeTab === 'evals' && <EvalsTab />}
        {activeTab === 'audit' && <AuditTab />}
        {activeTab === 'rca' && <RcaTab />}
        {activeTab === 'gateway' && <GatewayTab />}
      </Stack>
    </Page>
  );
};
