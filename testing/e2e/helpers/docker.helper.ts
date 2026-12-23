import Api from '@api/api';
import CliHelper from '@helpers/cli.helper';
import { Timeouts } from '@helpers/timeouts';
import Credentials from '@helpers/credentials.helper';
import { GetService, ServiceType } from '@interfaces/inventory';
import { expect } from '@playwright/test';

// Containers keep their name and address for the whole run.
const containersByAddress = new Map<string, string>();
const grafanaIni = '/etc/grafana/grafana.ini';
const grafanaIniBackup = '/tmp/grafana.ini.backup';
const { perconaServer } = new Credentials();
// 'qa_slow' gives the PostgreSQL query its own query ID: pmm-framework's load runs pg_sleep() in another
// database, pg_stat_statements gives both the same ID, and Query Analytics keeps one row per ID.
const slowQueries: Partial<Record<string, string>> = {
  [ServiceType.mysql]: `mysql -u${perconaServer.username} -p${perconaServer.password} -e "SELECT SLEEP(12)"`,
  [ServiceType.postgresql]: `psql -U postgres -c "SELECT 'qa_slow', pg_sleep(12)"`,
};

export default class DockerHelper {
  constructor(private readonly cliHelper: CliHelper) {}

  backupGrafanaConfig = (container = 'pmm-server') =>
    this.cliHelper.execute(`docker exec ${container} cp ${grafanaIni} ${grafanaIniBackup}`).assertSuccess();

  enableGrafanaCallsHome = (container = 'pmm-server') =>
    this.cliHelper
      .execute(
        `docker exec ${container} sed -i -e 's/^reporting_enabled = false$/reporting_enabled = true/' -e 's/^check_for_plugin_updates = false$/check_for_plugin_updates = true/' -e 's/^disable_gravatar = true$/disable_gravatar = false/' ${grafanaIni}`,
      )
      .assertSuccess();

  fileChecksum = (container: string, path: string) =>
    this.cliHelper.execSilent(`docker exec ${container} md5sum ${path}`).assertSuccess().stdout.split(' ')[0];

  fileExists = (container: string, path: string) =>
    this.cliHelper
      .execSilent(`docker exec ${container} sh -c 'test -e ${path} && echo yes || echo no'`)
      .assertSuccess()
      .stdout.trim() === 'yes';

  fileMode = (container: string, path: string) =>
    this.cliHelper.execSilent(`docker exec ${container} stat -c %a ${path}`).assertSuccess().stdout.trim();

  getContainerAddress = (container: string) => {
    const address = this.cliHelper
      .execSilent(`docker inspect -f '{{(index .NetworkSettings.Networks "pmm-qa").IPAddress}}' ${container}`)
      .assertSuccess()
      .stdout.trim();

    if (!address) throw new Error(`Container ${container} has no address on network pmm-qa`);

    return address;
  };

