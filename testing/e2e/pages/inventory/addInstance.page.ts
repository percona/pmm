import BasePage from '@pages/base.page';
import { Timeouts } from '@helpers/timeouts';
import { expect, Locator } from '@playwright/test';

export type RemoteInstanceType = 'external' | 'haproxy' | 'mongodb' | 'mysql' | 'postgresql' | 'proxysql';

export interface RemoteInstanceFields {
  cluster?: string;
  database?: string;
  environment?: string;
  host: string;
  metricsPath?: string;
  password?: string;
  port?: string;
  replicationSet?: string;
  serviceName: string;
  username?: string;
}

export default class AddInstancePage extends BasePage {
  url = 'pmm-ui/add-instance';
  builders = {
    discoveredInstance: (instanceId: string) => this.page.getByTestId(`start-monitoring-${instanceId}`),
    instanceType: (instanceType: RemoteInstanceType) => this.page.getByTestId(`${instanceType}-instance`),
    nodeOption: (nodeName: string) => this.page.getByRole('option', { exact: true, name: nodeName }),
    popUp: (message: string) =>
      this.page.getByRole('status').or(this.page.getByRole('alert')).filter({ hasText: message }),
    radioLabel: (label: "Don't track" | 'Custom' | 'Default' | 'PG Stat Monitor' | 'PG Stat Statements') =>
      this.page.getByText(label, { exact: true }),
  };
  buttons = {
    accessKeyMode: this.page.getByTestId('radio-option-access_key'),
    addService: this.page.getByTestId('add-service-submit'),
    azure: this.page.getByTestId('azure-instance'),
    disableQueryExamples: this.page.getByTestId('switch-input-disable-query-examples').getByRole('switch'),
    discover: this.page.getByRole('button', { exact: true, name: 'Discover' }),
    mongodbProfiler: this.page.getByTestId('switch-input-qan-mongodb-profiler').getByRole('switch'),
    mysql: this.page.getByTestId('mysql-instance'),
    parseFromUrl: this.page.getByTestId('radio-option-parsed'),
    pgStatStatements: this.page.getByRole('radio', { exact: true, name: 'PG Stat Statements' }),
    rds: this.page.getByTestId('rds-instance'),
    setManually: this.page.getByTestId('radio-option-manually'),
    skipConnectionCheck: this.page.getByTestId('switch-input-skip-connection-check'),
    skipTlsVerify: this.page.getByTestId('switch-input-tls-skip-verify').getByRole('switch'),
    useTls: this.page.getByTestId('switch-input-tls').getByRole('switch'),
  };
  inputs = {
    accessKey: this.page.getByTestId('text-input-aws-access-key'),
    autoDiscoveryLimit: this.page.getByTestId('text-input-auto-discovery-limit'),
    availabilityZone: this.page.getByTestId('text-input-az'),
    azureClientId: this.page.getByTestId('text-input-azure-client-id'),
    azureClientSecret: this.page.getByTestId('text-input-azure-client-secret'),
    azureSubscriptionId: this.page.getByTestId('text-input-azure-subscription-id'),
    azureTenantId: this.page.getByTestId('text-input-azure-tenant-id'),
    cluster: this.page.getByTestId('text-input-cluster'),
    customLabels: this.page.getByTestId('text-input-custom-labels'),
    database: this.page.getByTestId('text-input-database'),
    disableCollectors: this.page.getByTestId('text-input-disable-collectors'),
    environment: this.page.getByTestId('text-input-environment'),
    host: this.page.getByTestId('text-input-address'),
    maxQueryLength: this.page.getByTestId('text-input-max-query-length'),
    metricsPath: this.page.getByTestId('text-input-metrics-path'),
    password: this.page.getByTestId('text-input-password'),
    port: this.page.getByTestId('text-input-port'),
    region: this.page.getByTestId('text-input-region'),
    replicationSet: this.page.getByTestId('text-input-replication-set'),
    secretKey: this.page.getByTestId('text-input-aws-secret-key'),
    serviceName: this.page.getByTestId('text-input-service-name'),
    tablestatsGroupTableLimit: this.page.getByTestId('text-input-tablestats-group-table-limit'),
    tlsCa: this.page.getByTestId('text-input-tls-ca'),
    tlsCert: this.page.getByTestId('text-input-tls-cert'),
    tlsCertificateFilePassword: this.page.getByTestId('text-input-tls-certificate-key-file-password'),
    tlsCertificateKey: this.page.getByTestId('text-input-tls-certificate-key'),
    tlsKey: this.page.getByTestId('text-input-tls-key'),
    url: this.page.getByTestId('text-input-url'),
    username: this.page.getByTestId('text-input-username'),
  };
  elements = {
    disableCollectorsLabel: this.field(this.inputs.disableCollectors).locator('label'),
    httpsScheme: this.page.getByTestId('radio-option-https'),
    nodes: this.page.getByTestId('select-node-id-button'),
    noDiscoveryResults: this.page.getByTestId('discovered-instances').getByText('No instances found'),
    pgStatMonitor: this.page.getByRole('radio', { exact: true, name: 'PG Stat Monitor' }),
    rdsHeading: this.page.getByTestId('rds-instance').getByRole('heading'),
    unauthorized: this.page.getByTestId('unauthorized'),
  };
  messages = {
    disableCollectorsError: this.helperText(this.inputs.disableCollectors),
    hostRequired: this.helperText(this.inputs.host).filter({ hasText: 'Required field' }),
    maxQueryLengthError: this.helperText(this.inputs.maxQueryLength),
  };

