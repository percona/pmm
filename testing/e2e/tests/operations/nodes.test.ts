import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';
import { expectedFault } from '@testdata/operationsFaults';
import { replicaSetMembers } from '@helpers/operationsStack';
import { Timeouts } from '@helpers/timeouts';

pmmTest.beforeEach(async ({ grafanaHelper }) => {
  await grafanaHelper.authorizeSession();
});

pmmTest(
  'PMM-T00013 - Verify Nodes offers an install on every node with no database, opening the install wizard on it @operations',
  async ({ operationsInstallPage, operationsInstallTarget, operationsNodesPage, operationsStack, page }) => {
    const targets = operationsStack.installTargets.filter((target) => target.empty);

    await page.goto(operationsNodesPage.url);
    await expect(operationsNodesPage.elements.title).toBeVisible();

    for (const target of targets) {
      await pmmTest.step(`Verify ${target.nodeName}`, async () => {
        await expect(
          operationsNodesPage.builders.nodeText(target.nodeName, operationsNodesPage.noDatabase),
        ).toBeVisible();
        await expect(operationsNodesPage.builders.installButton(target.nodeName)).toBeEnabled();
      });
    }

    await pmmTest.step(
      'Open the install wizard from a node, which reads ready, then cancel back to Nodes',
      async () => {
        const { nodeName } = operationsInstallTarget;

        await operationsNodesPage.builders.installButton(nodeName).click();
        await expect(operationsInstallPage.builders.title(nodeName)).toBeVisible();
        await expect(operationsInstallPage.builders.nodeReadiness(nodeName, 'Ready')).toBeVisible();
        await operationsInstallPage.buttons.cancel.click();
        await expect(operationsNodesPage.elements.title).toBeVisible();
      },
    );
  },
);

pmmTest(
  'PMM-T00014 - Verify Nodes offers an install on a fault node only when its scan passed, and says why not @operations',
  async ({ operationsFaultNodes, operationsNodesPage, page }) => {
    await page.goto(operationsNodesPage.url);
    await expect(operationsNodesPage.elements.title).toBeVisible();

    for (const node of operationsFaultNodes) {
      const expected = expectedFault(node.fault);
      const texts = [
        expected.automation,
        ...(expected.scanFails === 'node'
          ? [operationsNodesPage.scansFailing(String(expected.scanError))]
          : []),
        ...(expected.notReady ? [expected.notReady] : []),
      ];

      await pmmTest.step(`Verify ${node.nodeName}`, async () => {
        for (const text of texts) {
          await expect(operationsNodesPage.builders.nodeText(node.nodeName, text)).toBeVisible();
        }

        await expect(operationsNodesPage.builders.installButton(node.nodeName)).toBeEnabled({
          enabled: expected.automation === 'Ready',
        });
      });
    }
  },
);

