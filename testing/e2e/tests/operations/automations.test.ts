import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';
import { Timeouts } from '@helpers/timeouts';
import { expectedFault } from '@testdata/operationsFaults';
import { replicaSetMembers } from '@helpers/operationsStack';

pmmTest.beforeEach(async ({ grafanaHelper }) => {
  await grafanaHelper.authorizeSession();
});

pmmTest(
  'PMM-T00003 - Verify a scan of every node started from Automations reaches every node but the failing fault nodes, node by node @operations',
  async ({ operationsApi, operationsAutomationsPage, operationsStack, page }) => {
    pmmTest.setTimeout(Timeouts.THIRTY_MINUTES);

    const scanId = await pmmTest.step('Scan every node from the scan history', async () => {
      let scan = { scanId: '', status: 0 };

      await page.goto(operationsAutomationsPage.url);
      await operationsAutomationsPage.buttons.scansTab.click();
      await expect(async () => {
        scan = await operationsAutomationsPage.startScan(operationsAutomationsPage.buttons.scanAllNodes);
        expect(scan.status, 'PMM Extensions starts the scan once no other scan runs').toEqual(200);
      }).toPass({ intervals: [Timeouts.FIFTEEN_SECONDS], timeout: Timeouts.FIVE_MINUTES });

      return scan.scanId;
    });

    await operationsApi.waitForScan(scanId);

    const failures = operationsStack.faultNodes.map((node) => expectedFault(node.fault).scanFails);
    const failingNodes = failures.filter((scanFails) => scanFails === 'node').length;
    const failingServices = failures.filter((scanFails) => scanFails === 'service').length;
    const members = operationsStack.clusters.flatMap((cluster) => cluster.members);

    expect(members, 'the stack has cluster members').not.toHaveLength(0);

    const scannedNodes: { nodeName: string; scanFails?: 'node' | 'service' }[] = [
      ...members.map((member) => ({ nodeName: member.nodeName })),
      ...operationsStack.installTargets.map((node) => ({ nodeName: node.nodeName })),
      ...operationsStack.faultNodes.map((node) => ({
        nodeName: node.nodeName,
        scanFails: expectedFault(node.fault).scanFails,
      })),
    ];

    await pmmTest.step(
      'Verify the scan reaches every node but the failing fault nodes, node by node',
      async () => {
        await page.goto(operationsAutomationsPage.scanUrl(scanId));
        await expect(
          operationsAutomationsPage.builders.expandedScanStatus(
            failingNodes + failingServices > 0 ? 'Partial' : 'Success',
          ),
        ).toBeVisible();

        for (const { nodeName, scanFails } of scannedNodes) {
          await expect(
            operationsAutomationsPage.builders.scannedNodeAnswered(
              nodeName,
              scanFails === 'node' ? 'no' : 'yes',
            ),
            `${nodeName} answered the scan unless its fault breaks the scan`,
          ).toBeVisible();
          await expect(
            operationsAutomationsPage.builders.scannedNodeUnansweredServices(nodeName),
            `services on ${nodeName} that did not answer`,
          ).toHaveCount(scanFails === 'service' ? 1 : 0);
        }

        for (const member of members) {
          await expect(
            operationsAutomationsPage.builders.scannedNodeService(member.nodeName, member.serviceName),
          ).toBeVisible();
        }
      },
    );
  },
);

pmmTest(
  'PMM-T00004 - Verify each node the latest scan failed on links from the scan history to its row on Nodes, which says why @operations',
  async ({ operationsAutomationsPage, operationsFaultNodes, operationsNodesPage, operationsStack, page }) => {
    const failingNodes = operationsFaultNodes.filter(
      (node) => expectedFault(node.fault).scanFails === 'node',
    );
    const [followed] = failingNodes;
    const [member] = replicaSetMembers(operationsStack);

    expect(followed, 'the stack has a fault node whose scan fails').toBeDefined();
    expect(member, 'the stack has a replica set member').toBeDefined();

    await pmmTest.step('Verify the latest scan of every node names each node it failed on', async () => {
      await page.goto(operationsAutomationsPage.url);
      await operationsAutomationsPage.buttons.scansTab.click();

      for (const node of failingNodes) {
        await expect(
          operationsAutomationsPage.builders.latestFullScanFailingNode(node.nodeName),
        ).toBeVisible();
      }
    });

    await pmmTest.step(
      'Follow a failing node to Nodes, which shows only its row and why its scans fail',
      async () => {
        await operationsAutomationsPage.builders.latestFullScanFailingNode(followed.nodeName).click();
        await expect(operationsNodesPage.elements.title).toBeVisible();
        await expect(
          operationsNodesPage.builders.nodeText(
            followed.nodeName,
            operationsNodesPage.scansFailing(String(expectedFault(followed.fault).scanError)),
          ),
        ).toBeVisible();
        await expect(operationsNodesPage.builders.nodeRow(member.nodeName)).toHaveCount(0);
      },
    );

    await pmmTest.step(
      'Expand the node to read its scan error, then open the scan that failed, which the node did not answer',
      async () => {
        await operationsNodesPage.builders.expandButton(followed.nodeName).click();
        await expect(
          operationsNodesPage.builders.scanFailure(String(expectedFault(followed.fault).scanError)),
        ).toBeVisible();
        await expect(operationsNodesPage.elements.scanError).not.toBeEmpty();
        await operationsNodesPage.buttons.openFailedScan.click();
        await expect(
          operationsAutomationsPage.builders.scannedNodeAnswered(followed.nodeName, 'no'),
        ).toBeVisible();
      },
    );
  },
);

pmmTest(
  'PMM-T00023 - Verify a scan that joins an open group in the scan history leaves the group open @operations',
  async ({ operationsApi, operationsAutomationsPage, operationsStack, page }) => {
    const [member] = replicaSetMembers(operationsStack);

    expect(member, 'the stack has a replica set member').toBeDefined();

    let scanId = await operationsApi.triggerScan([member.nodeId]);

    await operationsApi.waitForScan(scanId);

    await pmmTest.step('Verify a second scan of that node joins the group and leaves it open', async () => {
      await expect(async () => {
        await page.goto(operationsAutomationsPage.scanUrl(scanId));
        await expect(
          operationsAutomationsPage.builders.scannedNodeAnswered(member.nodeName, 'yes'),
        ).toBeVisible();

        const groupSize = await operationsAutomationsPage.expandedScanGroupSize();

        expect(groupSize, 'the scans in the open group').not.toBeNaN();

        scanId = await operationsApi.triggerScan([member.nodeId]);
        await operationsApi.waitForScan(scanId);
        await expect(operationsAutomationsPage.elements.expandedScanGroup).toHaveText(
          operationsAutomationsPage.scanGroupSize(groupSize + 1),
          { timeout: Timeouts.TWO_MINUTES },
        );
      }).toPass({ timeout: Timeouts.TEN_MINUTES });
      await expect(
        operationsAutomationsPage.builders.scannedNodeAnswered(member.nodeName, 'yes'),
      ).toBeVisible();
    });
  },
);
