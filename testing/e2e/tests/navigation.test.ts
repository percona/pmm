import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';
import { type NestedLocators } from '@pages/base.page';
import { Timeouts } from '@helpers/timeouts';
import ServerApi from '@api/server.api';
import { getServerVersion, serverVersionBelow } from '@helpers/version.helper';
import { menuItemMinPmmVersion } from '@helpers/versionGates';

let nonAdminId: number | undefined;

pmmTest.beforeEach(async ({ grafanaHelper, page }) => {
  await grafanaHelper.authorize();
  await page.goto('pmm-ui/help');
});

pmmTest.afterEach(async ({ grafanaHelper }) => {
  if (!nonAdminId) return;

  await grafanaHelper.authorize();

  const response = await grafanaHelper.deleteUser(nonAdminId);

  nonAdminId = undefined;
  expect(response.status(), 'Delete the non-admin user').toEqual(200);
});

pmmTest(
  'PMM-T2196 verify left menu sidebar collapse and expand @new-navigation',
  async ({ leftNavigation, page }) => {
    await pmmTest.step('verify left menu sidebar collapse and expand', async () => {
      await expect(leftNavigation.elements.closeLeftNavigationButton).toBeVisible();
      await expect(leftNavigation.elements.openLeftNavigationButton).toBeHidden();
    });

    await pmmTest.step('collapse left menu sidebar and verify collapsed', async () => {
      await leftNavigation.elements.closeLeftNavigationButton.click();
      await expect(leftNavigation.elements.openLeftNavigationButton).toBeVisible();
      await expect(leftNavigation.elements.closeLeftNavigationButton).toBeHidden();
      await page.reload();
      await expect(leftNavigation.elements.openLeftNavigationButton).toBeVisible();
      await expect(leftNavigation.elements.closeLeftNavigationButton).toBeHidden();
    });

    await pmmTest.step('expand left menu sidebar and verify expanded', async () => {
      await leftNavigation.mouseHoverOnPmmLogo();
      await leftNavigation.elements.openLeftNavigationButton.click();
      await expect(leftNavigation.elements.closeLeftNavigationButton).toBeVisible();
      await expect(leftNavigation.elements.openLeftNavigationButton).toBeHidden();
    });
  },
);

pmmTest('PMM-T2197 RBAC/permissions @new-navigation', async ({ grafanaHelper, leftNavigation, page }) => {
  const login = `nonadmin_${Date.now()}`;
  const password = 'Nonadmin-pass-1';

  await pmmTest.step('Create non-admin user', async () => {
    nonAdminId = await grafanaHelper.createUser(login, password);
  });

  await pmmTest.step('Sign out as admin and login as non-admin', async () => {
    await leftNavigation.selectMenuItem('accounts');
    await leftNavigation.selectMenuItem('accounts.signOut');
    // authorize() alone races the admin session's rotate 401s, which clear the new cookie.
    await grafanaHelper.signInAs(login, password);
    await page.goto('pmm-ui/help');
  });

  await pmmTest.step('verify permissions', async () => {
    const configurationLocator = (leftNavigation.buttons.configuration as NestedLocators).locator;

    if (!configurationLocator) {
      throw new Error('Expected configuration locator to be defined');
    }

    await expect(configurationLocator).toBeHidden();
    await leftNavigation.selectMenuItem('help');
    await expect(leftNavigation.elements.dumpCard).toBeHidden();
  });
});

pmmTest(
  'PMM-T2198 verify custom time range persists on any dashboard @new-navigation',
  async ({ leftNavigation, page }, testInfo) => {
    const selectedTimeRange = 'Last 15 minutes';

    await pmmTest.step('Select time range @new-navigation', async () => {
      await leftNavigation.selectMenuItem('home');
      await leftNavigation.selectTimeRange(selectedTimeRange);
      await page.reload();
      await expect(leftNavigation.elements.timePickerOpenButton).toContainText(selectedTimeRange, {
        timeout: Timeouts.TEN_SECONDS,
      });
    });

    await pmmTest.step('Verify time range persistence', async () => {
      const dashboards = leftNavigation.dashboardsToVerifyTimeRange();

      expect(dashboards.length).toBeGreaterThan(0);

      testInfo.annotations.push({
        description: dashboards.join(', '),
        type: 'Dashboards to verify time range',
      });

      for (const dashboard of dashboards) {
        await leftNavigation.selectMenuItem(dashboard);
        await expect(leftNavigation.elements.timePickerOpenButton).toContainText(selectedTimeRange, {
          timeout: Timeouts.TEN_SECONDS,
        });
      }
    });

    await pmmTest.step('Verify new tab persistence', async () => {
      await leftNavigation.duplicateCurrentPage();
      await expect(leftNavigation.elements.timePickerOpenButton).toContainText(selectedTimeRange, {
        timeout: Timeouts.TEN_SECONDS,
      });
    });
  },
);