pmmTest(
  'PMM-T00015 - Verify Scan on a node, or Scan selected on chosen nodes, in Nodes scans only those nodes and holds only their Scan while it runs, and the scan history shows they answered @operations',
  async ({
    operationsApi,
    operationsAutomationsPage,
    operationsNodesPage,
    operationsSpareTarget,
    operationsStack,
    page,
  }) => {
    const members = replicaSetMembers(operationsStack);
    const [member] = members;
    const [otherMember] = members.filter(({ nodeId }) => nodeId !== member?.nodeId);

    expect(member, 'the stack has a replica set member').toBeDefined();
    expect(otherMember, 'the stack has a replica set member on a second node').toBeDefined();

    const scanId = await pmmTest.step(
      'Scan the member from its row once no other scan runs, and verify only its Scan and Scan all wait',
      async () => {
        await page.goto(operationsNodesPage.url);
        await expect(operationsNodesPage.builders.scanButton(member.nodeName)).toBeEnabled({
          timeout: Timeouts.TEN_MINUTES,
        });

        const scan = await operationsAutomationsPage.startScan(
          operationsNodesPage.builders.scanButton(member.nodeName),
        );

        expect(scan.status, 'PMM Extensions starts the scan').toEqual(200);
        expect(scan.scanId, 'the scan has an id').not.toEqual('');
        await expect(operationsNodesPage.builders.scanButton(member.nodeName)).toBeDisabled();
        await expect(operationsNodesPage.buttons.scanAll).toBeDisabled();
        await expect(operationsNodesPage.builders.scanButton(otherMember.nodeName)).toBeEnabled();

        return scan.scanId;
      },
    );

    await pmmTest.step(
      'Verify the scan history shows a scan of that node alone, which it answered',
      async () => {
        await operationsApi.waitForScan(scanId);
        await page.goto(operationsAutomationsPage.scanUrl(scanId));

        for (const cell of [
          operationsAutomationsPage.builders.expandedScanStatus('Success'),
          operationsAutomationsPage.builders.expandedScanCell(member.nodeId),
          operationsAutomationsPage.builders.expandedScanReach(1),
        ]) {
          await expect(cell).toBeVisible();
        }

        await expect(
          operationsAutomationsPage.builders.scannedNodeAnswered(member.nodeName, 'yes'),
        ).toBeVisible();
        await expect(
          operationsAutomationsPage.builders.scannedNodeService(member.nodeName, member.serviceName),
        ).toBeVisible();
        await expect(
          operationsAutomationsPage.builders.scannedNode(operationsSpareTarget.nodeName),
        ).toHaveCount(0);
      },
    );

    const selectionScanId = await pmmTest.step(
      'Select the member and an empty node, then scan the selection',
      async () => {
        await page.goto(operationsNodesPage.url);
        await expect(operationsNodesPage.builders.scanButton(member.nodeName)).toBeEnabled({
          timeout: Timeouts.TEN_MINUTES,
        });
        await expect(operationsNodesPage.buttons.scanAll).toBeEnabled();
        await operationsNodesPage.selectNodes([member.nodeName, operationsSpareTarget.nodeName]);

        const scan = await operationsAutomationsPage.startScan(operationsNodesPage.buttons.scanSelected);

        expect(scan.status, 'PMM Extensions starts the scan').toEqual(200);
        expect(scan.scanId, 'the scan has an id').not.toEqual('');

        return scan.scanId;
      },
    );

    await pmmTest.step(
      'Verify the scan history shows a scan of the two selected nodes, which both answered',
      async () => {
        await operationsApi.waitForScan(selectionScanId);
        await page.goto(operationsAutomationsPage.scanUrl(selectionScanId));

        await expect(operationsAutomationsPage.builders.expandedScanStatus('Success')).toBeVisible();
        await expect(operationsAutomationsPage.builders.expandedScanReach(2)).toBeVisible();

        for (const nodeName of [member.nodeName, operationsSpareTarget.nodeName]) {
          await expect(operationsAutomationsPage.builders.scannedNodeAnswered(nodeName, 'yes')).toBeVisible();
        }

        await expect(operationsAutomationsPage.builders.scannedNode(otherMember.nodeName)).toHaveCount(0);
      },
    );
  },
);

pmmTest(
  "PMM-T00016 - Verify a node's details on Nodes list the services PMM monitors on it, or say there are none @operations",
  async ({ operationsNodesPage, operationsSpareTarget, operationsStack, page }) => {
    const [member] = replicaSetMembers(operationsStack);

    expect(member, 'the stack has a replica set member').toBeDefined();

    const services = operationsStack.clusters
      .flatMap((cluster) => cluster.members)
      .filter(({ nodeId }) => nodeId === member.nodeId);

    await page.goto(operationsNodesPage.url);

    await pmmTest.step(
      "Verify a replica set member's details list its service with its port and version",
      async () => {
        await operationsNodesPage.builders.expandButton(member.nodeName).click();
        await expect(operationsNodesPage.builders.servicesHeading(services.length)).toBeVisible();
        await expect(
          operationsNodesPage.builders.serviceDetail(member.serviceName, member.port),
        ).toContainText(String(member.mongodbVersion));
        await operationsNodesPage.builders.expandButton(member.nodeName).click();
      },
    );

    await pmmTest.step("Verify an empty node's details say PMM monitors nothing on it", async () => {
      await operationsNodesPage.builders.expandButton(operationsSpareTarget.nodeName).click();
      await expect(operationsNodesPage.builders.servicesHeading(0)).toBeVisible();
      await expect(operationsNodesPage.elements.noServices).toBeVisible();
    });
  },
);

