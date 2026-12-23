import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';
import { Timeouts } from '@helpers/timeouts';
import { expectedFault, operationsInstallFaults } from '@testdata/operationsFaults';
import { operationsInstallFormRefusals } from '@testdata/operationsInstalls';

const replicaSetPrefix = `e2e-install-${Date.now()}`;

pmmTest.beforeEach(async ({ grafanaHelper }) => {
  await grafanaHelper.authorizeSession();
});

pmmTest.afterEach(async ({ operationsApi }) => {
  await operationsApi.abortInstalls(replicaSetPrefix);
});

for (const [fault, expected] of Object.entries(operationsInstallFaults)) {
  pmmTest(
    `PMM-T00008 - Verify an install on a fault node stops at the step the fault breaks and rolls back @operations | ${fault}`,
    async ({
      operationsAutomationsPage,
      operationsFaultNodes,
      operationsInstallPage,
      operationsNodesPage,
      page,
    }) => {
      const replicaSetName = `${replicaSetPrefix}-${fault}`;
      const node = operationsFaultNodes.find((faultNode) => faultNode.fault === fault);
      const nodeName = node?.nodeName ?? '';

      expect(node?.nodeId ?? '', `the ${fault} fault node runs, registered in PMM`).not.toBe('');

      await operationsInstallPage.open(node?.nodeId ?? '');
      await expect(operationsInstallPage.inputs.replicaSetName).toBeVisible();
      await expect(operationsInstallPage.elements.diskSpaceWarning).toHaveCount(expected.diskWarnings);
      await operationsInstallPage.install(replicaSetName);

      await pmmTest.step('Verify the install fails at its step and rolls back', async () => {
        await expect(
          operationsAutomationsPage.builders.installStatus(replicaSetName, 'Rolled back'),
        ).toBeVisible({
          timeout: Timeouts.FIVE_MINUTES,
        });
        await expect(
          operationsAutomationsPage.builders.failedStep(replicaSetName, expected.failsAt, expected.error),
        ).toBeVisible();
      });

      await pmmTest.step('Verify the node is free to install on again', async () => {
        await page.goto(operationsNodesPage.url);
        await expect(
          operationsNodesPage.builders.nodeText(nodeName, operationsNodesPage.noDatabase),
        ).toBeVisible();
        await expect(
          operationsNodesPage.builders.nodeText(nodeName, expectedFault(fault).automation),
        ).toBeVisible();
        await expect(operationsNodesPage.builders.installButton(nodeName)).toBeEnabled();
      });
    },
  );
}

pmmTest(
  'PMM-T00009 - Verify aborting an install rolls back what it installed and frees the node @operations',
  async ({
    operationsAutomationsPage,
    operationsInstallPage,
    operationsInstallTarget,
    operationsNodesPage,
    page,
  }) => {
    const replicaSetName = `${replicaSetPrefix}-abort`;

    await operationsInstallPage.open(operationsInstallTarget.nodeId);
    await operationsInstallPage.install(replicaSetName);

    await pmmTest.step('Abort the install while it installs packages', async () => {
      await expect(
        operationsAutomationsPage.builders.installProgress(
          replicaSetName,
          operationsAutomationsPage.steps.installPackages,
        ),
      ).toBeVisible({ timeout: Timeouts.FIVE_MINUTES });
      await operationsAutomationsPage.builders.abortButton(replicaSetName).click();
      await operationsAutomationsPage.buttons.confirmAbort.click();
    });

    await pmmTest.step('Verify the install rolls back what it installed', async () => {
      await expect(
        operationsAutomationsPage.builders.installStatus(replicaSetName, 'Rolled back'),
      ).toBeVisible({
        timeout: Timeouts.FIVE_MINUTES,
      });
      await expect(
        operationsAutomationsPage.builders.installStep(
          replicaSetName,
          operationsAutomationsPage.steps.removePackages,
          'Succeeded',
        ),
      ).toBeVisible();
    });

    await pmmTest.step('Verify the node is free to install on again', async () => {
      await page.goto(operationsNodesPage.url);
      await expect(
        operationsNodesPage.builders.nodeText(
          operationsInstallTarget.nodeName,
          operationsNodesPage.noDatabase,
        ),
      ).toBeVisible();
      await expect(
        operationsNodesPage.builders.installButton(operationsInstallTarget.nodeName),
      ).toBeEnabled();
    });
  },
);

