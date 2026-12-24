import Api from '@api/api';
import OperationsApi from '@api/operations.api';
import CliHelper from '@helpers/cli.helper';
import PostgresqlHelper from '@helpers/postgresql.helper';
import { OperationsNode } from '@interfaces/operations';
import { serverContainer } from '@testdata/datasourceProxy';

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

export default class OperationsHelper {
  constructor(
    private readonly api: Api,
    private readonly cliHelper: CliHelper,
    private readonly operationsApi: OperationsApi,
    private readonly postgresqlHelper: PostgresqlHelper,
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

  // Reads no credential column: CliHelper.execute logs what psql prints.
  storedCredentialRows = (runId: string) =>
    Number(
      this.postgresqlHelper.query(
        serverContainer,
        `SELECT count(*) FROM om_bootstrap_secrets WHERE run_id = '${runId}'`,
        'pmm-managed',
      ),
    );
}
