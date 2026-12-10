import Stack from '@mui/material/Stack';
import Tab from '@mui/material/Tab';
import Tabs from '@mui/material/Tabs';
import { Page } from 'components/page';
import { PMM_AI_AGENTS_PATH } from 'lib/constants';
import type { FC } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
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
