import { test as base, expect, TestInfo } from '@playwright/test';
import Dashboard from '@pages/dashboards/dashboards.page';
import UrlHelper from '@helpers/url.helper';
import GrafanaHelper from '@helpers/grafana.helper';
import QanStoredMetrics from '@pages/qan/storedMetrics/storedMetrics.page';
import CliHelper from '@helpers/cli.helper';
import DockerHelper from '@helpers/docker.helper';
import EncryptionHelper from '@helpers/encryption.helper';
import AccessControlHelper from '@helpers/accessControl.helper';
import AccessRolesPage from '@pages/accessRoles.page';
import ArgoCdHelper from '@helpers/argocd.helper';
import ClickHouseHelper from '@helpers/clickhouse.helper';
import OperationsHelper from '@helpers/operations.helper';
import Credentials from '@helpers/credentials.helper';
import ExternalPostgresHelper from '@helpers/externalPostgres.helper';
import GrafanaDatabaseHelper from '@helpers/grafanaDatabase.helper';
import TlsHelper from '@helpers/tls.helper';
import Api from '@api/api';
import HelpPage from '@pages/helpCenter.page';
import TourPage from '@pages/tour.page';
import Mocks from '@helpers/mocks.helper';
import LeftNavigation from '@pages/navigation.page';
import ServicesPage from '@pages/inventory/services.page';
import AgentsPage from '@pages/inventory/agents.page';
import EditServicePage from '@pages/inventory/editService.page';
import PortalRemoval from '@pages/portalRemoval.page';
import PluginsPage from '@pages/plugins.page';
import PageNotFoundPage from '@pages/pageNotFound.page';
import QueryAnalytics from '@pages/qan/queryAnalytics.page';
import RealTimeAnalyticsPage from '@pages/qan/rta/realTimeAnalytics.page';
import RemoteDatabasesHelper from '@helpers/remoteDatabases.helper';
import NodesPage from '@pages/inventory/nodes.page';
import MongoDBHelper from '@helpers/mongodb.helper';
import MySQLHelper from '@helpers/mysql.helper';
import PostgresqlHelper from '@helpers/postgresql.helper';
import PcsmHelper from '@helpers/pcsm.helper';
import PxcHelper from '@helpers/pxc.helper';
import MongotHelper from '@helpers/mongot.helper';
import K8sHelper from '@helpers/k8s.helper';
import HaBackupHelper from '@helpers/haBackup.helper';
import HaClickHouseHelper from '@helpers/haClickHouse.helper';
import HaClusterHelper from '@helpers/haCluster.helper';
import HelmHelper from '@helpers/helm.helper';
import VacuumDashboard from '@pages/dashboards/postgresql/vacuumDashboard';
import apiEndpoints from '@helpers/apiEndpoints';
import SettingsPage from '@pages/ha/settings.page';
import ServerAdminSettingsPage from '@pages/serverAdminSettings.page';
import StatsAndLicensePage from '@pages/statsAndLicense.page';
import HighAvailabilityPage from '@pages/ha/highAvailability.page';
import UpdatesPage from '@pages/updates.page';
import DownloadsPage from '@pages/downloads.page';
import DataSourcesPage from '@pages/dataSources.page';
import LoginPage from '@pages/login.page';
import ChangePasswordPage from '@pages/changePassword.page';
import ServerApi from '@api/server.api';
import OperationsApi from '@api/operations.api';
import SearchDashboardsPage from '@pages/searchDashboards.page';
import ServiceAccountsPage from '@pages/serviceAccounts.page';
import UsersPage from '@pages/users.page';
import AlertingPage from '@pages/alerting.page';
import DumpPage from '@pages/dump.page';
import AddInstancePage from '@pages/inventory/addInstance.page';
import ScheduledBackupsPage from '@pages/backup/scheduledBackups.page';
import StorageLocationsPage from '@pages/backup/storageLocations.page';
import BackupInventoryPage from '@pages/backup/backupInventory.page';
import { getServerVersion, serverVersionBelow } from '@helpers/version.helper';
import { minPmmVersion, minPmmVersionAnnotation } from '@helpers/versionGates';
import { quarantineFor } from '@helpers/quarantine';
import AlertStatusPage from '@pages/alerts/alertStatus.page';
import AlertThresholdsPage from '@pages/alerts/alertThresholds.page';
import AdvisorsCatalogPage from '@pages/advisors/advisorsCatalog.page';
import AdvisorInsightsPage from '@pages/advisors/advisorInsights.page';
import AdvisorRunsPage from '@pages/advisors/advisorRuns.page';
import AdvisorSchedulerPage from '@pages/advisors/advisorScheduler.page';
import TestState from '@helpers/upgradeState.helper';
import OperationsAutomationsPage from '@pages/operations/automations.page';
import OperationsFleetPage from '@pages/operations/fleet.page';
import OperationsInstallPage from '@pages/operations/install.page';
import OperationsNodesPage from '@pages/operations/nodes.page';
import OperationsSettingsPage from '@pages/operations/settings.page';
import {
  OperationsFaultNode,
  OperationsInstallShape,
  OperationsNode,
  OperationsStack,
} from '@interfaces/operations';
import { operationsNodeLabels } from '@api/operations.api';

