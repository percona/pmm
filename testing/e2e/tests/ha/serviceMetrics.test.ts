import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';
import { Timeouts } from '@helpers/timeouts';
import { clickHouseKeeperReplicas, defaultReplicas } from '@helpers/haCluster.helper';

const monitoredServices = [
  {
    // clickhouse.cluster.shards * clickhouse.cluster.replicas server pods plus
    // clickhouse.keeper.replicasCount keeper pods, all of which export the metric.
    expectedSources: defaultReplicas + clickHouseKeeperReplicas,
    groupBy: 'pod',
    metric: 'ClickHouseAsyncMetrics_AsynchronousMetricsUpdateInterval',
    name: 'ClickHouse',
  },
  {
    expectedSources: defaultReplicas,
    groupBy: 'service_name',
    // PMM HA's own PostgreSQL only; a monitored PostgreSQL client exports the same metric.
    metric: 'pg_exporter_scrapes_total{service_name=~".+-pmm-ha-pg-db-instance[0-9]+-.+"}',
    name: 'PostgreSQL',
  },
  { expectedSources: defaultReplicas, groupBy: 'pod', metric: 'vm_vminsert_conns', name: 'VictoriaMetrics' },
  {
    expectedSources: defaultReplicas,
    groupBy: 'pod',
    metric: 'haproxy_backend_active_servers',
    name: 'HAProxy',
  },
];
const sourceCount = (metric: string, groupBy: string) => `count(count by (${groupBy}) (${metric}))`;

pmmTest.beforeEach(async ({ api, grafanaHelper, haClusterHelper }) => {
  await grafanaHelper.authorize();
  await haClusterHelper.ensureServing(api.haApi);
  await haClusterHelper.ensurePgDbMonitored(api);
});

pmmTest(
  'PMM-T2108 - Verify service metrics are collected after a leader switchover @pmm-ha',
  async ({ api, haClusterHelper }) => {
    for (const service of monitoredServices) {
      await pmmTest.step(
        `Verify "${service.metric}" is reported by all ${service.expectedSources} ${service.name} sources`,
        async () => {
          await expect(async () => {
            expect(
              await api.prometheusApi.instantQueryValue(sourceCount(service.metric, service.groupBy)),
            ).toEqual(service.expectedSources);
          }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout: Timeouts.FIVE_MINUTES });
        },
      );
    }

    const switchoverAt = await pmmTest.step('Switch the leader to another node', async () => {
      await haClusterHelper.failoverLeader(api.haApi);

      return await api.prometheusApi.waitForServerTime();
    });

    for (const service of monitoredServices) {
      await pmmTest.step(`Verify ${service.name} metrics are collected after the switchover`, async () => {
        await expect(async () => {
          expect(
            await api.prometheusApi.instantQueryValue(sourceCount(service.metric, service.groupBy)),
          ).toEqual(service.expectedSources);

          expect(
            await api.prometheusApi.instantQueryValue(`min(timestamp(${service.metric}))`),
          ).toBeGreaterThan(switchoverAt);
        }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout: Timeouts.FIVE_MINUTES });
      });
    }
  },
);
