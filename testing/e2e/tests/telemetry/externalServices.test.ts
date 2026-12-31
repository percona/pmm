import Api from '@api/api';
import pmmTest from '@fixtures/pmmTest';
import CliHelper from '@helpers/cli.helper';
import DockerHelper from '@helpers/docker.helper';
import TelemetryHelper, { TelemetryCapture } from '@helpers/telemetry.helper';
import { Timeouts } from '@helpers/timeouts';
import { APIRequestContext, expect } from '@playwright/test';

const adminPassword = process.env.ADMIN_PASSWORD || 'admin';
const dockerVersion = process.env.DOCKER_VERSION || 'perconalab/pmm-server:3-dev-latest';
// The registered node types the node-type keys keep; any other value is reported as other, a missing one as none.
const nodeTypes = ['generic', 'container', 'remote', 'remote_rds', 'remote_azure_database', 'other', 'none'];
const nodeTypeKeys = [
  'haproxy_node_type',
  'mongodb_node_type',
  'mysql_node_type',
  'postgresql_node_type',
  'proxysql_node_type',
  'valkey_redis_node_type',
];
// The technologies external_services detects, then other.
const technologies = [
  'mysql',
  'postgresql',
  'mongodb',
  'valkey_redis',
  'proxysql',
  'haproxy',
  'clickhouse',
  'kafka',
  'elasticsearch',
  'opensearch',
  'cassandra',
  'sqlserver',
  'oracle',
  'memcached',
  'pgbouncer',
  'node',
  'blackbox',
  'jvm',
  'other',
];

// Every test needs the setup of beforeAll, and the last one stops an exporter.
pmmTest.describe.configure({ mode: 'default' });