const emptyTargetsNeeded = (nodes: string) =>
  `Needs ${nodes} labelled ${operationsNodeLabels.installTarget}=install in PMM`;

// A failed test whose retry skips counts as passed, so only a first attempt may skip.
export const skipUnless = (testInfo: TestInfo, met: boolean, reason: string) => {
  if (testInfo.retry > 0) expect(met, reason).toBe(true);

  testInfo.skip(!met, reason);
};

const pmmTest = base.extend<{
  accessControlHelper: AccessControlHelper;
  accessRolesPage: AccessRolesPage;
  advisorInsightsPage: AdvisorInsightsPage;
  advisorRunsPage: AdvisorRunsPage;
  advisorSchedulerPage: AdvisorSchedulerPage;
  advisorsCatalogPage: AdvisorsCatalogPage;
  settingsPage: SettingsPage;
  addInstancePage: AddInstancePage;
  alertStatusPage: AlertStatusPage;
  alertThresholdsPage: AlertThresholdsPage;
  agentsPage: AgentsPage;
  argoCdHelper: ArgoCdHelper;
  alertingPage: AlertingPage;
  backupInventoryPage: BackupInventoryPage;
  changePasswordPage: ChangePasswordPage;
  clickHouseHelper: ClickHouseHelper;
  cliHelper: CliHelper;
  dockerHelper: DockerHelper;
  credentials: Credentials;
  loginPage: LoginPage;
  dashboard: Dashboard;
  dataSourcesPage: DataSourcesPage;
  dumpPage: DumpPage;
  editServicePage: EditServicePage;
  encryptionHelper: EncryptionHelper;
  externalPostgresHelper: ExternalPostgresHelper;
  grafanaDatabaseHelper: GrafanaDatabaseHelper;
  grafanaHelper: GrafanaHelper;
  haBackupHelper: HaBackupHelper;
  haClickHouseHelper: HaClickHouseHelper;
  haClusterHelper: HaClusterHelper;
  helmHelper: HelmHelper;
  highAvailabilityPage: HighAvailabilityPage;
  k8sHelper: K8sHelper;
  mongoDbHelper: MongoDBHelper;
  postgresqlHelper: PostgresqlHelper;
  mySqlDbHelper: MySQLHelper;
  api: Api;
  qanStoredMetrics: QanStoredMetrics;
  scheduledBackupsPage: ScheduledBackupsPage;
  urlHelper: UrlHelper;
  helpPage: HelpPage;
  searchDashboardsPage: SearchDashboardsPage;
  serviceAccountsPage: ServiceAccountsPage;
  servicesPage: ServicesPage;
  tour: TourPage;
  mocks: Mocks;
  leftNavigation: LeftNavigation;
  pageNotFoundPage: PageNotFoundPage;
  pcsmHelper: PcsmHelper;
  pxcHelper: PxcHelper;
  pluginsPage: PluginsPage;
  mongotHelper: MongotHelper;
  portalRemoval: PortalRemoval;
  queryAnalytics: QueryAnalytics;
  nodesPage: NodesPage;
  operationsApi: OperationsApi;
  operationsAutomationsPage: OperationsAutomationsPage;
  operationsFaultNodes: OperationsFaultNode[];
  operationsFleetPage: OperationsFleetPage;
  operationsHelper: OperationsHelper;
  operationsInstallPage: OperationsInstallPage;
  operationsInstallShape: OperationsInstallShape;
  operationsInstallTarget: OperationsNode;
  operationsInstallTargets: OperationsNode[];
  operationsMixedOsTargets: OperationsNode[];
  operationsSpareTarget: OperationsNode;
  operationsStack: OperationsStack;
  operationsNodesPage: OperationsNodesPage;
  operationsSettingsPage: OperationsSettingsPage;
  realTimeAnalyticsPage: RealTimeAnalyticsPage;
  remoteDatabasesHelper: RemoteDatabasesHelper;
  serverAdminSettingsPage: ServerAdminSettingsPage;
  statsAndLicensePage: StatsAndLicensePage;
  storageLocationsPage: StorageLocationsPage;
  quarantine: undefined;
  vacuumDashboardPage: VacuumDashboard;
  versionGate: undefined;
  updatesPage: UpdatesPage;
  usersPage: UsersPage;
  downloadsPage: DownloadsPage;
  testState: TestState;
  tlsHelper: TlsHelper;
}>({
  accessControlHelper: async ({ api, cliHelper, grafanaHelper }, use) =>
    await use(new AccessControlHelper(api, cliHelper, grafanaHelper)),
  accessRolesPage: async ({ page }, use) => await use(new AccessRolesPage(page)),
  addInstancePage: async ({ page }, use) => await use(new AddInstancePage(page)),
  advisorInsightsPage: async ({ page }, use) => await use(new AdvisorInsightsPage(page)),
  advisorRunsPage: async ({ page }, use) => await use(new AdvisorRunsPage(page)),
  advisorsCatalogPage: async ({ page }, use) => await use(new AdvisorsCatalogPage(page)),
  advisorSchedulerPage: async ({ page }, use) => await use(new AdvisorSchedulerPage(page)),
  agentsPage: async ({ page }, use) => await use(new AgentsPage(page)),
  alertingPage: async ({ page }, use) => await use(new AlertingPage(page)),
  alertStatusPage: async ({ page }, use) => await use(new AlertStatusPage(page)),
  alertThresholdsPage: async ({ page }, use) => await use(new AlertThresholdsPage(page)),
  api: async ({ request }, use) => await use(new Api(request)),
  argoCdHelper: async ({}, use) => await use(new ArgoCdHelper()),
  backupInventoryPage: async ({ page }, use) => await use(new BackupInventoryPage(page)),
  changePasswordPage: async ({ page }, use) => await use(new ChangePasswordPage(page)),
  clickHouseHelper: async ({ cliHelper }, use) => await use(new ClickHouseHelper(cliHelper)),
  cliHelper: async ({}, use) => {
    const cliHelper = new CliHelper();

    await use(cliHelper);
  },
  context: async ({ context }, use) => {
    await context.route(apiEndpoints.users.me, (route) =>
      route.fulfill({
        body: JSON.stringify({
          alerting_tour_completed: true,
          product_tour_completed: true,
          snoozed_pmm_version: '',
          user_id: 1,
        }),
        contentType: 'application/json',
        status: 200,
      }),
    );
    await context.route(apiEndpoints.server.updates, (route) =>
      route.fulfill({
        body: JSON.stringify({
          installed: {},
          last_check: new Date().toISOString(),
          latest: {},
          update_available: false,
        }),
        contentType: 'application/json',
        status: 200,
      }),
    );
    await use(context);
  },
  credentials: async ({}, use) => {
    const credentials = new Credentials();

    await use(credentials);
  },
  dashboard: async ({ page }, use) => {
    const dashboardPage = new Dashboard(page);

    await use(dashboardPage);
  },
  dataSourcesPage: async ({ page }, use) => await use(new DataSourcesPage(page)),
  dockerHelper: async ({ cliHelper }, use) => await use(new DockerHelper(cliHelper)),
  downloadsPage: async ({ page }, use) => await use(new DownloadsPage(page)),
  dumpPage: async ({ page }, use) => await use(new DumpPage(page)),
  editServicePage: async ({ page }, use) => await use(new EditServicePage(page)),
  encryptionHelper: async ({ cliHelper, dockerHelper, postgresqlHelper }, use) =>
    await use(new EncryptionHelper(cliHelper, dockerHelper, postgresqlHelper)),
  externalPostgresHelper: async ({ cliHelper }, use) => await use(new ExternalPostgresHelper(cliHelper)),
  grafanaDatabaseHelper: async (
    { api, cliHelper, dashboard, dockerHelper, grafanaHelper, page, request, usersPage },
    use,
  ) =>
    await use(
      new GrafanaDatabaseHelper(
        api,
        cliHelper,
        dashboard,
        dockerHelper,
        grafanaHelper,
        page,
        request,
        usersPage,
      ),
    ),
  grafanaHelper: async ({ page }, use) => {
    const grafanaHelper = new GrafanaHelper(page);

    await use(grafanaHelper);
  },
  haBackupHelper: async ({ k8sHelper }, use) => await use(new HaBackupHelper(k8sHelper)),
  haClickHouseHelper: async ({ k8sHelper }, use) => await use(new HaClickHouseHelper(k8sHelper)),
  haClusterHelper: async ({ k8sHelper }, use) => await use(new HaClusterHelper(k8sHelper)),
  helmHelper: async ({}, use) => await use(new HelmHelper()),
  helpPage: async ({ page }, use) => {
    const helpPage = new HelpPage(page);

    await use(helpPage);
  },
  highAvailabilityPage: async ({ page }, use) => await use(new HighAvailabilityPage(page)),
  k8sHelper: async ({}, use) => {
    const k8sHelper = new K8sHelper();

    await use(k8sHelper);
  },
  leftNavigation: async ({ page }, use) => await use(new LeftNavigation(page)),
  loginPage: async ({ page }, use) => await use(new LoginPage(page)),
  mocks: async ({ page }, use) => {
    const mocks = new Mocks(page);

    await use(mocks);
  },
  mongoDbHelper: async ({}, use) => {
    const mongoDbHelper = new MongoDBHelper({
      host: '127.0.0.1',
      password: 'pmmpass',
      port: 27_027,
      username: 'pmm',
    });

    await use(mongoDbHelper);
  },
  mongotHelper: async ({ cliHelper }, use) => await use(new MongotHelper(cliHelper)),
  mySqlDbHelper: async ({ credentials }, use) => {
    const mySqlDbHelper = new MySQLHelper({
      database: 'mysql',
      host: '127.0.0.1',
      password: credentials.perconaServer.password,
      port: 3_306,
      username: credentials.perconaServer.username,
    });

    await use(mySqlDbHelper);
    await mySqlDbHelper.close();
  },
  nodesPage: async ({ page }, use) => await use(new NodesPage(page)),
  // eslint-disable-next-line @typescript-eslint/no-unused-vars -- so a test or hook calling it skips when Operations is off
  operationsApi: async ({ operationsStack, page }, use) => await use(new OperationsApi(page.request)),
  // eslint-disable-next-line @typescript-eslint/no-unused-vars -- so a test using it skips when Operations is off
  operationsAutomationsPage: async ({ operationsStack, page }, use) =>
    await use(new OperationsAutomationsPage(page)),
  operationsFaultNodes: async ({ operationsStack }, use, testInfo) => {
    skipUnless(
      testInfo,
      operationsStack.faultNodes.length > 0,
      `Needs fault nodes, labelled ${operationsNodeLabels.fault} in PMM`,
    );

    await use(operationsStack.faultNodes);
  },
  // eslint-disable-next-line @typescript-eslint/no-unused-vars -- so a test using it skips when Operations is off
  operationsFleetPage: async ({ operationsStack, page }, use) => await use(new OperationsFleetPage(page)),
  operationsHelper: async ({ api, cliHelper, operationsApi, operationsInstallTargets }, use, testInfo) => {
    const helper = new OperationsHelper(api, cliHelper, operationsApi);

    skipUnless(
      testInfo,
      (await helper.containers(operationsInstallTargets)).every(
        (container) => cliHelper.execSilent(`docker inspect --type container ${container}`).code === 0,
      ),
      'Removes its installs with docker exec, so every install target must be a container on this host',
    );
    await use(helper);
  },
  // eslint-disable-next-line @typescript-eslint/no-unused-vars -- so a test using it skips when Operations is off
  operationsInstallPage: async ({ operationsStack, page }, use) => await use(new OperationsInstallPage(page)),
  operationsInstallShape: [{ members: 1, port: 27_017 }, { option: true }],
  operationsInstallTarget: async ({ operationsInstallTargets }, use) =>
    await use(operationsInstallTargets[0]),
  operationsInstallTargets: async (
    { operationsInstallShape: { members, os }, operationsStack },
    use,
    testInfo,
  ) => {
    const targets = operationsStack.installTargets
      .filter((target) => target.empty && (!os || target.os === os))
      .slice(0, members);

    skipUnless(
      testInfo,
      targets.length === members,
      emptyTargetsNeeded(`${members} empty node(s)${os ? ` running ${os}` : ''}`),
    );
    await use(targets);
  },
  operationsMixedOsTargets: async ({ operationsStack }, use, testInfo) => {
    const empty = operationsStack.installTargets.filter((target) => target.empty && target.os);
    const firstOfEachOs = empty.filter(
      (target, index) => empty.findIndex(({ os }) => os === target.os) === index,
    );
    const targets = [...firstOfEachOs, ...empty.filter((target) => !firstOfEachOs.includes(target))].slice(
      0,
      3,
    );

    skipUnless(
      testInfo,
      firstOfEachOs.length >= 2 && targets.length >= 3,
      emptyTargetsNeeded('three empty nodes of two operating systems'),
    );
    await use(targets);
  },
  // eslint-disable-next-line @typescript-eslint/no-unused-vars -- so a test using it skips when Operations is off
  operationsNodesPage: async ({ operationsStack, page }, use) => await use(new OperationsNodesPage(page)),
  // eslint-disable-next-line @typescript-eslint/no-unused-vars -- so a test using it skips when Operations is off
  operationsSettingsPage: async ({ operationsStack, page }, use) =>
    await use(new OperationsSettingsPage(page)),
  // The last empty install target; the same node as operationsInstallTarget when the stack has only one.
  operationsSpareTarget: async ({ operationsStack }, use, testInfo) => {
    const [target] = operationsStack.installTargets.filter(({ empty }) => empty).slice(-1);

    skipUnless(testInfo, !!target, emptyTargetsNeeded('an empty node'));
    await use(target);
  },
  // Its own admin login: the page may be signed in as a Viewer, or not at all.
  operationsStack: async ({ baseURL, playwright }, use, testInfo) => {
    // Playwright runs afterEach even when the version gate skipped the test, before any login.
    testInfo.skip(testInfo.status === 'skipped', 'Nothing to clean up');

    await using request = await playwright.request.newContext({ baseURL, ignoreHTTPSErrors: true });
    const api = new Api(request);
    const { settings } = await api.settingsApi.getSettings();

    skipUnless(testInfo, settings.om_enabled === true, 'Needs Operations for MongoDB on in PMM');

    const login = await request.post('graph/login', {
      data: { password: process.env.ADMIN_PASSWORD || 'admin', user: 'admin' },
    });

    expect(login.status(), 'the admin login for reading the Operations stack').toEqual(200);

    const { services } = await api.inventoryApi.getServices();
    const nodes = await api.inventoryApi.getAllNodes();
    const membersSelf = await api.prometheusApi.instantQuery('mongodb_members_self');

    await use(await new OperationsApi(request).stack(nodes, services, membersSelf));
  },
  pageNotFoundPage: async ({ page }, use) => await use(new PageNotFoundPage(page)),
  pcsmHelper: async ({ cliHelper }, use) => await use(new PcsmHelper(cliHelper)),
  pluginsPage: async ({ page }, use) => await use(new PluginsPage(page)),
  portalRemoval: async ({ page }, use) => {
    const portalRemoval = new PortalRemoval(page);

    await use(portalRemoval);
  },
  postgresqlHelper: async ({ cliHelper, dockerHelper }, use) =>
    await use(new PostgresqlHelper(cliHelper, dockerHelper)),
  pxcHelper: async ({ cliHelper }, use) => await use(new PxcHelper(cliHelper)),
  qanStoredMetrics: async ({ page }, use) => {
    const qanStoredMetrics = new QanStoredMetrics(page);

    await use(qanStoredMetrics);
  },
  quarantine: [
    async ({}, use, testInfo) => {
      const entry = quarantineFor(testInfo);

      testInfo.skip(!!entry, entry ? `Quarantined until ${entry.until}: ${entry.reason}` : '');
      await use(undefined);
    },
    { auto: true },
  ],
  queryAnalytics: async ({ page }, use) => {
    const queryAnalytics = new QueryAnalytics(page);

    await use(queryAnalytics);
  },
  realTimeAnalyticsPage: async ({ page }, use) => await use(new RealTimeAnalyticsPage(page)),
  remoteDatabasesHelper: async ({ api, cliHelper, dockerHelper }, use) => {
    const remoteDatabasesHelper = new RemoteDatabasesHelper(api, cliHelper, dockerHelper);

    await use(remoteDatabasesHelper);
    await remoteDatabasesHelper.removeAll();
  },
  scheduledBackupsPage: async ({ page }, use) => await use(new ScheduledBackupsPage(page)),
  searchDashboardsPage: async ({ page }, use) => await use(new SearchDashboardsPage(page)),
  serverAdminSettingsPage: async ({ page }, use) => await use(new ServerAdminSettingsPage(page)),
  serviceAccountsPage: async ({ page }, use) => await use(new ServiceAccountsPage(page)),
  servicesPage: async ({ page }, use) => await use(new ServicesPage(page)),
  settingsPage: async ({ page }, use) => await use(new SettingsPage(page)),
  statsAndLicensePage: async ({ page }, use) => await use(new StatsAndLicensePage(page)),
  storageLocationsPage: async ({ page }, use) => await use(new StorageLocationsPage(page)),
  testState: async ({}, use) => await use(new TestState()),
  tlsHelper: async ({ cliHelper }, use) => await use(new TlsHelper(cliHelper)),
  tour: async ({ page }, use) => {
    const tour = new TourPage(page);

    await use(tour);
  },
  updatesPage: async ({ page }, use) => await use(new UpdatesPage(page)),
  urlHelper: async ({}, use) => {
    const urlHelper = new UrlHelper();

    await use(urlHelper);
  },
  usersPage: async ({ page }, use) => await use(new UsersPage(page)),
  vacuumDashboardPage: async ({ page }, use) => await use(new VacuumDashboard(page)),
  // Registering this as a beforeEach hook would only gate the first spec file that imports this
  // module, since the module is evaluated once and the hook attaches to the file loading at that
  // moment. An auto fixture applies to every test instead.
  versionGate: [
    async ({ request }, use, testInfo) => {
      const testId = testInfo.title.match(/PMM-T\d+/)?.[0];
      const minVersion =
        testInfo.annotations.find(({ type }) => type === minPmmVersionAnnotation)?.description ??
        (testId ? minPmmVersion[testId] : undefined);

      if (minVersion) {
        const version = await getServerVersion(new ServerApi(request));

        testInfo.skip(serverVersionBelow(version, minVersion), `Requires PMM Server ${minVersion}+`);
      }

      await use(undefined);
    },
    { auto: true },
  ],
});

export default pmmTest;
