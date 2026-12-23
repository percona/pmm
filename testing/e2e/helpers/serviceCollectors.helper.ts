import Api from '@api/api';
import CliHelper from '@helpers/cli.helper';
import Credentials from '@helpers/credentials.helper';
import DockerHelper from '@helpers/docker.helper';

export const postgresExporter = 'postgres_exporter';

const { pdpgsql } = new Credentials();

export const addPostgresqlCommand = (
  container: string,
  serviceName: string,
  flags = '',
  { password, username } = pdpgsql,
) =>
  `docker exec ${container} pmm-admin add postgresql --username=${username} --password=${password} --query-source=pgstatements ${flags} ${serviceName} 127.0.0.1:5432`;

export const updatePostgresqlCommand = (container: string, args: string) =>
  `docker exec ${container} pmm-admin update postgresql ${args}`;

// The service ID comes from pmm-admin's own output, so the caller can track it for cleanup with no lookup by name.
export const addPostgresqlService = (
  cliHelper: CliHelper,
  container: string,
  serviceName: string,
  flags = '',
  user = pdpgsql,
) =>
  cliHelper.getPmmAdminField(
    cliHelper.execute(addPostgresqlCommand(container, serviceName, flags, user)).assertSuccess().stdout,
    'Service ID',
  );

// One trimmed line per entry, so a setting is compared whole: --disable-collectors= also starts --disable-collectors=locks.
export const updatePostgresqlService = (cliHelper: CliHelper, container: string, args: string) =>
  cliHelper
    .execute(updatePostgresqlCommand(container, args))
    .assertSuccess()
    .getStdOutLines()
    .map((line) => line.trim());

// The collector switches of the running exporter, undefined while nothing listens on its port, beside the status PMM Server holds.
// Leaves out --no-collector.database, which newer PMM Servers pass to every exporter, so expectations hold on every version.
export const exporterCollectors = async (
  api: Api,
  dockerHelper: DockerHelper,
  container: string,
  serviceId: string,
) => {
  const { listen_port, status } = await api.inventoryApi.getServiceExporter(serviceId, postgresExporter);

  return {
    flags: dockerHelper
      .getProcessCommandLine(container, 'listen-address=', `:${listen_port}`)
      ?.split(' ')
      .filter((argument) => /^--(no-)?collector\./.test(argument) && argument !== '--no-collector.database')
      .sort(),
    status,
  };
};
