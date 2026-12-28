import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';
import { Timeouts } from '@helpers/timeouts';

pmmTest.beforeEach(async ({ api, grafanaHelper, haClusterHelper }) => {
  await grafanaHelper.authorize();
  await haClusterHelper.ensureServing(api.haApi);
});

pmmTest(
  'PMM-T2914 - Verify the Nodes of the pmm-ha-client pods cannot be deleted from the UI or the API @pmm-ha',
  async ({ api, haClusterHelper, nodesPage, page }) => {
    // PMM protects a Node only while its pmm-agent is connected.
    const clientNodes = await pmmTest.step(
      'Wait for every PMM Client pod to connect its pmm-agent',
      async () => {
        const nodeNames = haClusterHelper.clientNodeNames();

        expect(nodeNames.length, 'The pmm-ha chart runs PMM Client pods').toBeGreaterThan(0);

        return await api.inventoryApi.waitForPmmAgentsConnected(nodeNames);
      },
    );

    await page.goto(nodesPage.url);

    for (const { nodeName } of clientNodes) {
      await pmmTest.step(`Verify "${nodeName}" cannot be selected for deletion`, async () => {
        await expect(
          nodesPage.builders.nodeCheckbox(nodeName),
          `"${nodeName}" belongs to a running PMM Client pod, so the Nodes page must not let it be selected`,
        ).toBeDisabled({ timeout: Timeouts.THIRTY_SECONDS });
      });
    }

    for (const { nodeId, nodeName, pmmAgentId } of clientNodes) {
      await pmmTest.step(`Verify the API refuses to remove "${nodeName}"`, async () => {
        const { inventoryApi } = api;
        const nodeRefusal = `Node '${nodeName}' is managed by this PMM deployment`;

        await inventoryApi.verifyRequestRefused(
          await inventoryApi.requestNodeRemoval(nodeId, true),
          400,
          nodeRefusal,
        );
        await inventoryApi.verifyRequestRefused(
          await inventoryApi.requestNodeUnregistration(nodeId, true),
          400,
          nodeRefusal,
        );
        await inventoryApi.verifyRequestRefused(
          await inventoryApi.requestAgentRemoval(pmmAgentId, true),
          400,
          `pmm-agent runs on Node '${nodeName}', which is managed by this PMM deployment`,
        );
      });
    }
  },
);