  addRemoteTlsMongodb = async (
    serviceName: string,
    host: string,
    certificates: { ca: string; key: string },
  ) => {
    await this.fillRemoteDatabase('mongodb', 'pmm-server', {
      cluster: 'mongodb_remote_cluster',
      environment: 'mongodb_remote_cluster',
      host,
      port: '27017',
      serviceName,
    });
    await this.verifyTlsFieldsHidden([
      this.inputs.tlsCa,
      this.inputs.tlsCertificateFilePassword,
      this.inputs.tlsCertificateKey,
    ]);
    await this.buttons.useTls.check();
    await this.buttons.skipTlsVerify.check({ timeout: Timeouts.THIRTY_SECONDS });
    await this.inputs.tlsCa.fill(certificates.ca, { timeout: Timeouts.THIRTY_SECONDS });
    await this.inputs.tlsCertificateKey.fill(certificates.key);
    await this.configureRemoteInstance('mongodb');
  };

  addRemoteTlsMysql = async (
    serviceName: string,
    host: string,
    certificates: { ca: string; cert: string; key: string },
  ) => {
    await this.fillRemoteDatabase('mysql', 'pmm-server', {
      cluster: 'mysql_remote_cluster',
      environment: 'mysql_remote_cluster',
      host,
      password: 'pmm',
      port: '3306',
      serviceName,
      username: 'pmm',
    });
    await this.verifyTlsFieldsHidden();
    await this.fillTlsCertificates(certificates);
    await this.configureRemoteInstance('mysql');
  };

  addService = async () => {
    const [response] = await Promise.all([
      this.page.waitForResponse(
        (response) =>
          response.url().includes('v1/management/services') && response.request().method() === 'POST',
      ),
      this.buttons.addService.click({ timeout: Timeouts.THIRTY_SECONDS }),
    ]);

    return response;
  };

  configureRemoteInstance = async (instanceType: RemoteInstanceType) => {
    if (instanceType === 'mongodb') await this.buttons.mongodbProfiler.check();
    if (instanceType === 'postgresql') await this.buttons.pgStatStatements.check();
  };

  discoverAzure = async (credentials: {
    clientId: string;
    clientSecret: string;
    subscriptionId: string;
    tenantId: string;
  }) => {
    await this.buttons.azure.click();
    await this.inputs.azureClientId.fill(credentials.clientId);
    await this.inputs.azureClientSecret.fill(credentials.clientSecret);
    await this.inputs.azureTenantId.fill(credentials.tenantId);
    await this.inputs.azureSubscriptionId.fill(credentials.subscriptionId);
    await this.buttons.discover.click();
  };

  discoverRds = async (accessKey: string, secretKey: string) => {
    await this.buttons.rds.click({ timeout: Timeouts.THIRTY_SECONDS });
    await this.buttons.accessKeyMode.check({ timeout: Timeouts.THIRTY_SECONDS });
    await this.inputs.accessKey.fill(accessKey, { timeout: Timeouts.THIRTY_SECONDS });
    await this.inputs.secretKey.fill(secretKey);
    await this.buttons.discover.click();
  };

  fillDiscoveredInstanceFields = async (
    fields: Required<Omit<RemoteInstanceFields, 'database' | 'host' | 'metricsPath' | 'port'>>,
  ) => {
    await this.inputs.serviceName.fill(fields.serviceName);
    await this.inputs.username.fill(fields.username);
    await this.inputs.password.fill(fields.password);
    await this.inputs.environment.fill(fields.environment);
    await this.inputs.cluster.fill(fields.cluster);
    await this.inputs.replicationSet.fill(fields.replicationSet);
  };

  fillDiscoveredRdsInstance = async (
    awsCredentials: { accessKey: string; secretKey: string },
    fields: Parameters<AddInstancePage['fillRdsInstanceForm']>[0],
  ) => {
    await this.openDiscoveredRdsInstance(awsCredentials, fields.serviceName);
    await this.fillRdsInstanceForm(fields);
  };

