import { expect, Locator } from '@playwright/test';
import BasePage, { NestedLocatorMap, NestedLocator, NestedLocators } from './base.page';
import pmmTest from '@fixtures/pmmTest';
import { Timeouts } from '@helpers/timeouts';

export default class LeftNavigation extends BasePage {
  // The shell appends the open dashboard's time range to these links once it loads.
  kubernetesMenuHrefs = {
    'cluster-summary': /^\/pmm-ui\/graph\/d\/k8s-cluster-summary\/kubernetes-cluster-summary(\?|$)/,
    'db-cluster': /^\/pmm-ui\/graph\/d\/k8s-db-cluster\/database-cluster-on-kubernetes(\?|$)/,
    node: /^\/pmm-ui\/graph\/d\/k8s-node\/kubernetes-node(\?|$)/,
    overview: /^\/pmm-ui\/graph\/d\/k8s-overview\/kubernetes-overview(\?|$)/,
    pod: /^\/pmm-ui\/graph\/d\/k8s-pod\/kubernetes-pod(\?|$)/,
  };
  mongoHaMenu = ['Cluster', 'ReplSet', 'Router'];
  mongoSearchMenu = ['Search health', 'Search details'];
  builders = {
    // Outside `buttons`: the menu exists only while a Kubernetes cluster reports, so verifyAllMenuItems must skip it.
    kubernetesNavItem: (child?: string): Locator =>
      this.page.getByTestId(child ? `navitem-kubernetes-${child}` : 'navitem-kubernetes'),
    selectedTimeZone: (timeZone: string): Locator =>
      this.grafanaIframe().getByRole('region', { name: 'Time zone selection' }).getByText(timeZone),
    timeZoneOption: (timeZone: string): Locator =>
      this.grafanaIframe().getByTestId('data-testid Select option').filter({ hasText: timeZone }),
  };
  buttons: NestedLocatorMap = {
    accounts: {
      changePassword: { locator: this.page.getByTestId('navitem-password-change') },
      changeTheme: { locator: this.page.getByTestId('navitem-theme-toggle') },
      locator: this.page.getByTestId('navitem-account'),
      notificationHistory: { locator: this.page.getByTestId('navitem-notification-history') },
      profile: { locator: this.page.getByTestId('navitem-profile') },
      signOut: { locator: this.page.getByTestId('navitem-sign-out') },
    },
    advisors: {
      catalog: { locator: this.page.getByTestId('navitem-advisors-checks') },
      insights: { locator: this.page.getByTestId('navitem-advisors-insights') },
      locator: this.page.getByTestId('navitem-advisors'),
      runHistory: { locator: this.page.getByTestId('navitem-advisors-runs') },
      scheduler: { locator: this.page.getByTestId('navitem-advisors-scheduler') },
    },
    alerts: {
      alertGroups: { locator: this.page.getByTestId('navitem-alerts-groups') },
      alertRules: { locator: this.page.getByTestId('navitem-alerts-rules') },
      alertSettings: { locator: this.page.getByTestId('navitem-alerts-settings') },
      alertStatus: { locator: this.page.getByTestId('navitem-alerts-status') },
      contactPoints: { locator: this.page.getByTestId('navitem-alerts-contact-points') },
      locator: this.page.getByTestId('navitem-alerts'),
      notificationPolicies: { locator: this.page.getByTestId('navitem-alerts-policies') },
      perconaAlertTemplates: { locator: this.page.getByTestId('navitem-alerts-templates') },
      silences: { locator: this.page.getByTestId('navitem-alerts-silences') },
    },
    alldashboards: {
      browseall: { locator: this.page.getByTestId('navitem-dashboards-browse') },
      libraryPanels: { locator: this.page.getByTestId('navitem-dashboards-library-panels') },
      locator: this.page.getByTestId('navitem-dashboards'),
      playlists: { locator: this.page.getByTestId('navitem-dashboards-playlists') },
      shared: { locator: this.page.getByTestId('navitem-dashboards-shared') },
      snapshots: { locator: this.page.getByTestId('navitem-dashboards-snapshots') },
    },
    backups: {
      allBackups: { locator: this.page.getByTestId('navitem-backup-inventory') },
      locator: this.page.getByTestId('navitem-backups'),
      restores: { locator: this.page.getByTestId('navitem-restore-history') },
      scheduledJobs: { locator: this.page.getByTestId('navitem-scheduled-backups') },
      storageLocation: { locator: this.page.getByTestId('navitem-storage-locations') },
    },
    configuration: {
      locator: this.page.getByTestId('navitem-configuration'),
      org: {
        defaultPreferences: { locator: this.page.getByTestId('navitem-default-preferences') },
        organizations: { locator: this.page.getByTestId('navitem-organizations') },
        statsAndLicense: { locator: this.page.getByTestId('navitem-stats-and-licenses') },
      },
      orgManagement: { locator: this.page.getByTestId('navitem-org-management') },
      settings: { locator: this.page.getByTestId('navitem-configuration-settings') },
      updates: { locator: this.page.getByTestId('navitem-updates') },
    },
    explore: {
      locator: this.page.getByTestId('navitem-explore'),
      // metrics: { locator: this.page.getByTestId('navitem-explore-metrics') },
      promSqlBuilder: { locator: this.page.getByTestId('navitem-explore-promql-builder') },
    },
    help: { locator: this.page.getByTestId('navitem-help') },
    home: { locator: this.page.getByTestId('navitem-home-page'), verifyTimeRange: true },
    inventory: {
      addServices: { locator: this.page.getByTestId('navitem-add-instance') },
      locator: this.page.getByTestId('navitem-inventory'),
      nodes: { locator: this.page.getByTestId('navitem-inventory-nodes') },
      services: { locator: this.page.getByTestId('navitem-inventory-services') },
    },
    mongodb: {
      backupStatus: { locator: this.page.getByTestId('navitem-mongo-backup-details-list-item') },
      clusterSync: { locator: this.page.getByTestId('navitem-mongo-clustersync-details') },
      collections: { locator: this.page.getByTestId('navitem-mongo-collections-overview') },
      ha: {
        cluster: { locator: this.page.getByTestId('navitem-mongo-cluster-summary') },
        replSet: { locator: this.page.getByTestId('navitem-mongo-rplset-summary') },
        router: { locator: this.page.getByTestId('navitem-mongo-router-summary') },
      },
      highAvailability: { locator: this.page.getByTestId('navitem-mongo-high-availability') },
      locator: this.page.getByTestId('navitem-mongo'),
      oplog: { locator: this.page.getByTestId('navitem-mongo-oplog-details') },
      otherDashboards: { locator: this.page.getByTestId('navitem-mongo-other-dashboards') },
      overview: { locator: this.page.getByTestId('navitem-mongo-overview') },
      searchDetails: { locator: this.page.getByTestId('navitem-mongo-search-details') },
      searchHealth: { locator: this.page.getByTestId('navitem-mongo-search-health') },
      summary: { locator: this.page.getByTestId('navitem-mongo-summary') },
      unusedIndexes: { locator: this.page.getByTestId('navitem-mongo-unused-indexes') },
    },
    mysql: {
      commandHandler: { locator: this.page.getByTestId('navitem-mysql-command-handler-counters-compare') },
      ha: {
        groupReplication: { locator: this.page.getByTestId('navitem-mysql-group-replication-summary') },
        pxcGaleraCluster: { locator: this.page.getByTestId('navitem-pxc-cluster-summary') },
        pxcGaleraNode: { locator: this.page.getByTestId('navitem-pxc-node-summary') },
        pxcGaleraNodes: { locator: this.page.getByTestId('navitem-pxc-nodes-compare') },
        replication: { locator: this.page.getByTestId('navitem-mysql-replication-summary') },
      },
      highAvailability: { locator: this.page.getByTestId('navitem-mysql-high-availability') },
      innodbCompression: { locator: this.page.getByTestId('navitem-mysql-innodb-compression-details') },
      innodbDetails: { locator: this.page.getByTestId('navitem-mysql-innodb-details') },
      locator: this.page.getByTestId('navitem-mysql'),
      myRocks: { locator: this.page.getByTestId('navitem-mysql-myrocks-details') },
      otherDashboards: { locator: this.page.getByTestId('navitem-mysql-other-dashboards') },
      overview: { locator: this.page.getByTestId('navitem-mysql-overview') },
      performanceSchema: { locator: this.page.getByTestId('navitem-mysql-performance-schema-details') },
      summary: { locator: this.page.getByTestId('navitem-mysql-summary') },
      tableDetails: { locator: this.page.getByTestId('navitem-mysql-table-details') },
      verifyTimeRange: true,
    },
    operatingsystem: {
      cpuUtilization: { locator: this.page.getByTestId('navitem-cpu-utilization') },
      disk: { locator: this.page.getByTestId('navitem-disk') },
      locator: this.page.getByTestId('navitem-system'),
      memory: { locator: this.page.getByTestId('navitem-memory') },
      network: { locator: this.page.getByTestId('navitem-network') },
      numa: { locator: this.page.getByTestId('navitem-numa') },
      otherDashboards: { locator: this.page.getByTestId('navitem-system-other-dashboards') },
      overview: { locator: this.page.getByTestId('navitem-node-overview') },
      processes: { locator: this.page.getByTestId('navitem-processes') },
      summary: { locator: this.page.getByTestId('navitem-node-summary') },
      temperature: { locator: this.page.getByTestId('navitem-temperature') },
      verifyTimeRange: true,
    },
    postgresql: {
      ha: {
        patroni: { locator: this.page.getByTestId('navitem-postgresql-patroni') },
        replication: { locator: this.page.getByTestId('navitem-postgresql-replication') },
      },
      highAvailability: { locator: this.page.getByTestId('navitem-postgresql-ha') },
      locator: this.page.getByTestId('navitem-postgre'),
      otherDashboards: { locator: this.page.getByTestId('navitem-postgre-other-dashboards') },
      overview: { locator: this.page.getByTestId('navitem-postgresql-overwiew') },
      summary: { locator: this.page.getByTestId('navitem-postgresql-summary') },
      topQueries: { locator: this.page.getByTestId('navitem-postgresql-top-queries') },
      verifyTimeRange: true,
    },
    qan: this.page.getByTestId('navitem-qan'),
    usersAndAccess: {
      locator: this.page.getByTestId('navitem-users-and-access'),
      serviceAccounts: { locator: this.page.getByTestId('navitem-service-accounts') },
      teams: { locator: this.page.getByTestId('navitem-teams') },
      users: { locator: this.page.getByTestId('navitem-users') },
    },
    valkey: {
      clients: { locator: this.page.getByTestId('navitem-valkey-clients') },
      clusterDetails: { locator: this.page.getByTestId('navitem-valkey-cluster-details') },
      commands: { locator: this.page.getByTestId('navitem-valkey-commands') },
      load: { locator: this.page.getByTestId('navitem-valkey-load') },
      locator: this.page.getByTestId('navitem-valkey'),
      memory: { locator: this.page.getByTestId('navitem-valkey-memory') },
      network: { locator: this.page.getByTestId('navitem-valkey-network') },
      otherDashboards: { locator: this.page.getByTestId('navitem-valkey-other-dashboards') },
      overview: { locator: this.page.getByTestId('navitem-valkey-overview') },
      persistence: { locator: this.page.getByTestId('navitem-valkey-persistence') },
      replication: { locator: this.page.getByTestId('navitem-valkey-replication') },
      slowlog: { locator: this.page.getByTestId('navitem-valkey-slowlog') },
      summary: { locator: this.page.getByTestId('navitem-valkey-overview') },
    },
  };
  elements: Record<string, Locator> = {
    advisorsMenu: (this.buttons.advisors as NestedLocators).locator as Locator,
    alertsMenuItems: this.page.getByTestId(/^navitem-alerts-.+-list-item$/),
    applyTimeRangeButton: this.grafanaIframe().getByTestId('data-testid TimePicker submit button'),
    changeTimeSettingsButton: this.grafanaIframe().getByTestId(
      'data-testid Time zone picker Change time settings button',
    ),
    closeButton: this.page.getByTestId('tour-close-button'),
    closeLeftNavigationButton: this.page.getByTestId('sidebar-close-button'),
    dumpCard: this.page.getByTestId('help-card-pmm-dump'),
    homeMenuItem: this.page.getByTestId('navitem-home-page'),
    iframe: this.page.locator('//*[@id="grafana-iframe"]'),
    inventoryMenuItem: this.page.getByTestId('navitem-inventory'),
    loadingBar: this.grafanaIframe().getByLabel('Panel loading bar'),
    mongoHaItems: this.page
      .getByTestId('navitem-mongo-high-availability-collapse')
      .locator('[data-navlevel="2"]'),
    mongoHaToggle: this.page.getByTestId('navitem-mongo-high-availability-toggle'),
    mongoItems: this.page.getByTestId('navitem-mongo-collapse').locator('[data-navlevel="1"]'),
    mongoToggle: this.page.getByTestId('navitem-mongo-toggle'),
    oldLeftMenu: this.page.getByTestId('data-testid navigation mega-menu'),
    openLeftNavigationButton: this.page.getByTestId('sidebar-open-button'),
    refreshButton: this.grafanaIframe().getByTestId('data-testid RefreshPicker run button'),
    sidebar: this.page.getByTestId('pmm-sidebar'),
    timePickerOpenButton: this.grafanaIframe().getByTestId('data-testid TimePicker Open Button'),
    tourMask: this.page.locator('.reactour__mask'),
    tourPopover: this.page.locator('.reactour__popover'),
  };
  inputs = {
    timeRangeFrom: this.grafanaIframe().getByTestId('data-testid Time Range from field'),
    timeRangeTo: this.grafanaIframe().getByTestId('data-testid Time Range to field'),
    timeZonePicker: this.grafanaIframe().getByRole('combobox', { name: 'Time zone picker' }),
  };
  messages = {};