pmmTest(
  'PMM-T00010 - Verify an install on nodes of different operating systems is refused before it starts, naming each node @operations',
  async ({ operationsApi, operationsInstallPage, operationsMixedOsTargets }) => {
    const replicaSetName = `${replicaSetPrefix}-mixed-os`;

    await operationsInstallPage.open(...operationsMixedOsTargets.map(({ nodeId }) => nodeId));
    await operationsInstallPage.startInstall(replicaSetName);

    await pmmTest.step('Verify the install is refused, naming each node', async () => {
      await expect(operationsInstallPage.elements.startError).toContainText(
        operationsInstallPage.mixedOsRefusal,
      );

      for (const { nodeName } of operationsMixedOsTargets) {
        await expect(operationsInstallPage.builders.startErrorNode(nodeName)).toBeVisible();
      }

      expect(await operationsApi.installs(replicaSetName), 'installs the refusal started').toHaveLength(0);
    });
  },
);

pmmTest(
  "PMM-T00011 - Verify the install form refuses a bad replica set name, PMM's monitoring user and a short or unmatched password, and holds Review until each is fixed @operations",
  async ({ operationsInstallPage, operationsSpareTarget }) => {
    const password = 'e2e-install-form-password';
    const accepted = {
      adminPassword: password,
      adminPasswordConfirmation: password,
      adminUsername: 'om_admin',
      replicaSetName: 'rs0',
    };

    await operationsInstallPage.open(operationsSpareTarget.nodeId);

    await pmmTest.step('Fill the form with values it accepts, entering the password', async () => {
      await operationsInstallPage.inputs.passwordMode.click();
      await operationsInstallPage.buttons.enterPassword.click();

      for (const input of Object.keys(accepted) as (keyof typeof accepted)[]) {
        await operationsInstallPage.inputs[input].fill(accepted[input]);
      }

      await expect(operationsInstallPage.buttons.review).toBeEnabled();
    });

    for (const { error, input, value } of operationsInstallFormRefusals) {
      await pmmTest.step(`Verify the form refuses it: ${error}`, async () => {
        const field = operationsInstallPage.inputs[input];

        await field.fill(value);
        await expect(field).toHaveAccessibleDescription(error);
        await expect(field).toHaveAttribute('aria-invalid', 'true');
        await expect(operationsInstallPage.buttons.review).toBeDisabled();
        await field.fill(accepted[input]);
        await expect(field).toHaveAttribute('aria-invalid', 'false');
        await expect(operationsInstallPage.buttons.review).toBeEnabled();
      });
    }

    await pmmTest.step(
      'Review the form, which lists what was entered, and go back to it unchanged',
      async () => {
        const {
          administrator,
          cluster,
          password: passwordRow,
          replicaSet,
        } = operationsInstallPage.reviewSettings;

        await operationsInstallPage.buttons.review.click();

        for (const [setting, value] of [
          [replicaSet, accepted.replicaSetName],
          [cluster, accepted.replicaSetName],
          [administrator, accepted.adminUsername],
          [passwordRow, operationsInstallPage.passwordEntered],
        ]) {
          await expect(operationsInstallPage.builders.reviewValue(setting, value)).toBeVisible();
        }

        await operationsInstallPage.buttons.back.click();
        await expect(operationsInstallPage.inputs.replicaSetName).toHaveValue(accepted.replicaSetName);
      },
    );
  },
);

pmmTest(
  'PMM-T00012 - Verify the install wizard holds Configure on nodes it cannot install, saying why, and sends an empty selection back to Nodes @operations',
  async ({
    operationsFaultNodes,
    operationsInstallPage,
    operationsNodesPage,
    operationsSpareTarget,
    page,
  }) => {
    const blocked = operationsFaultNodes.find(({ fault }) => fault === 'mongod-present');
    const blockedNodeId = String(blocked?.nodeId ?? '');

    expect(blockedNodeId, 'the mongod-present fault node runs, registered in PMM').not.toBe('');

    await pmmTest.step(
      'Verify a node that is not a target and a second node cannot be configured',
      async () => {
        await page.goto(operationsInstallPage.selectionUrl(blockedNodeId, operationsSpareTarget.nodeId));
        await expect(
          operationsInstallPage.builders.nodeReadiness(String(blocked?.nodeName), 'Not a target'),
        ).toBeVisible();
        await expect(
          operationsInstallPage.builders.nodeReadiness(operationsSpareTarget.nodeName, 'Ready'),
        ).toBeVisible();
        await expect(operationsInstallPage.buttons.configure).toBeDisabled();

        for (const blocker of [
          operationsInstallPage.selectionBlockers.nodeCount(2),
          operationsInstallPage.selectionBlockers.oneNodeBlocked,
        ]) {
          await expect(operationsInstallPage.builders.selectionBlocker(blocker)).toBeVisible();
        }
      },
    );

    await pmmTest.step('Verify an empty selection sends the reader back to Nodes', async () => {
      await page.goto(operationsInstallPage.url);
      await expect(operationsInstallPage.elements.noNodesSelected).toBeVisible();
      await operationsInstallPage.buttons.backToNodes.click();
      await expect(operationsNodesPage.elements.title).toBeVisible();
    });
  },
);
