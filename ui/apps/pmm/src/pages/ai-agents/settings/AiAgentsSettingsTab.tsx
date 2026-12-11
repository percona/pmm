import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useUser } from 'contexts/user';
import { useControlPlaneSettings } from 'hooks/api/useAiControlPlane';
import { type FC, type ReactNode, useEffect } from 'react';
import { useLocation } from 'react-router-dom';
import { GovernanceErrorAlert } from '../components/GovernanceErrorAlert';
import { AiThemeScope } from '../shared/AiPage';
import { AdminOnly } from '../shared/components';
import { AlertsExportSettings } from './AlertsExportSettings';
import { ContentSettings } from './ContentSettings';
import { DbAccessSettings } from './DbAccessSettings';
import { GatewaySettings } from './GatewaySettings';
import { IdentitySettings } from './IdentitySettings';
import { Messages } from './settings.messages';

export const AI_SETTINGS_SECTIONS = [
  'gateway',
  'alerts',
  'identity',
  'database',
] as const;

const Group: FC<{
  id: (typeof AI_SETTINGS_SECTIONS)[number];
  children: ReactNode;
}> = ({ id, children }) => (
  <Stack
    component="section"
    id={id}
    sx={{ gap: 1.5, scrollMarginTop: 16 }}
    data-testid={`ai-settings-${id}-section`}
  >
    <Typography variant="h5" component="h2">
      {Messages.sections[id]}
    </Typography>
    {children}
  </Stack>
);

/** The AI agents tab of Settings: every setting of the two doors and the alerts, on one page. */
export const AiAgentsSettingsTab: FC = () => {
  const { user } = useUser();
  const isAdmin = !!user?.isPMMAdmin;
  const { data, isLoading, error } = useControlPlaneSettings();
  const { hash } = useLocation();

  // Links into a section (#alerts) land on it once the settings have loaded.
  useEffect(() => {
    if (hash && data) {
      document
        .getElementById(decodeURIComponent(hash.slice(1)))
        ?.scrollIntoView({ block: 'start' });
    }
  }, [hash, data]);

  return (
    <AiThemeScope>
      <Stack sx={{ gap: 4, minWidth: 0 }} data-testid="ai-settings">
        <Typography sx={{ color: 'text.secondary', maxWidth: 900 }}>
          {Messages.intro}
        </Typography>
        {!isAdmin && <AdminOnly>{Messages.viewer}</AdminOnly>}
        {error && <GovernanceErrorAlert error={error} />}
        {isLoading && <Skeleton variant="rounded" height={240} />}
        {data && (
          <>
            <Group id="gateway">
              <GatewaySettings settings={data} isAdmin={isAdmin} />
            </Group>
            <Group id="alerts">
              <AlertsExportSettings settings={data} isAdmin={isAdmin} />
            </Group>
          </>
        )}
        <Group id="identity">
          <IdentitySettings isAdmin={isAdmin} />
        </Group>
        <Group id="database">
          <DbAccessSettings isAdmin={isAdmin} />
        </Group>
      </Stack>
    </AiThemeScope>
  );
};

/** On the OTEL tab: whether the collector keeps what agents send to models and what models answer. */
export const AiContentSettingsSection: FC = () => {
  const { user } = useUser();
  const isAdmin = !!user?.isPMMAdmin;
  const { data, isLoading, error } = useControlPlaneSettings();

  return (
    <AiThemeScope>
      <Stack sx={{ gap: 1.5 }} id="content" data-testid="ai-settings-content">
        <Typography variant="body2" sx={{ color: 'text.secondary' }}>
          {Messages.contentIntro}
        </Typography>
        {error && <GovernanceErrorAlert error={error} />}
        {isLoading && <Skeleton variant="rounded" height={160} />}
        {data && <ContentSettings settings={data} isAdmin={isAdmin} />}
      </Stack>
    </AiThemeScope>
  );
};
