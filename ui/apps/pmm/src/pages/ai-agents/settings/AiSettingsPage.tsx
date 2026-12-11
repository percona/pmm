import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import { Page } from 'components/page';
import { useUser } from 'contexts/user';
import { useControlPlaneSettings } from 'hooks/api/useAiControlPlane';
import { PMM_AI_SETTINGS_PATH } from 'lib/constants';
import type { FC } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { GovernanceErrorAlert } from '../components/GovernanceErrorAlert';
import { AdminOnly, PageIntro, PageTabs } from '../shared/components';
import { AlertsExportSettings } from './AlertsExportSettings';
import { ContentSettings } from './ContentSettings';
import { DbAccessSettings } from './DbAccessSettings';
import { GatewaySettings } from './GatewaySettings';
import { IdentitySettings } from './IdentitySettings';
import { Messages } from './settings.messages';

const TABS = ['gateway', 'content', 'alerts', 'identity', 'database'] as const;

type SettingsTab = (typeof TABS)[number];

const isTab = (t?: string): t is SettingsTab => TABS.includes(t as SettingsTab);

export const AiSettingsPage: FC = () => {
  const { tab } = useParams<{ tab?: string }>();
  const active: SettingsTab = isTab(tab) ? tab : 'gateway';
  const navigate = useNavigate();
  const { user } = useUser();
  const isAdmin = !!user?.isPMMAdmin;
  const { data, isLoading, error } = useControlPlaneSettings();
  const needsSettings =
    active === 'gateway' || active === 'content' || active === 'alerts';

  return (
    <Page title={Messages.title} maxWidth="full" surface="canvas">
      <Stack sx={{ gap: 2.5, minWidth: 0 }} data-testid="ai-settings">
        <PageIntro>{Messages.intro}</PageIntro>
        <PageTabs<SettingsTab>
          testId="ai-settings-tabs"
          value={active}
          onChange={(v) => navigate(`${PMM_AI_SETTINGS_PATH}/${v}`)}
          tabs={TABS.map((value) => ({ value, label: Messages.tabs[value] }))}
        />
        {!isAdmin && <AdminOnly>{Messages.viewer}</AdminOnly>}
        {needsSettings && error && <GovernanceErrorAlert error={error} />}
        {needsSettings && isLoading && (
          <Skeleton variant="rounded" height={240} />
        )}
        {active === 'gateway' && data && (
          <GatewaySettings settings={data} isAdmin={isAdmin} />
        )}
        {active === 'content' && data && (
          <ContentSettings settings={data} isAdmin={isAdmin} />
        )}
        {active === 'alerts' && data && (
          <AlertsExportSettings settings={data} isAdmin={isAdmin} />
        )}
        {active === 'identity' && <IdentitySettings isAdmin={isAdmin} />}
        {active === 'database' && <DbAccessSettings isAdmin={isAdmin} />}
      </Stack>
    </Page>
  );
};
