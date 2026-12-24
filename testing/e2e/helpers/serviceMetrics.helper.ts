import Api from '@api/api';
import CliHelper from '@helpers/cli.helper';
import DockerHelper from '@helpers/docker.helper';
import { FrameworkService, frameworkServices, OwnService } from '@helpers/frameworkServices.helper';
import { GetService, ServiceAgent, ServiceType } from '@interfaces/inventory';
import { serverContainer } from '@testdata/datasourceProxy';

export type MetricsMode = 'METRICS_MODE_PULL' | 'METRICS_MODE_PUSH';

export const logLevelLabels = {
  LOG_LEVEL_DEBUG: 'Debug',
  LOG_LEVEL_ERROR: 'Error',
  LOG_LEVEL_FATAL: 'Fatal',
  LOG_LEVEL_INFO: 'Info',
  LOG_LEVEL_UNSPECIFIED: 'Default',
  LOG_LEVEL_WARN: 'Warning',
};

export type LogLevel = keyof typeof logLevelLabels;

export interface ServiceMetricsSettings {
  // Seconds as the form shows them, blank for the default.
  connectionTimeout: string;
  exposeExporter: boolean;
  logLevel: LogLevel;
  metricsMode: MetricsMode;
}

interface ServiceMetrics extends FrameworkService {
  // mysqld_exporter, postgres_exporter and valkey_exporter have no fatal level, so the form leaves it out.
  fatalLogLevel: boolean;
  upMetric: string;
}

export const serviceMetricsSettings: ServiceMetrics[] = [
  {
    ...frameworkServices.pdpgsql,
    fatalLogLevel: false,
    upMetric: 'pg_up',
  },
  {
    ...frameworkServices.ps,
    fatalLogLevel: false,
    upMetric: 'mysql_up',
  },
  {
    ...frameworkServices.psmdb,
    fatalLogLevel: true,
    upMetric: 'mongodb_up',
  },
  {
    ...frameworkServices.valkey,
    fatalLogLevel: false,
    upMetric: 'redis_up',
  },
  {
    ...frameworkServices.proxysql,
    fatalLogLevel: true,
    upMetric: 'proxysql_up',
  },
];

export const offeredLogLevels = ({ fatalLogLevel }: ServiceMetrics): LogLevel[] => [
  'LOG_LEVEL_UNSPECIFIED',
  ...(fatalLogLevel ? (['LOG_LEVEL_FATAL'] as const) : []),
  'LOG_LEVEL_ERROR',
  'LOG_LEVEL_WARN',
  'LOG_LEVEL_INFO',
  'LOG_LEVEL_DEBUG',
];

// The API gives the timeout as a protobuf duration such as "7.500s".
export const toMetricsSettings = ({
  connection_timeout,
  expose_exporter,
  log_level,
  push_metrics,
}: ServiceAgent): ServiceMetricsSettings => {
  const seconds = parseFloat(connection_timeout ?? '');

  return {
    connectionTimeout: seconds > 0 ? String(seconds) : '',
    exposeExporter: !!expose_exporter,
    logLevel: (log_level || 'LOG_LEVEL_UNSPECIFIED') as LogLevel,
    metricsMode: push_metrics ? 'METRICS_MODE_PUSH' : 'METRICS_MODE_PULL',
  };
};

// Zero seconds and LOG_LEVEL_UNSPECIFIED put the server's defaults back.
export const metricsSettingsChanges = ({
  connectionTimeout,
  exposeExporter,
  logLevel,
  metricsMode,
}: ServiceMetricsSettings) => ({
  connection_timeout: `${Number(connectionTimeout) || 0}s`,
  expose_exporter: exposeExporter,
  log_level: logLevel,
  metrics_mode: metricsMode,
});

export const exporterMetricsState = (exporter: ServiceAgent) => ({
  ...toMetricsSettings(exporter),
  status: exporter.status,
});

// The exporters take the level in lower case, as --log.level=debug or valkey_exporter's --log-level=debug.
export const logLevelFlag = (logLevel: LogLevel) =>
  new RegExp(`log[.-]level=${logLevel.replace('LOG_LEVEL_', '').toLowerCase()}\\b`, 'i');

export type MetricsScheme = 'http' | 'https';

export interface EndpointSettings {
  group?: string;
  listenPort: string;
  metricsPath: string;
  scheme: MetricsScheme;
  tlsSkipVerify: boolean;
  username: string;
}

