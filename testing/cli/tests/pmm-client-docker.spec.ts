import { expect, requirePmmClient, test } from '@helpers/test';
import * as cli from '@helpers/cli-helper';
import { getPmmAdminMinorVersion } from '@helpers/pmm-admin';
import { clientDockerImage, dockerImage } from '@root/helpers/constants';

test.describe('PMM Client Docker CLI tests', { tag: '@client-docker' }, () => {
  test.use({ pmmClientContainer: 'pmm-client-1' });

  let iptablesCleanup: number | undefined;
  let adminVersion: number;

  test.afterEach(async () => {
    if (!iptablesCleanup) {
      return;
    }
    const pid = iptablesCleanup;
    await cli.exec(`sudo nsenter -t ${pid} -n iptables -F INPUT 2>/dev/null || true`);
    await cli.exec(`sudo nsenter -t ${pid} -n iptables -F OUTPUT 2>/dev/null || true`);
    iptablesCleanup = undefined;
  });

  test.beforeAll(async ({}) => {
    const startCommand = `DOCKER_VERSION=${dockerImage} CLIENT_DOCKER_VERSION=${clientDockerImage} docker compose -f test-setup/docker-compose-pmm-client.yaml up -d`;
    await cli.exec(startCommand);
    await expect(async () => {
      const status = await cli.exec('docker exec pmm-client-1 pmm-admin status');
      // A disconnected agent still exits 0 and prints "Connected : false".
      expect(status.stdout).toMatch(/Connected\s+:\s+true/);
    }, { message: `"${startCommand}" failed to start.\nLogs:${(await cli.exec('docker logs pmm-server-1')).stdout}` }).toPass({
      timeout: 60_000,
      intervals: [2_000],
    });
    await (await cli.exec('docker exec pmm-client-1 pmm-admin add mysql --username=pmm --password=pmm-pass --service-name=ps-8.0 --query-source=perfschema --host=ps-1 --port=3306 --server-url=https://admin:admin@pmm-server-1:8443 --server-insecure-tls=true')).assertSuccess();
    await (await cli.exec('docker exec pmm-client-1 pmm-admin add postgresql --query-source=pgstatements --username=pmm --password=pmm-pass --service-name=pdpgsql-1 --host=pdpgsql-1 --port=5432 --server-url=https://admin:admin@pmm-server-1:8443 --server-insecure-tls=true')).assertSuccess();
    await (await cli.exec('docker exec pmm-client-1 pmm-admin add mongodb --username=pmm --password=pmm-pass --service-name=mongodb-7.0  --host=psmdb-1 --port=27017 --server-url=https://admin:admin@pmm-server-1:8443 --server-insecure-tls=true')).assertSuccess();
    adminVersion = await getPmmAdminMinorVersion('pmm-client-1');
  });

  /**
   * @link https://github.com/percona/pmm-qa/blob/main/pmm-tests/pmm-2-0-bats-tests/pmm-client-docker-tests.bats#L6
   */
  test('run pmm-admin list on pmm-client docker container', async ({}) => {
    // The compose stack starts a second PMM Server beside the job's own; on a
    // busy runner its agents can take over two minutes to leave UNKNOWN.
    test.setTimeout(300_000);
    await expect(async () => {
      const raw = (await cli.exec('docker exec pmm-client-1 pmm-admin list --json')).stdout;
      const output = JSON.parse(raw);
      const mysqlServicePresent = output.service.some((service: { service_name: string }) => service.service_name === 'ps-8.0');
      const postgresqlServicePresent = output.service.some((service: { service_name: string }) => service.service_name === 'pdpgsql-1');
      const mongodbServicePresent = output.service.some((service: { service_name: string }) => service.service_name === 'mongodb-7.0');
      const unknownAgentStatus = output.agent.some((agent: { status: string }) => agent.status.toLowerCase().includes('unknown'));

      expect(mysqlServicePresent, `ps-8.0 missing from pmm-admin list:\n${raw}`).toBeTruthy();
      expect(postgresqlServicePresent, `pdpgsql-1 missing from pmm-admin list:\n${raw}`).toBeTruthy();
      expect(mongodbServicePresent, `mongodb-7.0 missing from pmm-admin list:\n${raw}`).toBeTruthy();
      expect(unknownAgentStatus, `An agent is still UNKNOWN:\n${raw}`).toBeFalsy();
    }).toPass({
      timeout: 240_000,
      intervals: [2_000],
    });
  });

  /**
   * @link https://github.com/percona/pmm-qa/blob/main/pmm-tests/pmm-2-0-bats-tests/pmm-client-docker-tests.bats#L17
   */
  test('run pmm-admin add mysql with default options', async ({}) => {
    const output = await cli.exec('docker exec pmm-client-1 pmm-admin add mysql --username=pmm --password=pmm-pass --service-name=ps8.0_2  --host=ps-1 --port=3306 --server-url=https://admin:admin@pmm-server-1:8443 --server-insecure-tls=true');
    await output.assertSuccess();
    await output.outContains('MySQL Service added.');
    await output.outContains('ps8.0_2');
  });

  /**
   * @link https://github.com/percona/pmm-qa/blob/main/pmm-tests/pmm-2-0-bats-tests/pmm-client-docker-tests.bats#L25
   */
  test('run pmm-admin remove mysql', async ({}) => {
    const output = await cli.exec('docker exec pmm-client-1 pmm-admin remove mysql ps8.0_2');
    await output.assertSuccess();
    await output.outContains('Service removed.');
  });

  /**
   * @link https://github.com/percona/pmm-qa/blob/main/pmm-tests/pmm-2-0-bats-tests/pmm-client-docker-tests.bats#L32
   */
  test('run pmm-admin add mongodb with default options', async ({}) => {
    const output = await cli.exec('docker exec pmm-client-1 pmm-admin add mongodb --username=pmm --password=pmm-pass --service-name=mongodb-7.0_2  --host=psmdb-1 --port=27017 --server-url=https://admin:admin@pmm-server-1:8443 --server-insecure-tls=true');
    await output.assertSuccess();
    await output.outContains('MongoDB Service added.');
    await output.outContains('mongodb-7.0_2');
  });

  /**
   * @link https://github.com/percona/pmm-qa/blob/main/pmm-tests/pmm-2-0-bats-tests/pmm-client-docker-tests.bats#L40
   */
  test('run pmm-admin remove mongodb', async ({}) => {
    const output = await cli.exec('docker exec pmm-client-1 pmm-admin remove mongodb mongodb-7.0_2');
    await output.assertSuccess();
    await output.outContains('Service removed.');
  });

  /**
   * @link https://github.com/percona/pmm-qa/blob/main/pmm-tests/pmm-2-0-bats-tests/pmm-client-docker-tests.bats#L47
   */
  test('run pmm-admin add postgresql with default options', async ({}) => {
    const output = await cli.exec('docker exec pmm-client-1 pmm-admin add postgresql --username=pmm --password=pmm-pass --service-name=postgres-16_2  --host=pdpgsql-1 --port=5432 --server-url=https://admin:admin@pmm-server-1:8443 --server-insecure-tls=true');
    await output.assertSuccess();
    await output.outContains('PostgreSQL Service added.');
    await output.outContains('postgres-16_2');
  });

  /**
   * @link https://github.com/percona/pmm-qa/blob/main/pmm-tests/pmm-2-0-bats-tests/pmm-client-docker-tests.bats#L55
   */
  test('run pmm-admin remove postgresql', async ({}) => {
    const output = await cli.exec('docker exec pmm-client-1 pmm-admin remove postgresql postgres-16_2');
    await output.assertSuccess();
    await output.outContains('Service removed.');
  });

  test('PMM-T00004 - Verify otelcol is shipped with PMM Client', async ({}) => {
    await requirePmmClient('pmm-client-1', '3.13.1');
    const output = await cli.exec('docker exec pmm-client-1 /usr/local/percona/pmm/tools/otelcol --version');
    await output.assertSuccess();
    expect(output.stdout).toMatch(/otelcol version \d+\.\d+\.\d+/);
  });

  test('@PMM-T2255 pmm-agent reconnects after bilateral iptables DROP', async () => {
    test.skip(adminVersion < 9, 'This test is relevant for pmm-client version 3.9.0 and above');
    test.setTimeout(180_000);
    const client = 'pmm-client-1';

    const serverIp = (await cli.exec(`docker exec ${client} getent hosts pmm-server-1 | awk '{print $1}'`)).stdout.trim();
    const pid = parseInt((await cli.exec(`docker inspect -f '{{.State.Pid}}' ${client}`)).stdout.trim(), 10);
    const conn = (await cli.exec(
      `sudo nsenter -t ${pid} -n ss -tapn 2>/dev/null | grep pmm-agent | grep '${serverIp}:8443' | grep ESTAB | head -1`,
    )).stdout.match(/(\d+\.\d+\.\d+\.\d+):(\d+)\s+(\d+\.\d+\.\d+\.\d+):8443/);
    const clientIp = conn?.[1];
    const sourcePort = conn?.[2];
    expect(sourcePort, 'pmm-agent should have an established connection to the server').toBeTruthy();

    await cli.exec(
      `sudo nsenter -t ${pid} -n iptables -A OUTPUT -p tcp -d ${serverIp} --dport=8443 -s ${clientIp} --sport=${sourcePort} -j DROP`,
    );
    await cli.exec(
      `sudo nsenter -t ${pid} -n iptables -A INPUT -p tcp -s ${serverIp} --sport=8443 -d ${clientIp} --dport=${sourcePort} -j DROP`,
    );
    iptablesCleanup = pid;

    await expect(async () => {
      const list = await cli.exec(`docker exec ${client} pmm-admin list`);
      await list.assertSuccess();
      await list.outContains('pmm_agent');
      await list.outContains('Connected');
      const port = (await cli.exec(
        `sudo nsenter -t ${pid} -n ss -tapn 2>/dev/null | grep pmm-agent | grep '${serverIp}:8443' | grep ESTAB | head -1`,
      )).stdout.match(/(\d+\.\d+\.\d+\.\d+):(\d+)\s+(\d+\.\d+\.\d+\.\d+):8443/)?.[2];
      expect(port, 'pmm-agent should use a new TCP source port').not.toBe(sourcePort);
    }).toPass({ timeout: 90_000, intervals: [5_000] });
  });
});

