import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';
import { Timeouts } from '@helpers/timeouts';

pmmTest.beforeEach(async ({ api, grafanaHelper, haClusterHelper }) => {
  await grafanaHelper.authorize();
  await haClusterHelper.ensureServing(api.haApi);
});

pmmTest(
  'PMM-T00001 + PMM-T00002 - Verify a follower replica System Summary names the replica its pmm-agent is connected to, Verify it names the new leader after a leader failover @pmm-ha',
  async ({ api, dashboard, haClusterHelper }) => {
    const podNames = haClusterHelper.podNames();

    expect(podNames.length, 'HA runs more than one PMM Server pod').toBeGreaterThan(1);

    const leader = haClusterHelper.leaderFromPods(podNames);

    await dashboard.verifyHaSystemSummaries(
      leader,
      await haClusterHelper.pmmAgentConnections(api, leader, podNames),
    );

    const { connections, newLeader } = await pmmTest.step(
      `Restart the leader pod "${leader}" and wait for its pmm-agent to reconnect`,
      async () => {
        const elected = await haClusterHelper.failoverFrom(api.haApi, leader);

        return {
          connections: await haClusterHelper.pmmAgentConnections(
            api,
            elected,
            podNames,
            Timeouts.FIVE_MINUTES,
          ),
          newLeader: elected,
        };
      },
    );

    expect(
      haClusterHelper.leaderFromPods(),
      `"${newLeader}" must still lead once "${leader}" rejoins`,
    ).toEqual(newLeader);

    await dashboard.verifyHaSystemSummaries(newLeader, connections);
  },
);
