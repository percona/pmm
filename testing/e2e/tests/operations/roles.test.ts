import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';

for (const role of ['Viewer', 'Editor'] as const) {
  pmmTest.describe(`Operations as ${role}`, () => {
    const user = { password: `${role}-pw-12345`, username: `operations-${role.toLowerCase()}` };

    pmmTest.beforeEach(async ({ grafanaHelper }) => {
      const { id } = await grafanaHelper.findOrCreateUser(user.username, user.password);

      await grafanaHelper.setRole(id, role);
      await grafanaHelper.authorizeSession(user.username, user.password);
    });

    pmmTest.afterEach(async ({ grafanaHelper }) => {
      for (const { id } of (await grafanaHelper.listUsers()).users.filter(
        ({ login }) => login === user.username,
      )) {
        expect((await grafanaHelper.deleteUser(id)).status(), `Delete user ${user.username}`).toEqual(200);
      }
    });

    pmmTest(
      `PMM-T00019 - Verify a role below Admin sees every Operations page but cannot scan, install or change settings @operations | ${role}`,
      async ({
        operationsApi,
        operationsAutomationsPage,
        operationsFleetPage,
        operationsInstallPage,
        operationsInstallTarget,
        operationsNodesPage,
        operationsSettingsPage,
        page,
      }) => {
        await pmmTest.step('Verify Fleet keeps its refresh open', async () => {
          await page.goto(operationsFleetPage.url);
          await expect(operationsFleetPage.buttons.refresh).toBeEnabled();
        });

        await pmmTest.step(
          'Verify Nodes lists the node with every action disabled for the admin role or not offered',
          async () => {
            await page.goto(operationsNodesPage.url);

            for (const action of [
              operationsNodesPage.buttons.scanAll,
              operationsNodesPage.builders.scanButton(operationsInstallTarget.nodeName),
              operationsNodesPage.builders.installButton(operationsInstallTarget.nodeName),
            ]) {
              await expect(action).toBeDisabled();
              await expect(action).toHaveAccessibleDescription(operationsNodesPage.adminRoleRequired);
            }

            await expect(
              operationsNodesPage.builders.moreActionsButton(operationsInstallTarget.nodeName),
            ).toBeHidden();
          },
        );

        await pmmTest.step('Verify Automations disables its install for the admin role', async () => {
          await page.goto(operationsAutomationsPage.url);
          await expect(operationsAutomationsPage.buttons.installMongoDb).toBeDisabled();
          await expect(operationsAutomationsPage.buttons.installMongoDb).toHaveAccessibleDescription(
            operationsAutomationsPage.adminRoleRequired,
          );
        });

        await pmmTest.step('Verify Settings reads as read-only with nothing to save', async () => {
          await page.goto(operationsSettingsPage.url);
          await operationsSettingsPage.builders.tab('General').click();
          await expect(
            operationsSettingsPage.builders.field(operationsSettingsPage.fieldsByTab.General[0]),
          ).toBeDisabled();
          await expect(operationsSettingsPage.elements.readOnlyNotice).toHaveText(
            operationsSettingsPage.readOnlyText,
          );
          await expect(operationsSettingsPage.buttons.save).toBeHidden();
        });

        await pmmTest.step(
          'Verify a direct link to the install page shows the read-only notice',
          async () => {
            await page.goto(operationsInstallPage.selectionUrl(operationsInstallTarget.nodeId));
            await expect(operationsInstallPage.elements.readOnlyNotice).toContainText(
              operationsInstallPage.readOnlyText,
            );
            await expect(operationsInstallPage.buttons.configure).toBeHidden();
          },
        );

        expect(
          await operationsApi.adminOnlyCallStatuses(),
          `what PMM answers a ${role}'s admin-only calls`,
        ).toEqual({
          'abort an install': 403,
          'change the settings': 403,
          'forget a node': 403,
          'forget a service': 403,
          'install MongoDB': 403,
          'scan nodes': 403,
        });
      },
    );
  });
}