export const endpointExporterType = frameworkServices.haproxy.exporterType;
export const basicAuth = { password: 'Pmm9Scrape_Test4', username: 'pmm_scrape' };

export interface EndpointService extends OwnService {
  name: string;
  // Added with a remote node of the service's name, which removing the service leaves behind.
  remoteNode?: boolean;
}

// Each test registers a service of its own on HAProxy's metrics and removes it afterwards: the update API
// refuses an empty username or password, so basic auth, once set, cannot be taken off a framework service.
// EXTERNAL cannot share a host with VALKEY in pmm-framework, so the External services scrape HAProxy's metrics too.
export const serviceEndpoints: EndpointService[] = [
  {
    name: 'haproxy',
    register: (container) =>
      `docker exec ${container} pmm-admin add haproxy --listen-port=42100 pmm_edit_haproxy_check`,
    serviceName: 'pmm_edit_haproxy_check',
    serviceType: ServiceType.haproxy,
  },
  {
    name: 'external',
    register: (container) =>
      `docker exec ${container} pmm-admin add external --listen-port=42100 --group=pmm_edit_external --service-name=pmm_edit_external_check`,
    serviceName: 'pmm_edit_external_check',
    serviceType: ServiceType.external,
  },
  // Its exporter runs on PMM Server, which reaches HAProxy by container name on the pmm-qa network.
  {
    name: 'external-serverless',
    register: (container) =>
      `docker exec ${container} pmm-admin add external-serverless --url=http://${container}:42100/metrics --group=pmm_edit_external --external-name=pmm_edit_external_serverless_check`,
    remoteNode: true,
    serviceName: 'pmm_edit_external_serverless_check',
    serviceType: ServiceType.external,
  },
];

export const removeEndpointService = async (
  api: Api,
  cliHelper: CliHelper,
  container: string,
  { remoteNode, serviceName, serviceType }: EndpointService,
) => {
  if (remoteNode) {
    await api.inventoryApi.removeNodesByName([serviceName]);
  } else {
    cliHelper.removeService(container, serviceType, serviceName);
  }
};

export const exporterHttpStatus = async (
  api: Api,
  dockerHelper: DockerHelper,
  container: string,
  { service_id }: GetService,
  exporterType: string,
) =>
  dockerHelper.getHttpStatus(
    serverContainer,
    `http://${container}:${(await api.inventoryApi.getServiceExporter(service_id, exporterType)).listen_port}/metrics`,
  );

// From the exporter's own host, which reaches it whether or not it is exposed.
export const exporterLocalHttpStatus = async (
  api: Api,
  dockerHelper: DockerHelper,
  container: string,
  { service_id }: GetService,
  exporterType: string,
  agentPassword?: string,
) =>
  dockerHelper.getHttpStatus(
    container,
    `http://127.0.0.1:${(await api.inventoryApi.getServiceExporter(service_id, exporterType)).listen_port}/metrics`,
    agentPassword === undefined ? undefined : `pmm:${agentPassword}`,
  );

export const registerEndpointService = async (
  api: Api,
  cliHelper: CliHelper,
  dockerHelper: DockerHelper,
  endpointService: EndpointService,
) => {
  const container = await dockerHelper.getServiceContainer(
    api,
    await api.inventoryApi.getServiceDetailsByRegex(frameworkServices.haproxy.serviceRegex),
  );

  await removeEndpointService(api, cliHelper, container, endpointService);
  cliHelper.execSilent(endpointService.register(container)).assertSuccess();

  return {
    container,
    service: await api.inventoryApi.getServiceDetailsByRegex(`^${endpointService.serviceName}$`),
  };
};

export const readEndpoint = async (api: Api, serviceId: string) => {
  const { agents, external_group, service_type } = await api.inventoryApi.getServiceById(serviceId);
  const exporter = agents.find(({ agent_type }) => agent_type === endpointExporterType);

  if (!exporter) throw new Error(`${endpointExporterType} of service ${serviceId} is not present`);

  const { is_password_set, listen_port, metrics_path, metrics_scheme, tls_skip_verify, username } = exporter;

  return {
    ...(service_type === ServiceType.external && { group: external_group ?? '' }),
    listenPort: listen_port ? String(listen_port) : '',
    metricsPath: metrics_path ?? '',
    passwordSet: !!is_password_set,
    scheme: (metrics_scheme || 'http') as MetricsScheme,
    tlsSkipVerify: !!tls_skip_verify,
    username: username ?? '',
  };
};