pmmTest(
  'PMM-T2394 - Verify an absolute time range stays when switching dashboards from the left menu @new-navigation',
  async ({ leftNavigation, page }) => {
    const date = new Date(Date.now() - 24 * 60 * 60 * 1_000).toLocaleDateString('sv-SE');
    const from = `${date} 10:00:00`;
    const to = `${date} 10:30:00`;

    await leftNavigation.selectMenuItem('mysql.innodbDetails');
    await leftNavigation.setAbsoluteTimeRange(from, to);
    await page.reload();
    // The sidebar re-expands MySQL on reload; clicking its toggle before that collapses it again.
    await leftNavigation.menuItemLocator('mysql.innodbDetails').waitFor();
    await leftNavigation.selectMenuItem('mysql.summary');
    await expect(page).toHaveURL(/mysql-instance-summary/);
    await expect(leftNavigation.elements.timePickerOpenButton).toContainText(`${from} to ${to}`, {
      timeout: Timeouts.TEN_SECONDS,
    });
  },
);

pmmTest('PMM-T2200 verify service persistence @new-navigation', async ({ leftNavigation, page }) => {
  await pmmTest.step('verify service persistence in overview and summary dashboards', async () => {
    await leftNavigation.selectMenuItem('mysql');

    const selectedService = await leftNavigation.selectVariableValue('Service Name');

    await expect(leftNavigation.variableContext(selectedService)).toBeVisible();
    await leftNavigation.selectMenuItem('mysql.summary');
    await expect(leftNavigation.variableContext(selectedService)).toBeVisible();

    const newPage = await leftNavigation.duplicateCurrentPage();

    await expect(leftNavigation.variableContext(selectedService)).toBeVisible();
    await newPage.close();
    leftNavigation.switchPage(page);
  });
});

pmmTest('PMM-T2201 verify node persistence @new-navigation', async ({ leftNavigation, page }) => {
  await pmmTest.step('verify node persistence in system and postgre dashboards @new-navigation', async () => {
    await leftNavigation.selectMenuItem('operatingsystem');

    const selectedNode = await leftNavigation.selectVariableValue('Node Name');

    await expect(leftNavigation.variableContext(selectedNode)).toBeVisible();
    await leftNavigation.selectMenuItem('postgresql');
    await expect(leftNavigation.variableContext(selectedNode)).toBeHidden();
  });

  await pmmTest.step('Verify node persistence in node overview', async () => {
    await leftNavigation.selectMenuItem('mysql');

    const selectedNode = await leftNavigation.selectVariableValue('Node Name');

    await expect(leftNavigation.variableContext(selectedNode)).toBeVisible();
    await leftNavigation.selectMenuItem('operatingsystem');
    await expect(leftNavigation.variableContext(selectedNode)).toBeVisible();

    const newPage = await leftNavigation.duplicateCurrentPage();

    await expect(leftNavigation.variableContext(selectedNode)).toBeVisible();
    await newPage.close();
    leftNavigation.switchPage(page);
  });
});

pmmTest(
  'PMM-T2202 Traverse all the menu items in left menu sidebar @new-navigation',
  async ({ leftNavigation, request }) => {
    const version = await getServerVersion(new ServerApi(request));
    const skippedPaths = Object.entries(menuItemMinPmmVersion)
      .filter(([, minVersion]) => serverVersionBelow(version, minVersion))
      .map(([path]) => path);

    await pmmTest.step('Traverse menu items', async () => {
      await leftNavigation.verifyAllMenuItems(skippedPaths);
    });
  },
);
