import React from 'react';
import { Navigate, createBrowserRouter } from 'react-router-dom';
import { Settings } from 'pages/settings';
import { Updates } from 'pages/updates';
import { UpdateClients } from 'pages/update-clients/UpdateClients';
import { MainWithNav } from 'components/main/MainWithNav';
import { NotFoundPage } from 'pages/not-found';
import { HelpCenter } from 'pages/help-center';
import { RealtimeSelection } from 'pages/rta/selection';
import Providers from 'Providers';
import {
  PMM_NEW_NAV_PATH,
  PMM_SERVICENOW_SETTINGS_PATH,
  EXTENSIONS_ATW_PATH,
  EXTENSIONS_MYSQL_BACKUPS_PATH,
  EXTENSIONS_PATH,
  OM_PATH,
} from 'lib/constants';
import { RealtimeSessionsPage } from 'pages/rta/sessions';
import {
  EditServiceRedirect,
  InventoryRedirect,
  Redirect,
  SettingsRedirect,
  advisorsRedirects,
} from 'components/redirect';
import {
  Agents,
  EditService,
  Inventory,
  AiAgentsInventory,
  Nodes,
  Services,
} from 'pages/inventory';
import RealtimeOverviewPage from 'pages/rta/overview/RealtimeOverview';
import RealtimeTab from 'pages/rta/tab/RealtimeTab';
import AdrePage from 'pages/adre/AdrePage';
import AdreUsagePage from 'pages/adre/AdreUsagePage';
import AdreSettingsPage from 'pages/configuration/AdreSettingsPage';
import AdreDeploymentPage from 'pages/configuration/AdreDeploymentPage';
import InvestigationsListPage from 'pages/investigations/InvestigationsListPage';
import InvestigationDetailPage from 'pages/investigations/InvestigationDetailPage';
import QanPage from 'pages/qan/QanPage';
import QanAiInsightsPage from 'pages/qan/QanAiInsightsPage';
import { PersistedFilters } from 'components/persisted-filters';
import { AdvisorsList } from 'pages/advisors';
import { CHECK_FILTER_PARAMS } from 'pages/advisors/AdvisorsList.constants';
import { AdvisorInsights } from 'pages/advisors/insights';
import { INSIGHT_FILTER_PARAMS } from 'pages/advisors/insights/AdvisorInsights.filters';
import { AdvisorRuns } from 'pages/advisors/runs';
import { RUN_FILTER_PARAMS } from 'pages/advisors/runs/AdvisorRuns.filters';
import { AdvisorScheduler } from 'pages/advisors/scheduler';
import { AlertsPage } from 'pages/alerting/status';
import { LogsPage } from 'pages/logs/LogsPage';
import {
  AiAgentsListRedirect,
  AiAgentsRedirect,
  AiDataRedirect,
  AiSettingsRedirect,
} from 'pages/ai-agents/AiAgentsRedirect';
import { AgentPage } from 'pages/ai-agents/agents/AgentPage';
import { AlertsPage as AiAlertsPage } from 'pages/ai-agents/alerts/AlertsPage';
import { AuditPage as AiAuditPage } from 'pages/ai-agents/audit/AuditPage';
import { ApprovalsPage as AiApprovalsPage } from 'pages/ai-agents/governance/ApprovalsPage';
import { RolesPage as AiRolesPage } from 'pages/ai-agents/governance/RolesPage';
import { AgentRunPage } from 'pages/ai-agents/runs/AgentRunPage';
import { AgentRunsPage } from 'pages/ai-agents/runs/AgentRunsPage';
import { AtwApp } from '@pmm-extensions/plugins-atw';
import { OmApp } from '@pmm/plugins-om';
import { OmPage } from 'om/OmPage';
import { SchemaDrivenPlugin } from '@pmm-extensions/framework';
import {
  getMysqlBackupsTaskExecuteActions,
  isMysqlRestorePluginName,
} from './extensions/mysql-backups/restoreExecuteConfirm';
import { ExtensionsPage } from './extensions/ExtensionsPage';
import { ExtensionsAppRoute } from './extensions/ExtensionsAppRoute';
import { ExtensionsAppGuard } from './extensions/ExtensionsAppGuard';

// Route paths below are relative to the `PMM_NEW_NAV_PATH` parent, while the
// shared PMM Extensions constants are absolute (the nav and each plugin's `routeBase` need
// them that way), so drop the parent prefix and its separator.
const relativeToNav = (path: string) => path.slice(PMM_NEW_NAV_PATH.length + 1);