test.describe('-promscrape.maxScapeSize tests', { tag: '@client-docker' }, () => {
  const defaultScrapeSize = '64';

  test.beforeAll(async () => {
    await (await cli.exec(`DOCKER_VERSION=${dockerImage} CLIENT_DOCKER_VERSION=${clientDockerImage} docker compose -f test-setup/docker-compose-scrape-intervals.yml up -d`)).assertSuccess();
    await expect(async () => {
      const status = await cli.exec('docker exec pmm-client-scrape-interval pmm-admin status');
      await status.assertSuccess();
    }).toPass({
      timeout: 60_000,
      intervals: [2_000],
    });
  });

  test.afterAll(async () => {
    await (await cli.exec('docker compose -f test-setup/docker-compose-scrape-intervals.yml down')).assertSuccess();
  });

  test('@PMM-T1664 Verify default value for vm_agents -promscrape.maxScapeSize parameter pmm-client container', async ({}) => {
    await test.step('verify client docker logs for default value', async () => {
      await cli.exec('sleep 10');
      const scrapeSizeLog = await cli.exec('docker logs pmm-client-scrape-interval 2>&1 | grep \'promscrape.maxScrapeSize.*vm_agent\' | tail -1');
      await scrapeSizeLog.outContains(`promscrape.maxScrapeSize=\\"${defaultScrapeSize}MiB\\"`);
    });
  });

  test('@PMM-T1664 Verify default value for vm_agents -promscrape.maxScapeSize parameter local pmm-client', async ({}) => {
    await test.step('verify variables from binary for VMAGENT_promscrape_maxScrapeSize value', async () => {
      await cli.exec('sleep 10');
      await (await cli.exec('sudo pmm-admin config --force \'--server-url=https://admin:admin@0.0.0.0:1443\' --server-insecure-tls 127.0.0.1')).assertSuccess();
      await expect(async () => {
        const vmAgentOpts = await cli.exec('sudo cat /proc/$(pgrep -x vmagent | tail -n1)/environ --show-nonprinting');
        await vmAgentOpts.outContains(`VMAGENT_promscrape_maxScrapeSize=${defaultScrapeSize}MiB`);
      }).toPass({
        timeout: 60_000,
        intervals: [5_000],
      });
    });
  });

  test('@PMM-T1665 Verify custom value for vm_agents -promscrape.maxScapeSize parameter local pmm-client', async ({}) => {
    await test.step('verify variables from binary for VMAGENT_promscrape_maxScrapeSize value', async () => {
      await cli.exec('sleep 10');
      await (await cli.exec('sudo pmm-admin config --force \'--server-url=https://admin:admin@0.0.0.0:2443\' --server-insecure-tls 127.0.0.1')).assertSuccess();
      await expect(async () => {
        const vmAgentOpts = await cli.exec('sudo cat /proc/$(pgrep -x vmagent | tail -n1)/environ --show-nonprinting');
        await vmAgentOpts.outContains('VMAGENT_promscrape_maxScrapeSize=128MiB');
      }).toPass({
        timeout: 60_000,
        intervals: [5_000],
      });
    });
  });

  test('@PMM-T2056 Verify VMagent variable is passing from PMM server to clients', async ({}) => {
    await test.step('verify variables from binary for VMAGENT_remoteWrite_maxDiskUsagePerURL value', async () => {
      await cli.exec('sleep 10');
      await (await cli.exec('sudo pmm-admin config --force \'--server-url=https://admin:admin@0.0.0.0:2443\' --server-insecure-tls 127.0.0.1')).assertSuccess();

      await expect(async () => {
        const vmAgentOpts = await cli.exec('sudo cat /proc/$(pgrep -x vmagent | tail -n1)/environ --show-nonprinting');
        await vmAgentOpts.outContains('VMAGENT_remoteWrite_maxDiskUsagePerURL=52428800');
      }).toPass({
        timeout: 60_000,
        intervals: [5_000],
      });
    });
  });

  test('Verify pt summary for mysql mongodb and pgsql', async ({}) => {
    await test.step('Verify pt summary returns correct exit code', async () => {
      const ptMysqlSummary = await cli.exec('docker exec pmm-client-1 /usr/local/percona/pmm/tools/pt-mysql-summary --version');
      await ptMysqlSummary.assertSuccess();

      const ptPgSummary = await cli.exec('docker exec pmm-client-1 /usr/local/percona/pmm/tools/pt-pg-summary --version');
      await ptPgSummary.assertSuccess();

      const ptMongoDbSummary = await cli.exec('docker exec pmm-client-1 /usr/local/percona/pmm/tools/pt-mongodb-summary --version');
      await ptMongoDbSummary.assertSuccess();
    });
  });
});