pmmTest.describe('PMM Server node type and external services telemetry', () => {
  const container = 'pmm-server-external-services-telemetry';
  const port = 462;
  const cliHelper = new CliHelper();
  const dockerHelper = new DockerHelper(cliHelper);
  const telemetry = new TelemetryHelper(cliHelper, container);
  const mysqlRemote = 'telemetry-mysql-remote';
  const mysqlLabelled = 'telemetry-mysql-labelled';
  // Free text a user could type: neither may reach a report.
  const customNodeType = 'team-a';
  const customTechnology = 'secret';
  const valkey = 'telemetry-valkey';
  const redisExporter = 'telemetry-ext-redis';
  // busybox httpd serving fixed /metrics text, each added as an external service on a remote node of its own.
  const fakeExporters = [
    { metrics: ['mysql_up 1', 'pgbouncer_up 1'], name: 'telemetry-ext-priority' },
    { metrics: [`kafka_brokers{technology="${customTechnology}"} 1`], name: 'telemetry-ext-custom-label' },
    { group: 'cassandra', metrics: ['qa_unrelated_metric 1'], name: 'telemetry-ext-group' },
    { metrics: ['qa_unrelated_metric 1'], name: 'telemetry-ext-unknown' },
  ];
  const externalNames = [redisExporter, ...fakeExporters.map(({ name }) => name)];
  const containers = [container, valkey, ...externalNames];
  const serviceNames = [mysqlRemote, mysqlLabelled, ...externalNames];
  const allExternalServices = [
    { 1: 'remote', 2: 'cassandra' },
    { 1: 'remote', 2: 'kafka' },
    { 1: 'remote', 2: 'mysql' },
    { 1: 'remote', 2: 'other' },
    { 1: 'remote', 2: 'valkey_redis' },
  ];
  let api: Api;
  let request: APIRequestContext;
  const externalServices = (capture: TelemetryCapture = telemetry.latestCapture()) =>
    TelemetryHelper.jsonItems(capture.external_services).sort((a, b) => a['2'].localeCompare(b['2']));
  // A repeated key keeps one value per line.
  const values = (value: string | undefined) => (value ? value.split('\n') : []);

  pmmTest.beforeAll(async ({ playwright }) => {
    const mysql = dockerHelper.getContainerName('ps_pmm_');
    const mysqlPassword = cliHelper
      .execSilent(`docker exec ${mysql} printenv MYSQL_ROOT_PASSWORD`)
      .assertSuccess()
      .stdout.trim();

    for (const name of containers) cliHelper.removeContainer(name);

    dockerHelper.startContainer(
      container,
      `--publish ${port}:8443 -e GF_SECURITY_ADMIN_PASSWORD=${CliHelper.shellQuote(adminPassword)} -e PMM_DEBUG=1` +
        ' -e PMM_DEV_TELEMETRY_INTERVAL=15s -e PMM_DEV_TELEMETRY_DISABLE_SEND=1' +
        ` -e PMM_DEV_TELEMETRY_DISABLE_START_DELAY=1 ${dockerVersion}`,
    );
    dockerHelper.startContainer(valkey, 'valkey/valkey:8');
    dockerHelper.startContainer(
      redisExporter,
      `-e REDIS_ADDR=redis://${valkey}:6379 oliver006/redis_exporter:v1.100.0`,
    );

    // CliHelper drops newlines from a command, so printf writes them from \n.
    for (const { metrics, name } of fakeExporters) {
      dockerHelper.startContainer(
        name,
        `-e METRICS=${CliHelper.shellQuote(metrics.join(String.raw`\n`))} busybox:1.37.0` +
          ` sh -c 'mkdir -p /www && printf "$METRICS\\n" > /www/metrics && exec httpd -f -p 9100 -h /www'`,
      );
    }

    request = await playwright.request.newContext({
      baseURL: `https://127.0.0.1:${port}/`,
      ignoreHTTPSErrors: true,
    });
    api = new Api(request);
    await api.serverApi.waitForReady(Timeouts.FIVE_MINUTES);

    await api.managementApi.addRemoteDatabase('mysql', mysqlRemote, 3_306, {
      address: mysql,
      password: mysqlPassword,
      username: 'root',
    });
    await api.managementApi.addRemoteDatabase('mysql', mysqlLabelled, 3_306, {
      address: mysql,
      custom_labels: { node_type: customNodeType },
      password: mysqlPassword,
      username: 'root',
    });

    // PMM checks the exporter answers before adding it, so this retries until it does.
    for (const { group, listenPort, name } of [
      { listenPort: 9_121, name: redisExporter },
      ...fakeExporters.map((exporter) => ({ ...exporter, listenPort: 9_100 })),
    ]) {
      await expect(async () => {
        await api.managementApi.addService({
          external: {
            add_node: { node_name: name, node_type: 'NODE_TYPE_REMOTE_NODE' },
            address: name,
            listen_port: listenPort,
            service_name: name,
            ...(group ? { group } : {}),
          },
        });
      }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout: Timeouts.TWO_MINUTES });
    }
  });

  pmmTest.afterAll(async () => {
    await request?.dispose();

    for (const name of containers) cliHelper.removeContainer(name);
  });

  pmmTest(
    'PMM-T00003 - Verify telemetry reports the registered node type of monitored MySQL, and other for a custom node_type label @server-telemetry',
    async () => {
      await pmmTest.step(
        'VictoriaMetrics holds the custom node_type label on the labelled service',
        async () => {
          await expect
            .poll(
              async () =>
                Object.fromEntries(
                  (
                    await api.prometheusApi.instantQuery(
                      'mysql_version_info{service_name=~"telemetry-mysql-.*"}',
                    )
                  ).map(({ metric }) => [metric.service_name, metric.node_type]),
                ),
              {
                message: 'mysql_version_info has no series of the two services',
                timeout: Timeouts.TWO_MINUTES,
              },
            )
            .toEqual({ [mysqlLabelled]: customNodeType, [mysqlRemote]: 'remote' });
        },
      );

      await pmmTest.step('mysql_node_type reports remote, and other for the labelled service', async () => {
        await telemetry.waitForFreshCapture();
        await expect
          .poll(
            () => {
              const capture = telemetry.latestCapture(['mysql_node_type', 'mysql_version']);

              return {
                mysql_node_type: values(capture.mysql_node_type).sort(),
                mysql_version: values(capture.mysql_version).length,
              };
            },
            {
              message: 'mysql_node_type did not report one item per mysql_version item',
              timeout: Timeouts.TWO_MINUTES,
            },
          )
          .toEqual({ mysql_node_type: ['other', 'remote'], mysql_version: 2 });
      });

      await pmmTest.step('No report carries the custom node_type label', async () => {
        const captures = telemetry.captures();

        expect(captures.length).toBeGreaterThan(0);

        for (const capture of captures) expect(JSON.stringify(capture)).not.toContain(customNodeType);
      });
    },
  );

  pmmTest(
    'PMM-T00004 - Verify telemetry lists each live external service once with its technology @server-telemetry',
    async () => {
      await pmmTest.step(
        'VictoriaMetrics scrapes all five exporters, one with a custom technology label',
        async () => {
          await expect
            .poll(
              async () =>
                [
                  ...new Set(
                    (await api.prometheusApi.instantQuery('up{service_type="external"} == 1')).map(
                      ({ metric }) => metric.service_name,
                    ),
                  ),
                ].sort(),
              { message: 'Not all five external exporters are up', timeout: Timeouts.TWO_MINUTES },
            )
            .toEqual([...externalNames].sort());
          expect(
            (await api.prometheusApi.instantQuery('kafka_brokers{service_type="external"}')).map(
              ({ metric }) => metric.technology,
            ),
          ).toEqual([customTechnology]);
        },
      );

      await pmmTest.step(
        'external_services lists each service once with its node type and technology',
        async () => {
          await telemetry.waitForFreshCapture();
          await expect
            .poll(externalServices, {
              message: 'external_services did not list the five external services',
              timeout: Timeouts.TWO_MINUTES,
            })
            .toEqual(allExternalServices);
        },
      );

      await pmmTest.step(
        'Every report keeps the new keys to their allowed values and names nothing',
        async () => {
          const captures = telemetry.captures();

          expect(captures.length).toBeGreaterThan(0);

          for (const capture of captures) {
            for (const key of nodeTypeKeys) {
              for (const value of values(capture[key])) {
                expect(nodeTypes, `${key}: ${value}`).toContain(value);
              }
            }

            for (const item of TelemetryHelper.jsonItems(capture.external_services)) {
              expect(Object.keys(item).sort(), JSON.stringify(item)).toEqual(['1', '2']);
              expect(nodeTypes, JSON.stringify(item)).toContain(item['1']);
              expect(technologies, JSON.stringify(item)).toContain(item['2']);
            }

            for (const text of [...serviceNames, customNodeType, customTechnology]) {
              expect(JSON.stringify(capture)).not.toContain(text);
            }
          }
        },
      );
    },
  );

  pmmTest(
    'PMM-T00005 - Verify telemetry drops an external service whose exporter is down @server-telemetry',
    async () => {
      await pmmTest.step('external_services lists all five services while their exporters run', async () => {
        await expect
          .poll(externalServices, {
            message: 'external_services did not list the five external services',
            timeout: Timeouts.TWO_MINUTES,
          })
          .toEqual(allExternalServices);
      });

      await pmmTest.step('Stop the redis_exporter', async () => {
        cliHelper.execute(`docker stop ${redisExporter}`).assertSuccess();
        await expect
          .poll(() => api.prometheusApi.instantQueryValue(`up{service_name="${redisExporter}"}`), {
            message: `VictoriaMetrics still scrapes ${redisExporter}`,
            timeout: Timeouts.TWO_MINUTES,
          })
          .toEqual(0);
      });

      await pmmTest.step('external_services drops valkey_redis and keeps the other four', async () => {
        await telemetry.waitForFreshCapture();
        await expect
          .poll(externalServices, {
            message: 'external_services did not drop the service whose exporter is down',
            timeout: Timeouts.TWO_MINUTES,
          })
          .toEqual(allExternalServices.filter((item) => item[2] !== 'valkey_redis'));
      });
    },
  );
});