const router = createBrowserRouter(
  [
    {
      path: '',
      element: <Providers />,
      children: [
        {
          path: PMM_NEW_NAV_PATH,
          element: <MainWithNav />,
          children: [
            {
              path: '',
              element: <Navigate to="graph" />,
            },
            {
              path: 'updates',
              element: <Updates />,
            },
            {
              path: 'updates/clients',
              element: <UpdateClients />,
            },
            {
              path: 'help',
              element: <HelpCenter />,
            },
            {
              path: 'alerting',
              children: [
                {
                  path: 'status',
                  element: <AlertsPage />,
                },
              ],
            },
            {
              path: 'settings/:tab?',
              element: <Settings />,
            },
            {
              path: 'assistant',
              element: <AdrePage />,
            },
            {
              path: 'configuration/ai-agents/:tab?',
              element: <AiSettingsRedirect />,
            },
            {
              path: 'configuration/assistant/configuration',
              element: <AdreSettingsPage />,
            },
            {
              path: 'configuration/assistant/deployment',
              element: <AdreDeploymentPage />,
            },
            {
              path: 'configuration/assistant/usage',
              element: <AdreUsagePage />,
            },
            // Earlier paths, kept so bookmarks and links keep working.
            {
              path: 'adre',
              element: <Navigate to="/assistant" replace />,
            },
            {
              path: 'adre/usage',
              element: <Navigate to="/configuration/assistant/usage" replace />,
            },
            {
              path: 'configuration/ai-assistant',
              element: (
                <Navigate to="/configuration/assistant/configuration" replace />
              ),
            },
            {
              path: 'configuration/ai-deployment',
              element: (
                <Navigate to="/configuration/assistant/deployment" replace />
              ),
            },
            {
              path: 'investigations',
              element: <InvestigationsListPage />,
            },
            {
              path: 'investigations/:id',
              element: <InvestigationDetailPage />,
            },
            {
              path: 'qan',
              element: <QanPage />,
            },
            {
              path: 'logs/:tab?',
              element: <LogsPage />,
            },
            {
              path: 'ai-agents/runs',
              element: <AgentRunsPage />,
            },
            {
              path: 'ai-agents/runs/:traceId',
              element: <AgentRunPage />,
            },
            {
              path: 'ai-agents/agents',
              element: <AiAgentsListRedirect />,
            },
            {
              path: 'ai-agents/agents/:name',
              element: <AgentPage />,
            },
            {
              path: 'ai-agents/data/:tab?',
              element: <AiDataRedirect />,
            },
            {
              path: 'ai-agents/approvals',
              element: <AiApprovalsPage />,
            },
            {
              path: 'ai-agents/roles',
              element: <AiRolesPage />,
            },
            {
              path: 'ai-agents/alerts',
              element: <AiAlertsPage />,
            },
            {
              path: 'ai-agents/audit',
              element: <AiAuditPage />,
            },
            {
              path: 'ai-agents/settings/:tab?',
              element: <AiSettingsRedirect />,
            },
            {
              path: 'ai-agents/:tab?',
              element: <AiAgentsRedirect />,
            },
            {
              path: 'qan/ai-insights',
              element: <QanAiInsightsPage />,
            },
            {
              path: 'inventory',
              children: [
                {
                  path: '',
                  element: <Navigate to="services" replace />,
                },
                {
                  element: <Inventory />,
                  children: [
                    {
                      path: 'services',
                      element: <Services />,
                    },
                    {
                      path: 'nodes',
                      element: <Nodes />,
                    },
                    {
                      path: 'ai-agents',
                      element: <AiAgentsInventory />,
                    },
                  ],
                },
                {
                  path: 'services/:serviceId/agents',
                  element: <Agents />,
                },
                {
                  path: 'services/:serviceId/edit',
                  element: <EditService />,
                },
                {
                  path: 'nodes/:nodeId/agents',
                  element: <Agents />,
                },
              ],
            },
            {
              path: 'rta',
              children: [
                {
                  path: '',
                  element: <RealtimeTab />,
                },
                {
                  path: 'selection',
                  element: <RealtimeSelection />,
                },
                {
                  path: 'sessions',
                  element: <RealtimeSessionsPage />,
                },
                {
                  path: 'overview',
                  element: <RealtimeOverviewPage />,
                },
              ],
            },
            {
              path: 'advisors',
              children: [
                {
                  path: '',
                  element: (
                    <PersistedFilters
                      storageKey="pmm-ui.advisors.catalog.filters"
                      params={CHECK_FILTER_PARAMS}
                    >
                      <AdvisorsList />
                    </PersistedFilters>
                  ),
                },
                {
                  path: 'insights',
                  element: (
                    <PersistedFilters
                      storageKey="pmm-ui.advisors.insights.filters"
                      params={INSIGHT_FILTER_PARAMS}
                    >
                      <AdvisorInsights />
                    </PersistedFilters>
                  ),
                },
                {
                  path: 'runs',
                  element: (
                    <PersistedFilters
                      storageKey="pmm-ui.advisors.runs.filters"
                      params={RUN_FILTER_PARAMS}
                    >
                      <AdvisorRuns />
                    </PersistedFilters>
                  ),
                },
                {
                  path: 'scheduler',
                  element: <AdvisorScheduler />,
                },
              ],
            },
            // PMM Extensions apps mounted as native routes. Every plugin composes its own
            // <Routes>, so the paths are splats. ExtensionsAppGuard keeps a disabled
            // app's plugin from mounting.
            {
              // ATW ("Support diagnostics") is now incident-first: AtwApp
              // composes its own <Routes> (incident list at index, workspace at
              // :incidentId), so this must be a splat. Backend API calls hit
              // /apps/atw and the incident / batch-execution endpoints.
              //
              // Everything the app records stays readable without a ServiceNow
              // connection; only the send action needs one. `deliverySettings`
              // hands the app the PMM route that fixes it, so the disabled send
              // control can point an administrator at the settings tab.
              path: `${relativeToNav(EXTENSIONS_ATW_PATH)}/*`,
              element: (
                <ExtensionsPage>
                  <ExtensionsAppGuard appKey="atw">
                    <AtwApp
                      deliverySettingsPath={PMM_SERVICENOW_SETTINGS_PATH}
                    />
                  </ExtensionsAppGuard>
                </ExtensionsPage>
              ),
            },
            {
              // OM (OpenManager) is bespoke like ATW: OmApp composes its
              // own <Routes>, so this must be a splat.
              //
              // All four pages are under it now. Inventory used to be mounted
              // separately inside ExtensionsPage, because it read the Extensions
              // app directly and needed a bearer minted from the PMM session;
              // pmm-managed proxies the estate at /v1/om/inventory, so no OM path
              // in the browser talks to the side-car any more. That is why OmPage
              // rather than ExtensionsPage, and why a sick side-car now shows an
              // error inside a page that still renders instead of blanking it --
              // ExtensionsAuthGate fails closed.
              path: `${relativeToNav(OM_PATH)}/*`,
              element: (
                <OmPage>
                  <OmApp />
                </OmPage>
              ),
            },
            {
              path: `${relativeToNav(EXTENSIONS_MYSQL_BACKUPS_PATH)}/*`,
              // routeBase must match the mount path (basename-stripped) so the
              // plugin's absolute nav — detail back/edit/schedule links and the
              // related-app (Restore) tab bar — resolves under /extensions, not
              // the side-car's default /apps/{name}. PMM_NEW_NAV_PATH is '' so this is the
              // full path below the /pmm-ui basename.
              element: (
                <ExtensionsPage>
                  <ExtensionsAppGuard appKey="mysql_backups">
                    <SchemaDrivenPlugin
                      pluginName="mysql_backups"
                      routeBase={EXTENSIONS_MYSQL_BACKUPS_PATH}
                      getTaskExecuteActions={getMysqlBackupsTaskExecuteActions}
                      disableScheduling={isMysqlRestorePluginName}
                    />
                  </ExtensionsAppGuard>
                </ExtensionsPage>
              ),
            },
            {
              // Any other schema-driven app the side-car lists, by slug. The
              // dedicated routes above are static segments, so the router ranks
              // them first and this never sees `atw` or `mysql-backups`.
              path: `${relativeToNav(EXTENSIONS_PATH)}/:appSlug/*`,
              element: (
                <ExtensionsPage>
                  <ExtensionsAppGuard>
                    <ExtensionsAppRoute />
                  </ExtensionsAppGuard>
                </ExtensionsPage>
              ),
            },
            // Fallback
            {
              path: 'graph/settings/:tab?',
              element: <SettingsRedirect />,
            },
            {
              path: 'graph/alerting/alerts',
              element: <Navigate to="/alerting/status" replace />,
            },
            {
              path: 'graph/inventory/*',
              element: <InventoryRedirect />,
            },
            {
              path: 'graph/edit-instance/:serviceId',
              element: <EditServiceRedirect />,
            },
            {
              path: 'edit-instance/:serviceId',
              element: <EditServiceRedirect />,
            },
            ...advisorsRedirects,
            // Grafana routes are handled at the Main component level
            {
              path: 'graph/*',
              element: <React.Fragment />,
            },
            {
              path: '*',
              element: <NotFoundPage />,
            },
          ],
        },
        // Provide fallback for /next/* paths to redirect to the root path
        {
          path: '/next/*',
          element: <Redirect />,
        },
      ],
    },
  ],
  {
    basename: '/pmm-ui',
  }
);

export default router;