  getBackgroundColor = (): Promise<string> =>
    pmmTest.step('Get background color', async () =>
      this.page.locator('body').evaluate((el) => window.getComputedStyle(el).backgroundColor),
    );

  getThemeCombobox = (): Locator => this.grafanaIframe().getByRole('combobox', { name: 'Interface theme' });

  kubernetesOtherDashboardsHref = (folderUid: string): string =>
    `/pmm-ui/graph/dashboards/f/${folderUid}/kubernetes`;

  mouseHoverOnPmmLogo = async (): Promise<void> => {
    await pmmTest.step('Hover on PMM Logo', async () => {
      const pmmLogo = this.elements.sidebar.locator('.css-127biie').first();
      const rectBox = await pmmLogo.boundingBox();

      if (rectBox) {
        await this.page.mouse.move(rectBox.x + rectBox.width / 2, rectBox.y + rectBox.height / 2);
      }
    });
  };

  selectMenuItem = async (path: string): Promise<void> => {
    await pmmTest.step(`Select menu item: ${path}`, async () => {
      const parts = path.split('.');
      let node = this.buttons as NestedLocators;
      let expandButton: Locator | undefined;

      for (const [index, part] of parts.entries()) {
        const item = node[part];

        if (!item) throw new Error(`Menu item not found: ${part} in path: ${path}`);
        if (index < parts.length - 1 && !this.isLocator(item) && part !== 'ha' && part !== 'org') {
          const childLocator = this.getLocator((item as NestedLocators)[parts[index + 1]] as NestedLocator);

          expandButton = this.getLocator(item as NestedLocator)
            ?.locator('xpath=..')
            .getByRole('button')
            .first();

          if (childLocator && !(await childLocator.isVisible())) {
            await expandButton?.click({ timeout: Timeouts.TEN_SECONDS });
            await childLocator.waitFor({ state: 'visible', timeout: Timeouts.TEN_SECONDS });
          }
        }
        if (part === 'ha' || part === 'org') {
          const expandKey = part === 'ha' ? 'highAvailability' : 'orgManagement';
          const expandLocator = this.getLocator(node[expandKey] as NestedLocator);

          await expandLocator?.click({ timeout: Timeouts.TEN_SECONDS });

          const expandedItem = this.getLocator(item as NestedLocator);

          await expandedItem?.waitFor({ state: 'visible', timeout: Timeouts.TEN_SECONDS });
        }

        node = item as NestedLocators;
      }

      const locator = this.getLocator(node as NestedLocator);

      if (!locator) throw new Error(`No locator found for path: ${path}`);

      const currentUrl = this.page.url();
      const href = await locator.getAttribute('href', { timeout: Timeouts.TEN_SECONDS }).catch(() => null);
      const targetPath = href ? new URL(href, currentUrl).pathname : undefined;

      // The left-nav auto-collapses a submenu after a route change, hiding a
      // just-verified nested item before the click lands (PMM-T2202 flake).
      await expect(async () => {
        if (!(await locator.isVisible())) await expandButton?.click({ timeout: Timeouts.TEN_SECONDS });

        await locator.click({ timeout: Timeouts.TEN_SECONDS });
      }).toPass({ timeout: Timeouts.THIRTY_SECONDS });

      // A dashboard rewrites its own var-* query params, so "URL changed" alone
      // can fire before navigation to the clicked link happens.
      // A prefix link such as home (/graph/) resolves to a canonical /graph/d/
      // path, so the path must also move off the page that was already open.
      const currentPath = new URL(currentUrl).pathname;

      await (
        targetPath
          ? this.page.waitForURL(
              (url) =>
                url.pathname.startsWith(targetPath) &&
                (url.pathname !== currentPath || currentPath === targetPath),
              { timeout: Timeouts.TEN_SECONDS },
            )
          : this.page.waitForFunction((url) => window.location.href !== url, currentUrl, {
              timeout: Timeouts.TEN_SECONDS,
            })
      ).catch(Boolean);
      await this.page.waitForLoadState('domcontentloaded', { timeout: Timeouts.TEN_SECONDS }).catch(Boolean);

      if (this.isDashboardPage()) {
        await this.page
          .locator('#grafana-iframe')
          .waitFor({ state: 'visible', timeout: Timeouts.ONE_MINUTE });
        await this.elements.timePickerOpenButton.waitFor({ state: 'visible', timeout: Timeouts.ONE_MINUTE });
      }
    });
  };

