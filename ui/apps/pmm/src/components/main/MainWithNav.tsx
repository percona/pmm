import { CircularProgress, Stack } from '@mui/material';
import { Outlet } from 'react-router-dom';
import { useAuth } from 'contexts/auth';
import { useBootstrap } from 'hooks/utils/useBootstrap';
import { Sidebar } from 'components/sidebar';
import { GrafanaPage } from 'pages/grafana';
import { useGrafana } from 'contexts/grafana';
import { UpdateModal } from 'components/main/update-modal';
import { ReloadPrompt } from 'components/main/reload-prompt';
import { DelayedRender } from 'components/delayed-render';
import { SHOW_UPDATE_INFO_DELAY_MS } from 'lib/constants';
import { isRenderingServer } from '@pmm/shared';
import { Assistant } from 'webmcp/assistant/Assistant';
import { AssistantProvider } from 'webmcp/assistant/assistantContext';
import Header from './header/Header';

const useMainNavVisible = () => {
  const { isLoggedIn, isAnonymous } = useAuth();
  const { isFullScreen } = useGrafana();

  return (isLoggedIn || isAnonymous) && !isFullScreen && !isRenderingServer();
};

export const MainWithNav = () => {
  const { isReady } = useBootstrap();
  const showNav = useMainNavVisible();

  if (!isReady) {
    return (
      <Stack
        alignItems="center"
        justifyContent="center"
        sx={{
          flex: 1,
          padding: 10,
        }}
      >
        <CircularProgress data-testid="pmm-loading-indicator" />
      </Stack>
    );
  }

  return (
    <Stack direction="row" flex={1} sx={{ minWidth: 0 }}>
      {showNav && <Sidebar />}
      <AssistantProvider>
        <Stack flex={1} direction="column" sx={{ minWidth: 0 }}>
          {showNav && <Header />}
          <Outlet />
          <GrafanaPage />
        </Stack>
        {showNav && <Assistant />}
      </AssistantProvider>
      <DelayedRender delay={SHOW_UPDATE_INFO_DELAY_MS}>
        <UpdateModal />
      </DelayedRender>
      <ReloadPrompt />
    </Stack>
  );
};
