import { rdsPort } from '@api/management.api';
import pmmTest from '@fixtures/pmmTest';
import MySQLHelper from '@helpers/mysql.helper';
import { rdsInstanceId } from '@helpers/serviceRds.helper';
import { Timeouts } from '@helpers/timeouts';
import { expect } from '@playwright/test';

const serviceName = `rta-rds-${Date.now()}`;
let rds: MySQLHelper | undefined;

// Every step runs even when an earlier one fails, so a failed stop cannot leave the RDS service added.
pmmTest.afterEach(async ({ api }) => {
  const failures: string[] = [];

  const attempt = async (step: string, cleanup: () => Promise<unknown>) => {
    try {
      await cleanup();
    } catch (error) {
      failures.push(`${step}: ${error}`);
    }
  };

  await attempt('stop sessions', () => api.realTimeAnalyticsApi.stopAllSessions());
  await attempt('close connections', async () => rds?.close());
  // addRds names the node after the service; deleting it removes the service and agents too.
  await attempt(`remove ${serviceName}`, () => api.inventoryApi.removeNodesByName([serviceName]));

  if (failures.length > 0) throw new Error(`Cleanup failed:\n${failures.join('\n')}`);
});

pmmTest(
  'PMM-T2888 - Verify Real-Time Analytics shows running statements of an Amazon RDS for MySQL service @instances',
  async ({ api, credentials, grafanaHelper, page, queryAnalytics }) => {
    const { address, password, username } = credentials.rdsMysql84;
    const { rta } = queryAnalytics;
    const queryLabel = 'rta-rds';

    rds = new MySQLHelper({ host: address, password, port: rdsPort, username });
    await grafanaHelper.authorize();

    const { service_id: serviceId } = (
      await api.managementApi.addRds({
        address,
        awsAccessKey: credentials.aws.accessKey,
        awsSecretKey: credentials.aws.secretKey,
        instanceId: rdsInstanceId(address),
        password,
        serviceName,
        username,
      })
    ).rds.mysql;

    await pmmTest.step('Start Real-Time Analytics for the RDS service', async () => {
      await api.realTimeAnalyticsApi.startRealTimeAnalytics(serviceId);
      await page.goto(rta.getUrlWithServices([serviceId]));
    });

    await pmmTest.step('Verify a running statement on RDS is listed with the RDS host', async () => {
      void rds?.simulateLongRunningQuery({ delayMs: Timeouts.THIRTY_SECONDS, queryLabel });
      await rta.setQueryTextFilter(queryLabel);

      await expect(rta.builders.rowByQueryText(queryLabel)).toBeVisible({ timeout: Timeouts.TEN_SECONDS });
      await expect(rta.builders.hostForQueryByText(queryLabel)).toHaveText(serviceName);
    });
  },
);