  selectTimeZone = async (timeZone: string): Promise<void> => {
    await this.elements.timePickerOpenButton.click();
    await this.elements.changeTimeSettingsButton.click();
    await this.inputs.timeZonePicker.fill(timeZone);
    await this.builders.timeZoneOption(timeZone).click();
    await this.elements.timePickerOpenButton.click();
  };

  setAbsoluteTimeRange = async (from: string, to: string): Promise<void> => {
    await this.elements.timePickerOpenButton.click({ timeout: Timeouts.THIRTY_SECONDS });
    await this.inputs.timeRangeFrom.fill(from, { timeout: Timeouts.THIRTY_SECONDS });
    await this.inputs.timeRangeTo.fill(to);
    await this.elements.applyTimeRangeButton.click();
    await this.elements.applyTimeRangeButton.waitFor({ state: 'hidden', timeout: Timeouts.THIRTY_SECONDS });
  };

  variableContext = (text: string): Locator => this.grafanaIframe().getByText(text, { exact: true }).first();

  verifyAllMenuItems = async (skippedPaths: string[] = []): Promise<void> => {
    const paths: string[] = [];

    this.collectTraversePaths(this.buttons, '', paths);

    for (const path of paths.filter((menuPath) => !skippedPaths.includes(menuPath))) {
      await pmmTest.step(`Verify menu item: ${path}`, async () => {
        await this.selectMenuItem(path);

        if (path.includes('alerts')) {
          await this.handleTourPopover();
        }

        await this.page.waitForLoadState('load', { timeout: Timeouts.TEN_SECONDS }).catch(Boolean);

        const url = new URL(this.page.url());

        expect(`${url.pathname}${url.hash}`).not.toMatch(/\/(?:404|error|not-found)(?:\/|$)/i);
      });
    }
  };

