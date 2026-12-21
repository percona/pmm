import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { UpdatesContext, UpdatesContextProps } from 'contexts/updates';
import { UserContext, UserContextProps } from 'contexts/user';
import { ReactElement, ReactNode } from 'react';
import { UpdateStatus } from 'types/updates.types';
import { TEST_USER_ADMIN } from './testStubs';
import { MemoryRouter, MemoryRouterProps, useLocation } from 'react-router-dom';
import { SettingsContext } from 'contexts/settings';
import { FrontendSettings, Settings } from 'types/settings.types';
import { GrafanaContext, GrafanaContextProps } from 'contexts/grafana';
import { SnackbarProvider, SnackbarProviderProps } from 'notistack';
import { render } from '@testing-library/react';
import { Page } from 'components/page';
import { TestWrapper } from './testWrapper';
import { VersionContext, VersionContextProps } from 'contexts/version';

export const wrapWithUpdatesProvider = (
  children: ReactElement,
  value: Partial<UpdatesContextProps> = {}
) => (
  <UpdatesContext.Provider
    value={{
      inProgress: false,
      isLoading: false,
      status: UpdateStatus.UpToDate,
      recheck: () => {},
      setStatus: () => {},
      versionInfo: {
        installed: {
          version: '3.0.0',
          fullVersion: '3.0.0',
          timestamp: '2024-07-23T00:00:00Z',
        },
        latest: {
          version: '3.0.0',
          tag: '',
          timestamp: null,
          releaseNotesText: '',
          releaseNotesUrl: '',
        },
        updateAvailable: false,
        latestNewsUrl: 'https://per.co.na/pmm/3.0.0',
        lastCheck: '2024-07-30T10:34:05.886739003Z',
      },
      areClientsUpToDate: true,
      ...value,
    }}
  >
    {children}
  </UpdatesContext.Provider>
);

export const wrapWithQueryProvider = (
  children: ReactElement | ReactNode,
  client?: QueryClient
) => (
  <QueryClientProvider
    client={
      client ??
      new QueryClient({
        defaultOptions: {
          queries: {
            retry: false,
          },
        },
      })
    }
  >
    {children}
  </QueryClientProvider>
);

export const wrapWithUserProvider = (
  children: ReactElement,
  ctx: Partial<UserContextProps> = {}
) => (
  <UserContext.Provider
    value={{
      isLoading: false,
      ...ctx,
      user: {
        ...TEST_USER_ADMIN,
        ...ctx.user,
      },
    }}
  >
    {children}
  </UserContext.Provider>
);

export const wrapWithRouter = (
  children: ReactElement,
  props?: Partial<MemoryRouterProps>
) => <MemoryRouter {...props}>{children}</MemoryRouter>;

export const LocationProbe = () => {
  const { pathname, search, hash } = useLocation();

  return <span data-testid="location-probe">{pathname + search + hash}</span>;
};

export const wrapWithSettings = (
  children: ReactElement,
  props?: {
    isLoading?: boolean;
    settings?: Partial<Settings>;
    frontend?: Partial<FrontendSettings>;
  }
) => (
  <SettingsContext.Provider
    value={{
      isLoading: props?.isLoading ?? false,
      settings: {
        newUIEnabled: true,
        updatesEnabled: false,
        telemetryEnabled: false,
        advisorEnabled: false,
        alertingEnabled: false,
        pmmPublicAddress: '',
        backupManagementEnabled: false,
        azurediscoverEnabled: false,
        enableAccessControl: false,
        extensionsEnabled: false,
        omEnabled: false,
        ...props?.settings,
        frontend: {
          anonymousEnabled: false,
          appSubUrl: '',
          apps: {},
          buildInfo: {
            version: '',
            versionString: '',
          },
          exploreEnabled: true,
          disableLoginForm: false,
          unifiedAlertingEnabled: true,
          auth: {
            disableLogin: false,
          },
          featureToggles: {
            exploreMetrics: true,
          },
          ...props?.frontend,
        },
      },
    }}
  >
    {children}
  </SettingsContext.Provider>
);

export const wrapWithGrafana = (
  children: ReactNode,
  props: Partial<GrafanaContextProps> = {}
) => (
  <GrafanaContext.Provider
    value={{
      isFrameLoaded: true,
      isFullScreen: false,
      isOnGrafanaPage: true,
      grafanaReady: true,
      ...props,
    }}
  >
    {children}
  </GrafanaContext.Provider>
);

export const wrapWithSnackbarProvider = (
  children: ReactElement,
  props?: Partial<SnackbarProviderProps>
) => <SnackbarProvider {...props}>{children}</SnackbarProvider>;

// `Page` paints its surface with a <GlobalStyles> rule on html/body, so the
// resulting background is read back off the document rather than off a node.
export const bodyBackground = () =>
  getComputedStyle(document.body).backgroundColor;

// Renders one state, reads the surface it painted, then unmounts so the next
// measurement starts from a document the previous <GlobalStyles> has left.
export const measureSurface = (renderState: () => { unmount: () => void }) => {
  const { unmount } = renderState();
  const background = bodyBackground();
  unmount();

  return background;
};

// The colour a bare `Page` paints for each surface, so a test can name the two
// without hardcoding theme values.
export const measurePageSurface = (surface: 'canvas' | 'paper') =>
  measureSurface(() =>
    render(
      <Page maxWidth="full" surface={surface}>
        <div />
      </Page>,
      {
        wrapper: ({ children }) => <TestWrapper>{children}</TestWrapper>,
      }
    )
  );

export const wrapWithVersion = (
  children: ReactElement,
  props: Partial<VersionContextProps> = {}
) => (
  <VersionContext.Provider
    value={{
      isOutdated: false,
      serverVersion: '3.0.0',
      serverBuild: 'build-3.0.0',
      reload: () => {},
      ...props,
    }}
  >
    {children}
  </VersionContext.Provider>
);
