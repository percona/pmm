import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';
import { Timeouts } from '@helpers/timeouts';
import { replicaSetMembers } from '@helpers/operationsStack';
import { expectedFault } from '@testdata/operationsFaults';

pmmTest.beforeEach(async ({ grafanaHelper }) => {
  await grafanaHelper.authorizeSession();
});

pmmTest(
  'PMM-T00005 - Verify Fleet refreshes on demand and shows every cluster healthy and every replica set member in its member state and MongoDB version @operations',
  async ({ operationsFleetPage, operationsStack, page }) => {
    const members = replicaSetMembers(operationsStack);

    expect(members, 'the stack has replica set members').not.toHaveLength(0);
    expect(
      operationsStack.clusters.map((cluster) => cluster.mongodbVersion),
      'every cluster runs a known MongoDB version',
    ).not.toContain(null);

    for (const cluster of operationsStack.clusters.filter(({ kind }) => kind === 'replicaset')) {
      expect(
        cluster.members.filter(({ role }) => role === 'primary'),
        `${cluster.name} has one primary in the topology`,
      ).toHaveLength(1);
    }

    await pmmTest.step('Refresh Fleet and wait until it says it is updated', async () => {
      await page.goto(operationsFleetPage.url);
      await expect(async () => {
        await operationsFleetPage.buttons.refresh.click();
        await expect(operationsFleetPage.messages.fleetUpdated).toBeVisible({
          timeout: Timeouts.TEN_SECONDS,
        });
      }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout: Timeouts.TWO_MINUTES });
    });

    await pmmTest.step('Unfold every cluster', async () => {
      await expect(operationsFleetPage.elements.clusterRows).not.toHaveCount(0);
      await operationsFleetPage.buttons.expandAll.click();
    });

    for (const cluster of operationsStack.clusters) {
      const type = operationsFleetPage.clusterTypeLabels[cluster.kind];
      const up = `${cluster.members.length}/${cluster.members.length}`;

      await pmmTest.step(`Verify ${cluster.name}`, async () => {
        await expect(
          operationsFleetPage.builders.clusterCell(
            cluster.name,
            type,
            operationsFleetPage.statusLabels.healthy,
          ),
        ).toBeVisible();
        await expect(operationsFleetPage.builders.clusterCell(cluster.name, type, up)).toBeVisible();
      });
    }

    for (const cluster of operationsStack.clusters.filter(({ kind }) => kind === 'replicaset')) {
      for (const member of cluster.members) {
        const serviceName = member.serviceName;
        const process =
          member.role === 'arbiter'
            ? operationsFleetPage.processLabels.arbiter
            : operationsFleetPage.processLabels.mongod;

        await pmmTest.step(`Verify ${serviceName}`, async () => {
          for (const text of [member.role.toUpperCase(), process, String(cluster.mongodbVersion)]) {
            await expect(operationsFleetPage.builders.memberCell(serviceName, text)).toBeVisible();
          }
        });
      }
    }
  },
);

pmmTest(
  "PMM-T00006 - Verify Fleet Services lists every replica set member up, and a member's details say where it runs and what it is @operations",
  async ({ operationsFleetPage, operationsStack, page }) => {
    const replicaSets = operationsStack.clusters.filter((cluster) => cluster.kind === 'replicaset');

    expect(replicaSets, 'the stack has replica sets').not.toHaveLength(0);

    await page.goto(operationsFleetPage.url);
    await operationsFleetPage.buttons.servicesTab.click();

    for (const cluster of replicaSets) {
      for (const member of cluster.members) {
        const serviceName = member.serviceName;
        const memberState = member.role.toUpperCase();

        await pmmTest.step(`Verify ${serviceName}`, async () => {
          expect(member.endpoint, `the address ${serviceName}'s replica set knows it by`).not.toBeNull();
          await expect(
            operationsFleetPage.builders.memberCell(serviceName, operationsFleetPage.statusLabels.up),
          ).toBeVisible();
          await operationsFleetPage.builders.memberCell(serviceName, memberState).click();

          for (const [label, value] of Object.entries({
            Cluster: cluster.name,
            Endpoint: String(member.endpoint),
            'Member state': memberState,
            Node: member.nodeName,
            'Replication set': String(member.replicaSet),
            Version: String(cluster.mongodbVersion),
          })) {
            await expect(operationsFleetPage.builders.serviceDetail(serviceName, label)).toHaveText(value);
          }

          await operationsFleetPage.buttons.closeServiceDetails.click();
          await expect(operationsFleetPage.builders.serviceDetails(serviceName)).toBeHidden();
        });
      }
    }
  },
);

pmmTest(
  'PMM-T00007 - Verify Fleet Services shows each fault database as PMM and the scan sees it, and keeps only those failing a scan on demand, each saying why @operations',
  async ({ operationsAutomationsPage, operationsFaultNodes, operationsFleetPage, page }) => {
    const databases = operationsFaultNodes.filter((node) => expectedFault(node.fault).serviceStatus);
    const failing = databases.filter((node) => expectedFault(node.fault).scanFails === 'service');
    const answering = databases.filter((node) => !expectedFault(node.fault).scanFails);

    expect(databases, 'a fault database node runs beside the other fault nodes').not.toHaveLength(0);
    expect(
      databases.filter(({ serviceName }) => serviceName === null).map(({ nodeName }) => nodeName),
      'fault database nodes without a MongoDB service in PMM',
    ).toEqual([]);
    expect(failing, 'a fault database fails its scan').not.toHaveLength(0);
    expect(answering, 'a fault database answers its scan').not.toHaveLength(0);

    await page.goto(operationsFleetPage.url);
    await operationsFleetPage.buttons.servicesTab.click();

    for (const node of databases) {
      const { scanError, serviceStatus } = expectedFault(node.fault);
      const texts = [serviceStatus, scanError].filter((text) => text !== undefined);

      await pmmTest.step(`Verify ${String(node.serviceName)}`, async () => {
        for (const text of texts) {
          await expect(operationsFleetPage.builders.memberText(String(node.serviceName), text)).toBeVisible();
        }
      });
    }

    await pmmTest.step('Keep only the services failing a scan', async () => {
      await operationsFleetPage.buttons.failingFilter.click();

      for (const node of failing) {
        await expect(operationsFleetPage.builders.memberRow(String(node.serviceName))).toBeVisible();
      }

      for (const node of answering) {
        await expect(operationsFleetPage.builders.memberRow(String(node.serviceName))).toHaveCount(0);
      }
    });

    await pmmTest.step(
      'Open a failing database, whose details say why and link to the scan that failed',
      async () => {
        const [{ fault, nodeName, serviceName }] = failing;
        const scanError = String(expectedFault(fault).scanError);

        await operationsFleetPage.builders.memberText(String(serviceName), scanError).click();
        await expect(
          operationsFleetPage.builders.serviceScanFailure(String(serviceName), scanError),
        ).toBeVisible();
        await operationsFleetPage.builders.serviceOpenFailedScan(String(serviceName)).click();
        await expect(operationsAutomationsPage.builders.scannedNodeUnansweredServices(nodeName)).toHaveCount(
          1,
        );
      },
    );
  },
);