  verifySelectedTimeRange = async (from: string, to: string): Promise<void> => {
    await this.elements.timePickerOpenButton.click({ timeout: Timeouts.THIRTY_SECONDS });
    await expect(this.inputs.timeRangeFrom).toHaveValue(from, { timeout: Timeouts.THIRTY_SECONDS });
    await expect(this.inputs.timeRangeTo).toHaveValue(to);
    await this.elements.applyTimeRangeButton.click();
    await this.elements.applyTimeRangeButton.waitFor({ state: 'hidden', timeout: Timeouts.THIRTY_SECONDS });
  };

  /** The PMM shell at `url`: sidebar up, and the home dashboard rendering in it. */
  verifyUiRenders = async (url: string): Promise<void> =>
    await pmmTest.step(`Verify the PMM UI renders at "${url}"`, async () => {
      await this.page.goto(url, { timeout: Timeouts.TWO_MINUTES });
      await expect(this.elements.sidebar).toBeVisible({ timeout: Timeouts.TWO_MINUTES });
      await this.selectMenuItem('home');
      await expect(this.elements.iframe, 'The home dashboard must render').toBeVisible({
        timeout: Timeouts.TWO_MINUTES,
      });
    });

  dashboardsToVerifyTimeRange(): string[] {
    const dashboards: string[] = [];

    this.collectVerifyTimeRangePaths(this.buttons, '', dashboards);

    return dashboards;
  }

