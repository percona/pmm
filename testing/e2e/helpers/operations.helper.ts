import Api from '@api/api';
import OperationsApi from '@api/operations.api';
import CliHelper from '@helpers/cli.helper';
import { expect } from '@playwright/test';
import { OperationsNode } from '@interfaces/operations';

const removeInstallScript = [
  '[ -f /etc/mongod.om-bootstrap ] || exit 0',
  'systemctl disable --now mongod || true',
  'psmdb="^percona-(server-mongodb|mongodb-mongosh$|telemetry-agent$)"',
  'if command -v apt-get >/dev/null; then added=$(dpkg-query -W -f "\\${binary:Package}\\n" | grep -E "$psmdb"); [ -z "$added" ] || DEBIAN_FRONTEND=noninteractive apt-get purge -y $added || exit 1',
  'else added=$(rpm -qa --qf "%{NAME}\\n" | grep -E "$psmdb"); [ -z "$added" ] || dnf remove -y $added || exit 1; fi',
  'if getent passwd mongod >/dev/null; then userdel mongod; fi',
  'if getent group mongod >/dev/null; then groupdel mongod; fi',
  'rm -rf /etc/mongod.conf /etc/mongod.key /var/lib/mongo /var/log/mongo /var/log/mongodb',
  'rm -rf /var/lib/om-bootstrap /var/cache/om-bootstrap /etc/mongod.om-bootstrap',
  '! command -v mongod',
].join('; ');
// A Nomad allocation with a prepare-env task is a scan, not a step.
const stepTracesScript = (since: number) =>
  [
    'dir=$(grep -h data_dir /usr/local/percona/pmm/tmp/nomad_agent/*/nomadConfig | head -1 | cut -d\\" -f2)',
    '[ -d "$dir/alloc" ] || exit 1',
    `for a in $(find "$dir/alloc" -mindepth 1 -maxdepth 1 -type d -newermt @${since}); do [ -d $a/prepare-env ] || echo folder $(cd $a/run-script/local 2>/dev/null && ls -d args_file script 2>/dev/null); done`,
    `find /tmp -maxdepth 1 -name "tmp.*" -newermt @${since} -printf "temp %p\\n"`,
  ].join('; ');

export default class OperationsHelper {
  constructor(
    private readonly api: Api,
    private readonly cliHelper: CliHelper,
    private readonly operationsApi: OperationsApi,
  ) {}

  // The container behind each node: the Nomad client PMM Extensions runs the node's jobs on.
  containers = async (nodes: OperationsNode[]) =>
    await Promise.all(
      nodes.map(async ({ nodeId }) => String((await this.operationsApi.getHost(nodeId)).executor_host)),
    );

  removeInstall = (container: string) =>
    this.cliHelper.execSilent(`docker exec ${container} sh -c '${removeInstallScript}'`).assertSuccess();

  removeReplicaSet = async (replicaSetName: string, targets: OperationsNode[]) => {
    await this.api.inventoryApi.removeServicesOfReplicationSet(replicaSetName);

    for (const container of await this.containers(targets)) this.removeInstall(container);

    // PMM Extensions takes only a service account token for its inventory pull.
    const { id, key } = await this.api.grafanaApi.createServiceAccountToken(
      `operations-e2e-${Date.now()}`,
      'Admin',
    );

    try {
      return await this.operationsApi.forgetServices(
        targets.map(({ nodeId }) => nodeId),
        key,
      );
    } finally {
      await this.api.grafanaApi.deleteServiceAccount(id);
    }
  };

  // Soft, so that a run shows every kind of trace the steps left.
  verifyNoStepTraces = async (replicaSetName: string, nodes: OperationsNode[]) => {
    const { run_id: runId, started_at: startedAt } = await this.operationsApi.install(replicaSetName);
    const since = Math.floor(Date.parse(startedAt) / 1_000);
    const scripts = await this.operationsApi.stepScripts(runId);
    const names = scripts.map(({ name }) => name);
    const containers = await this.containers(nodes);
    const traces = containers.flatMap((container) =>
      this.cliHelper
        .execSilent(`docker exec ${container} sh -c '${stepTracesScript(since)}'`)
        .assertSuccess()
        .getStdOutLines()
        .map((line) => `${container} ${line.trim()}`),
    );
    const stepsRan = scripts.map(({ container }) => container).sort();

    expect([...new Set(stepsRan)], 'the nodes the install ran steps on').toEqual([...containers].sort());
    expect
      .soft(traces.filter((trace) => trace.includes(' folder')).sort(), 'what the folder of each step kept')
      .toEqual(stepsRan.map((container) => `${container} folder args_file`));
    expect
      .soft(
        traces.filter((trace) => trace.includes(' temp ')),
        'temporary files the steps left in /tmp',
      )
      .toEqual([]);
    expect
      .soft(
        names.filter((name) => !/_\d+\.sh$/.test(name)),
        'step scripts not named after their attempt',
      )
      .toEqual([]);
    expect.soft([...new Set(names)], 'step script names, each used once').toEqual(names);
  };
}