  fillRdsInstanceForm = async (
    fields: Parameters<AddInstancePage['fillDiscoveredInstanceFields']>[0] & { tls?: boolean },
  ) => {
    await this.selectNode('pmm-server');

    if (fields.tls) {
      await this.buttons.useTls.check();
      await this.buttons.skipTlsVerify.check({ timeout: Timeouts.THIRTY_SECONDS });
    }

    await this.fillDiscoveredInstanceFields(fields);
  };

  fillRemoteDatabase = async (
    instanceType: RemoteInstanceType,
    nodeName: string,
    fields: RemoteInstanceFields,
  ) => {
    await this.builders.instanceType(instanceType).click({ timeout: Timeouts.THIRTY_SECONDS });
    await this.selectNode(nodeName);
    await this.fillRemoteFields(fields);
  };

  fillRemoteFields = async (fields: RemoteInstanceFields) => {
    await this.inputs.host.fill(fields.host, { timeout: Timeouts.ONE_MINUTE });

    if (fields.username) await this.inputs.username.fill(fields.username);
    if (fields.password) await this.inputs.password.fill(fields.password);
    if (fields.port) await this.inputs.port.fill(fields.port);
    if (fields.metricsPath) await this.inputs.metricsPath.fill(fields.metricsPath);

    await this.inputs.serviceName.fill(fields.serviceName);

    if (fields.environment) await this.inputs.environment.fill(fields.environment);
    if (fields.cluster) await this.inputs.cluster.fill(fields.cluster);
    if (fields.database) await this.inputs.database.fill(fields.database);
  };

  fillTlsCertificates = async (certificates: { ca: string; cert: string; key: string }) => {
    await this.buttons.useTls.check();
    await this.buttons.skipTlsVerify.check({ timeout: Timeouts.THIRTY_SECONDS });
    await this.inputs.tlsCa.fill(certificates.ca, { timeout: Timeouts.THIRTY_SECONDS });
    await this.inputs.tlsCert.fill(certificates.cert);
    await this.inputs.tlsKey.fill(certificates.key);
  };

  openDiscoveredAzureInstance = async (
    azureCredentials: Parameters<AddInstancePage['discoverAzure']>[0],
    instanceId: string,
  ) => {
    await this.discoverAzure(azureCredentials);
    await this.builders.discoveredInstance(instanceId).click({ timeout: Timeouts.THIRTY_SECONDS });
  };

  openDiscoveredRdsInstance = async (
    awsCredentials: { accessKey: string; secretKey: string },
    instanceId: string,
  ) => {
    await this.discoverRds(awsCredentials.accessKey, awsCredentials.secretKey);
    await this.builders.discoveredInstance(instanceId).click({ timeout: Timeouts.THIRTY_SECONDS });
  };

  parseUrl = async (url: string) => {
    await this.buttons.parseFromUrl.check({ timeout: Timeouts.THIRTY_SECONDS });
    await this.inputs.url.fill(url, { timeout: Timeouts.THIRTY_SECONDS });
    await this.buttons.setManually.check();
  };

  selectNode = async (nodeName: string) => {
    await this.elements.nodes.click({ timeout: Timeouts.ONE_MINUTE });
    await this.builders.nodeOption(nodeName).click({ timeout: Timeouts.THIRTY_SECONDS });
  };

  setAutoDiscoveryLimit = async (limit: string) => {
    await this.builders.radioLabel('Custom').click();
    await this.inputs.autoDiscoveryLimit.fill(limit);
  };

  verifyPgStatMonitorIsDefault = async () => {
    await expect(this.elements.pgStatMonitor).toBeChecked();
  };

  verifyRemoteFormFields = async (timeout = Timeouts.THIRTY_SECONDS) => {
    for (const field of [
      this.inputs.host,
      this.inputs.serviceName,
      this.inputs.port,
      this.inputs.username,
      this.inputs.password,
      this.inputs.environment,
      this.inputs.region,
      this.inputs.availabilityZone,
      this.inputs.replicationSet,
      this.inputs.cluster,
      this.inputs.customLabels,
      this.buttons.skipConnectionCheck,
    ]) {
      await expect(field).toBeVisible({ timeout });
    }
  };

  verifyTlsFieldsHidden = async (inputs = [this.inputs.tlsCa, this.inputs.tlsCert, this.inputs.tlsKey]) => {
    for (const input of inputs) {
      await expect(input).toBeHidden();
    }
  };

  private field(input: Locator) {
    return this.page.locator('.MuiFormControl-root', { has: input });
  }

  private helperText(input: Locator) {
    return this.field(input).locator('.MuiFormHelperText-root');
  }
}