  menuItemLocator(path: string): Locator {
    const parts = path.split('.');
    let node = this.buttons as NestedLocators;

    for (const part of parts) {
      const item = node[part];

      if (!item) throw new Error(`Menu item not found: ${part} in path: ${path}`);

      node = item as NestedLocators;
    }

    const locator = this.getLocator(node as NestedLocator);

    if (!locator) throw new Error(`No locator found for path: ${path}`);

    return locator;
  }

  private collectTraversePaths(node: NestedLocator, path: string, paths: string[]): void {
    if (this.getLocator(node)) paths.push(path);
    if (node && typeof node === 'object' && !this.isLocator(node)) {
      for (const [key, value] of Object.entries(node as NestedLocators)) {
        if (['locator', 'verifyTimeRange', 'elements', 'signOut'].includes(key)) continue;

        this.collectTraversePaths(value as NestedLocator, path ? `${path}.${key}` : key, paths);
      }
    }
  }

  private collectVerifyTimeRangePaths(node: NestedLocator, path: string, paths: string[]): void {
    if (
      node &&
      typeof node === 'object' &&
      'verifyTimeRange' in node &&
      (node as NestedLocators).verifyTimeRange === true
    ) {
      paths.push(path);
    }
    if (node && typeof node === 'object' && !this.isLocator(node)) {
      for (const [key, value] of Object.entries(node as NestedLocators)) {
        if (['locator', 'verifyTimeRange', 'elements'].includes(key)) continue;

        this.collectVerifyTimeRangePaths(value as NestedLocator, path ? `${path}.${key}` : key, paths);
      }
    }
  }

  private getLocator(item: NestedLocator | undefined): Locator | undefined {
    if (!item) return undefined;
    if (this.isLocator(item)) return item;

    return 'locator' in item ? (item as NestedLocators).locator : undefined;
  }

  private handleTourPopover = async (): Promise<void> => {
    if ((await this.elements.tourPopover.isVisible()) || (await this.elements.tourMask.isVisible())) {
      await this.elements.closeButton.click();
      await this.elements.tourPopover.waitFor({ state: 'hidden' });
    }
  };

  private isDashboardPage = (): boolean => /\/pmm-ui\/graph\/d\//.test(this.page.url());

  private isLocator(item: NestedLocator | boolean | undefined): item is Locator {
    return !!item && typeof item === 'object' && 'click' in item && 'waitFor' in item;
  }
}
