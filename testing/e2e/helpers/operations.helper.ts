import Api from '@api/api';
import OperationsApi from '@api/operations.api';
import CliHelper from '@helpers/cli.helper';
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
const keyFilePath = '/etc/mongod.key';
const mongodbPaths = `/etc/mongod.conf ${keyFilePath} /etc/mongod.om-bootstrap /var/lib/om-bootstrap /var/cache/om-bootstrap /var/lib/mongo /var/lib/mongodb /var/log/mongo /var/log/mongodb /run/mongodb /etc/default/mongod /etc/sysconfig/mongod /var/run/mongod.pid /tmp/mongodb-27017.sock`;
// What an install adds to a node and a rollback must take away again.
const installFootprintScript = [
  'for f in /etc/apt/sources.list.d/* /etc/yum.repos.d/*; do if [ -L "$f" ]; then echo "repository $f -> $(readlink "$f")"; elif [ -f "$f" ]; then echo "repository $f $(sha256sum < "$f" | cut -d" " -f1)"; fi; done',
  'if command -v dpkg-query >/dev/null; then dpkg-query -W -f "package \\${binary:Package} \\${Version} \\${db:Status-Abbrev}\\n"; else rpm -qa --qf "package %{NAME}.%{ARCH} %|EPOCH?{%{EPOCH}:}:{}|%{VERSION}-%{RELEASE}\\n"; fi',
  'getent passwd mongod | sed "s/^/account /"',
  'getent group mongod | sed "s/^/account /"',
  `for p in ${mongodbPaths}; do if [ -e $p ] || [ -L $p ]; then stat -c "path %n %F %a %U:%G" $p; fi; done`,
  'echo service mongod $(systemctl is-active mongod)',
].join('; ');
const installStateScript = [
  'echo claim $(cat /etc/mongod.om-bootstrap 2>/dev/null)',
  'ls -A /var/lib/om-bootstrap 2>/dev/null | sed "s/^/record /"',
  'echo mongod $(systemctl is-active mongod)',
].join('; ');
// Prints each named package whose version after is newer than before, by the node's own package manager.
const newerPackagesScript = (packages: { after: string; before: string; name: string }[]) =>
  [
    'if command -v dpkg >/dev/null; then newer() { dpkg --compare-versions "$1" gt "$2"; }; else newer() { [ "$(rpm --eval "%{lua:print(rpm.vercmp([[$1]], [[$2]]))}")" = 1 ]; }; fi',
    ...packages.map(({ after, before, name }) => `if newer "${after}" "${before}"; then echo "${name}"; fi`),
  ].join('; ');
const linesOf = (lines: string[], kind: string) =>
  lines.filter((line) => line.startsWith(`${kind} `)).map((line) => line.slice(kind.length + 1).trim());

const versionsByPackage = (packages: string[]) => {
  const versions = new Map<string, string[]>();

  for (const entry of packages) {
    const [name, ...version] = entry.split(' ');

    versions.set(name, [...(versions.get(name) ?? []), version.join(' ')].sort());
  }

  return versions;
};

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

  createKeyFile = (container: string) =>
    this.cliHelper
      .execSilent(
        `docker exec ${container} sh -c 'head -c 756 /dev/urandom | base64 -w 0 > ${keyFilePath}; chown 65534:65534 ${keyFilePath}; chmod 0440 ${keyFilePath}'`,
      )
      .assertSuccess();

  installFootprint = (container: string) => {
    const lines = this.cliHelper
      .execSilent(`docker exec ${container} sh -c '${installFootprintScript}'`)
      .assertSuccess()
      .getStdOutLines();

    return {
      accounts: linesOf(lines, 'account'),
      packages: linesOf(lines, 'package'),
      paths: linesOf(lines, 'path'),
      repositories: linesOf(lines, 'repository'),
      services: linesOf(lines, 'service'),
    };
  };

  installState = (container: string) => {
    const lines = this.cliHelper
      .execSilent(`docker exec ${container} sh -c '${installStateScript}'`)
      .assertSuccess()
      .getStdOutLines();

    return {
      claimedBy: linesOf(lines, 'claim').join(''),
      mongod: linesOf(lines, 'mongod').join(''),
      record: linesOf(lines, 'record').sort(),
    };
  };

  // Type, mode, owner and checksum of the node's keyFile, or nothing when it has none.
  keyFile = (container: string) =>
    this.cliHelper
      .execSilent(
        `docker exec ${container} sh -c 'stat -c "%F %a %u:%g" ${keyFilePath} && sha256sum < ${keyFilePath}'`,
      )
      .getStdOutLines()
      .map((line) => line.trim());

  // The packages added, removed or changed from before to after, apart from those that only gained a newer version,
  // which a rollback keeps since the older one is no longer on the node.
  packageChanges = (container: string, before: string[], after: string[]) => {
    const was = versionsByPackage(before);
    const is = versionsByPackage(after);
    const changed = [...new Set([...was.keys(), ...is.keys()])]
      .sort()
      .filter((name) => String(was.get(name)) !== String(is.get(name)));
    const candidates = changed.flatMap((name) => {
      const [beforeEntry, ...moreBefore] = was.get(name) ?? [];
      const [afterEntry, ...moreAfter] = is.get(name) ?? [];

      if (!beforeEntry || !afterEntry || moreBefore.length > 0 || moreAfter.length > 0) return [];

      const [beforeVersion, ...beforeState] = beforeEntry.split(' ');
      const [afterVersion, ...afterState] = afterEntry.split(' ');

      return String(beforeState) === String(afterState)
        ? [{ after: afterVersion, before: beforeVersion, name }]
        : [];
    });
    const upgraded =
      candidates.length === 0
        ? []
        : this.cliHelper
            .execSilent(`docker exec ${container} sh -c '${newerPackagesScript(candidates)}'`)
            .assertSuccess()
            .getStdOutLines()
            .map((line) => line.trim());

    return changed
      .filter((name) => !upgraded.includes(name))
      .map(
        (name) =>
          `${name}: ${was.get(name)?.join(', ') ?? 'absent'} -> ${is.get(name)?.join(', ') ?? 'absent'}`,
      );
  };

  removeInstall = (container: string) =>
    this.cliHelper.execSilent(`docker exec ${container} sh -c '${removeInstallScript}'`).assertSuccess();

  removeKeyFile = (container: string) =>
    this.cliHelper.execSilent(`docker exec ${container} rm -f ${keyFilePath}`).assertSuccess();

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

  runProgress = async (replicaSetName: string, container: string) => {
    const { hosts = [] } = await this.operationsApi.install(replicaSetName);

    return {
      ...this.installState(container),
      steps: Object.fromEntries(
        hosts.flatMap(({ steps = [] }) => steps).map(({ name, status }) => [name, status]),
      ),
    };
  };
}
