import pmmTest from '@fixtures/pmmTest';
import { skipUnless } from '@helpers/skipUnless';
import { expect } from '@playwright/test';

let operationsFound: boolean | undefined;

pmmTest.beforeEach(async ({ api, grafanaHelper }, testInfo) => {
  operationsFound = (await api.settingsApi.getSettings()).settings.om_enabled;
  skipUnless(testInfo, operationsFound === true, 'Needs Operations for MongoDB on in PMM');
  await grafanaHelper.authorizeSession();
});

pmmTest.afterEach(async ({ api }) => {
  if (operationsFound !== true) return;

  await api.settingsApi.updateSettings({ enable_om: operationsFound });
  expect(
    (await api.settingsApi.getSettings()).settings.om_enabled,
    'Operations is back as the test found it',
  ).toBe(operationsFound);
});

pmmTest(
  'PMM-T00022 - Verify switching Operations off in Settings leaves only a notice behind its links, and switching it on brings it back @operations',
  async ({ operationsFleetPage, operationsNodesPage, page, settingsPage }) => {
    const operationsSwitch = settingsPage.buttons.toggles.operations.input;

    await pmmTest.step('Switch Operations off in Advanced Settings', async () => {
      await page.goto(settingsPage.urls.advanced);
      await operationsSwitch.uncheck();
      expect((await settingsPage.applyAdvancedChanges()).status(), 'PMM saves the switch').toEqual(200);
    });

    await pmmTest.step('Verify the menu drops Operations and each saved link shows the notice', async () => {
      for (const url of [operationsFleetPage.url, operationsNodesPage.url]) {
        await page.goto(url);
        await expect(operationsFleetPage.elements.switchedOff).toBeVisible();
        await expect(operationsFleetPage.elements.developerPreview).toBeHidden();
      }

      await expect(operationsFleetPage.elements.navItem).toHaveCount(0);
    });

    await pmmTest.step('Switch Operations on and open it from the confirmation', async () => {
      await page.goto(settingsPage.urls.advanced);
      await operationsSwitch.check();
      expect((await settingsPage.applyAdvancedChanges()).status(), 'PMM saves the switch').toEqual(200);
      await settingsPage.buttons.openOperations.click();
      await expect(operationsFleetPage.elements.developerPreview).toBeVisible();
      await expect(operationsFleetPage.elements.title).toBeVisible();
      await expect(operationsFleetPage.elements.navItem).toHaveCount(1);
    });
  },
);