  // pmm-agent registers a node under its container name, or under its IP when set up with one.
  getContainerByAddress = (address: string): string => {
    const cached = containersByAddress.get(address);

    if (cached) return cached;

    const containers = this.cliHelper
      .execSilent(
        "docker ps -q | xargs docker inspect -f '{{.Name}} {{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}'",
      )
      .assertSuccess()
      .getStdOutLines()
      .map((line) => line.trim().replace(/^\//, '').split(/\s+/));
    const container = containers.find(([name, ...ips]) => name === address || ips.includes(address));

    if (!container) throw new Error(`No running container has name or IP ${address}`);

    containersByAddress.set(address, container[0]);

    return container[0];
  };

  getContainerHostname = (container: string) =>
    this.cliHelper
      .execSilent(`docker inspect -f '{{.Config.Hostname}}' ${container}`)
      .assertSuccess()
      .stdout.trim();

  getContainerName = (namePattern: string) => {
    const [container] = this.cliHelper
      .execSilent(`docker ps --filter 'name=${namePattern}' --format '{{.Names}}'`)
      .assertSuccess()
      .getStdOutLines();

    if (!container) throw new Error(`No running container matches ${namePattern}`);

    return container;
  };

  getContainerVolume = (container: string, destination: string) => {
    const volume = this.cliHelper
      .execSilent(
        `docker inspect -f '{{range .Mounts}}{{if eq .Destination "${destination}"}}{{.Name}}{{end}}{{end}}' ${container}`,
      )
      .assertSuccess()
      .stdout.trim();

    if (!volume) throw new Error(`Container ${container} has no volume on ${destination}`);

    return volume;
  };

  getFrameworkNode = async (api: Api, serviceRegex: string) => {
    const service = await api.inventoryApi.getServiceDetailsByRegex(serviceRegex);

    if (!service) throw new Error(`No service matches ${serviceRegex}`);

    const container = await this.getServiceContainer(api, service);

    return {
      container,
      hostname: this.getContainerHostname(container),
      nodeName: service.node_name,
      service,
    };
  };

  // Only the running Grafana's lines, so a restart earlier on the same server leaves nothing behind to match.
  getGrafanaLogSinceStart = (container = 'pmm-server') => {
    const log = this.cliHelper
      .execSilent(`docker exec ${container} cat /srv/logs/grafana.log`)
      .assertSuccess().stdout;
    const start = log.lastIndexOf('msg="Starting Grafana"');

    if (start === -1) throw new Error(`Grafana log in ${container} has no start`);

    return log.slice(start);
  };

  // 000 when nothing answers on the address, as for an exporter listening only on its own host's 127.0.0.1.
  getHttpStatus = (container: string, url: string, basicAuth?: string) =>
    this.cliHelper
      .execSilent(
        `docker exec ${container} curl -s -o /dev/null --max-time 5 -w '%{http_code}'${basicAuth === undefined ? '' : ` -u ${CliHelper.shellQuote(basicAuth)}`} ${url}`,
      )
      .stdout.trim();

  // Read from /proc, as not every database image has ps; processes that exit meanwhile are skipped.
  getProcessCommandLine = (container: string, ...matches: string[]) =>
    this.cliHelper
      .execSilent(
        `docker exec ${container} sh -c 'for f in /proc/[0-9]*/cmdline; do tr "\\000" " " < "$f" 2>/dev/null; echo; done'`,
      )
      .getStdOutLines()
      .find((line) => matches.every((match) => line.includes(match)));

  // The first line of `docker port` is the IPv4 binding, as 127.0.0.1:<port> or 0.0.0.0:<port>.
  getPublishedPort = (container: string, port: number) =>
    Number(
      this.cliHelper
        .execSilent(`docker port ${container} ${port}/tcp`)
        .assertSuccess()
        .getStdOutLines()[0]
        .split(':')
        .at(-1),
    );

  getServiceContainer = async (api: Api, { node_id }: GetService) =>
    this.getContainerByAddress(await api.inventoryApi.getNodeAddress(node_id));

  // Empty while the file does not exist.
  readFile = (container: string, path: string) =>
    this.cliHelper.execSilent(`docker exec ${container} cat ${path}`).stdout.trim();

  // pmm-framework names each client node after its database container.
  // Grafana downloads Angular patterns at start only when its last download is over a day old.
  resetAngularPatternsDownload = (container = 'pmm-server') =>
    this.cliHelper
      .execute(
        `docker exec ${container} psql -U postgres -d grafana -c "DELETE FROM kv_store WHERE namespace = 'plugin.angularpatterns' AND key = 'last_updated'"`,
      )
      .assertSuccess();

  restoreGrafanaConfig = (container = 'pmm-server') =>
    this.cliHelper
      .execute(
        `docker exec ${container} sh -c 'cp ${grafanaIniBackup} ${grafanaIni} && rm ${grafanaIniBackup}'`,
      )
      .assertSuccess();

  runSlowQueries = (services: GetService[]) => {
    for (const { node_name, service_type } of services) {
      const query = slowQueries[service_type];

      if (!query) throw new Error(`No slow query for service type ${service_type}`);

      this.cliHelper.execute(`docker exec --detach ${node_name} ${query}`).assertSuccess();
    }
  };

  startContainer = (name: string, dockerArgs: string, network = 'pmm-qa') =>
    this.cliHelper
      .execute(`docker run --detach --quiet --name ${name} --network ${network} ${dockerArgs}`)
      .assertSuccess();

  // A PMM Client container registered as node NAME. The shell reads the admin password from the
  // environment, so it stays out of the logged command.
  startPmmClient = async (name: string, image: string) => {
    this.cliHelper.removeContainer(name);
    this.startContainer(
      name,
      `-e PMM_AGENT_SETUP=1 -e PMM_AGENT_SETUP_FORCE=1 -e PMM_AGENT_SETUP_NODE_NAME=${name} -e PMM_AGENT_SERVER_ADDRESS=pmm-server:8443 -e PMM_AGENT_SERVER_USERNAME=admin -e PMM_AGENT_SERVER_PASSWORD="\${ADMIN_PASSWORD:-admin}" -e PMM_AGENT_SERVER_INSECURE_TLS=1 -e PMM_AGENT_CONFIG_FILE=config/pmm-agent.yaml ${image}`,
    );
    await expect
      .poll(() => this.cliHelper.execSilent(`docker exec ${name} pmm-admin status`).stdout, {
        message: `pmm-agent in ${name} connects to PMM Server`,
        timeout: Timeouts.TWO_MINUTES,
      })
      .toMatch(/^\s*Connected\s*: true$/m);
  };

  supervisorctl = (action: 'restart' | 'start' | 'stop', program = 'pmm-managed', container = 'pmm-server') =>
    this.cliHelper.execute(`docker exec ${container} supervisorctl ${action} ${program}`).assertSuccess();

  // A restarting exporter has no process for a moment, which counts as not yet rather than as a flag gone.
  verifyExporterCommandLine = async (
    container: string,
    listenPort: number,
    { matches, pattern }: { matches: boolean; pattern: RegExp },
  ) => {
    await expect
      .poll(
        () => {
          const commandLine = this.getProcessCommandLine(container, 'listen-address=', `:${listenPort}`);

          return commandLine !== undefined && pattern.test(commandLine) === matches;
        },
        {
          message: `exporter on port ${listenPort} ${matches ? 'runs with' : 'runs without'} ${pattern}`,
          timeout: Timeouts.ONE_MINUTE,
        },
      )
      .toBe(true);
  };
}