pmmTest(
  'PMM-T00017 - Verify Install MongoDB in Automations opens Nodes on the nodes ready to install, and each Nodes filter keeps only the nodes it names @operations',
  async ({
    operationsAutomationsPage,
    operationsFaultNodes,
    operationsNodesPage,
    operationsSpareTarget,
    operationsStack,
    page,
  }) => {
    const [member] = replicaSetMembers(operationsStack);
    const failingNodes = operationsFaultNodes.filter(
      (node) => expectedFault(node.fault).scanFails === 'node',
    );

    expect(member, 'the stack has a replica set member').toBeDefined();
    expect(failingNodes, 'the stack has fault nodes whose scan fails').not.toHaveLength(0);

    const emptyRow = operationsNodesPage.builders.nodeRow(operationsSpareTarget.nodeName);
    const memberRow = operationsNodesPage.builders.nodeRow(member.nodeName);

    await pmmTest.step(
      'Open Nodes from Install MongoDB in Automations, on the nodes ready to install',
      async () => {
        await page.goto(operationsAutomationsPage.url);
        await operationsAutomationsPage.buttons.installMongoDb.click();
        await expect(operationsNodesPage.elements.title).toBeVisible();
        await expect(emptyRow).toBeVisible();
        await expect(memberRow).toHaveCount(0);

        for (const node of operationsFaultNodes) {
          await expect(
            operationsNodesPage.builders.nodeRow(node.nodeName),
            `${node.nodeName} is listed only when it is ready to install`,
          ).toHaveCount(expectedFault(node.fault).automation === 'Ready' ? 1 : 0);
        }
      },
    );

    await pmmTest.step('Verify Monitored keeps the replica set member and drops the empty node', async () => {
      await operationsNodesPage.builders.filter('Monitored').click();
      await expect(memberRow).toBeVisible();
      await expect(emptyRow).toHaveCount(0);
    });

    await pmmTest.step('Verify the failing count keeps only the nodes whose scans fail', async () => {
      await operationsNodesPage.builders.failingFilter(failingNodes.length).click();
      await expect(memberRow).toHaveCount(0);

      for (const node of failingNodes) {
        await expect(operationsNodesPage.builders.nodeRow(node.nodeName)).toBeVisible();
      }

      await expect(operationsNodesPage.elements.rows).toHaveCount(failingNodes.length);
    });

    await pmmTest.step('Verify All shows every node again', async () => {
      await operationsNodesPage.builders.filter('All').click();
      await expect(memberRow).toBeVisible();
      await expect(emptyRow).toBeVisible();
    });
  },
);

pmmTest(
  'PMM-T00028 - Verify Nodes search keeps a node whose name contains the text, and not one whose name only holds its letters in order @operations',
  async ({ operationsNodesPage, operationsStack, page }) => {
    const [member, ...otherMembers] = replicaSetMembers(operationsStack);

    expect(member, 'the stack has a replica set member').toBeDefined();

    const memberRow = operationsNodesPage.builders.nodeRow(member.nodeName);
    const partOfName = member.nodeName.slice(1);
    const middle = Math.floor(member.nodeName.length / 2);
    const lettersInOrder = member.nodeName.slice(0, middle) + member.nodeName.slice(middle + 1);
    const otherNode = [...otherMembers, ...operationsStack.installTargets].find(
      ({ nodeName }) => !nodeName.includes(partOfName),
    );

    expect(otherNode, `a node whose name does not contain ${partOfName}`).toBeDefined();

    const otherRow = operationsNodesPage.builders.nodeRow(String(otherNode?.nodeName));

    await page.goto(operationsNodesPage.url);
    await expect(otherRow).toBeVisible();
    await operationsNodesPage.buttons.showSearch.click();
    await expect(operationsNodesPage.inputs.search).toBeVisible();

    await pmmTest.step('Verify part of a node name keeps that node', async () => {
      await operationsNodesPage.inputs.search.fill(partOfName);
      await expect(memberRow).toBeVisible();
      await expect(otherRow).toHaveCount(0);
    });

    await pmmTest.step('Verify the name with a letter left out matches nothing', async () => {
      await operationsNodesPage.inputs.search.fill(lettersInOrder);
      await expect(memberRow).toHaveCount(0);
    });
  },
);

pmmTest.describe('Remove a node entry', () => {
  pmmTest.afterEach(async ({ operationsApi, operationsSpareTarget }) => {
    expect(
      (await operationsApi.restoreHost(operationsSpareTarget.nodeId)).automation_eligible,
      'the node is back and can take an install',
    ).toBe(true);
  });

  pmmTest(
    "PMM-T00018 - Verify removing a node's entry drops it from Nodes until Scan all brings it back @operations",
    async ({ operationsNodesPage, operationsSpareTarget: { nodeName }, page }) => {
      await page.goto(operationsNodesPage.url);
      await operationsNodesPage.removeEntry(nodeName);

      await pmmTest.step('Verify the node leaves the list', async () => {
        await expect(operationsNodesPage.builders.removedMessage(nodeName)).toBeVisible();
        await expect(operationsNodesPage.builders.nodeRow(nodeName)).toHaveCount(0);
      });

      await pmmTest.step('Verify Scan all brings the node back with no database', async () => {
        await expect(async () => {
          await operationsNodesPage.buttons.scanAll.click();
          await expect(
            operationsNodesPage.builders.nodeText(nodeName, operationsNodesPage.noDatabase),
          ).toBeVisible({
            timeout: Timeouts.TWO_MINUTES,
          });
        }).toPass({ intervals: [Timeouts.FIFTEEN_SECONDS], timeout: Timeouts.TEN_MINUTES });
      });
    },
  );
});
