import BasePage from '../base.page';
import {
  LogLevel,
  logLevelLabels,
  MetricsMode,
  ServiceMetricsSettings,
  EndpointSettings,
  exporterMetricsState,
  MetricsScheme,
} from '@helpers/serviceMetrics.helper';
import { OptionField } from '@helpers/serviceOptions.helper';
import { QuerySource, querySources } from '@helpers/serviceQan.helper';
import { RdsAuthMode } from '@helpers/serviceRds.helper';
import { exporterTlsState, TlsCertificateField, tlsCertificateFields } from '@helpers/serviceTls.helper';
import { Timeouts } from '@helpers/timeouts';
import { AgentStatus, GetService, ServiceAgent } from '@interfaces/inventory';
import { expect, Response } from '@playwright/test';

export interface ServiceLabels {
  cluster: string;
  customLabels: Record<string, string>;
  environment: string;
  replicationSet: string;
}

interface ServiceConnection {
  agentPassword?: string;
  database?: string;
  password?: string;
  username: string;
}

interface ServiceTlsSettings {
  tls: boolean;
  tlsSkipVerify: boolean;
}

interface RdsCredentialsForm {
  awsAccessKey?: string;
  awsRoleArn?: string;
  awsSecretKey?: string;
  mode: RdsAuthMode;
}

interface SaveOptions {
  exporterId?: string;
  skipConnectionCheck?: boolean;
}

interface ConfirmDialogContent {
  clusterChanged: boolean;
  credentialsChanged: boolean;
  dropsCredentials: boolean;
  settingsChanged: boolean;
}

export default class EditServicePage extends BasePage {
  readonly url = 'pmm-ui/inventory/services';
  builders = {
    fieldByLabel: (label: RegExp | string) => this.elements.form.getByLabel(label),
    fieldError: (message: string) => this.elements.form.getByText(message, { exact: true }),
    logLevelOption: (logLevel: LogLevel) =>
      this.page.getByRole('listbox').getByRole('option', { exact: true, name: logLevelLabels[logLevel] }),
    metricsModeOption: (metricsMode: MetricsMode) =>
      this.elements.metricsSection.getByTestId(`radio-option-${metricsMode}`),
    querySourceOption: (querySource: QuerySource) =>
      this.elements.qanSection.getByTestId(`radio-option-${querySource}`),
    rdsAuthModeOption: (mode: RdsAuthMode) =>
      this.elements.rdsCredentials.getByTestId(`radio-option-${mode}`),
    rdsFieldError: (message: string) => this.elements.rdsCredentials.getByText(message, { exact: true }),
    rowActions: (serviceName: string) =>
      this.page
        .getByRole('row')
        .filter({ hasText: serviceName })
        .getByRole('button', { name: 'Row Actions' }),
    rowMenuItem: (name: string) => this.page.getByRole('menuitem', { exact: true, name }),
    schemeOption: (scheme: MetricsScheme) =>
      this.elements.connectionSection.getByTestId(`radio-option-${scheme}`),
    serviceDetailValue: (value: string) => this.elements.serviceDetails.getByText(value, { exact: true }),
    successMessage: (serviceName: string) =>
      this.page.getByText(`Service “${serviceName}” was changed. It is now ready to continue monitoring.`),
    text: (text: string) => this.page.getByText(text, { exact: true }),
    title: (serviceName: string) =>
      this.page.getByRole('heading', { name: `Editing “${serviceName}” service` }),
  };
  buttons = {
    cancel: this.page.getByTestId('edit-service-cancel'),
    confirmChanges: this.page.getByTestId('confirm-changes-modal-confirm'),
    saveChanges: this.page.getByTestId('edit-service-submit'),
  };
  elements = {
    clusterChangedWarning: this.page.getByTestId('cluster-changed-warning'),
    confirmModal: this.page.getByTestId('confirm-changes-modal'),
    connectionSection: this.page.getByTestId('connection-settings'),
    connectionTimeoutError: this.page.getByText('Enter a number of seconds, or leave blank'),
    credentialsChangedInfo: this.page.getByTestId('credentials-changed-info'),
    editableDetailFields: this.page
      .getByTestId('edit-service-form')
      .getByLabel(/^(Service name|Name|Node|Address|Port|Socket)$/),
    form: this.page.getByTestId('edit-service-form'),
    hostCredentialsWarning: this.page.getByTestId('host-credentials-warning'),
    logLevelOptions: this.page.getByRole('listbox').getByRole('option'),
    metricsSection: this.page.getByTestId('metrics-settings'),
    notFound: this.page.getByText('This service no longer exists.', { exact: true }),
    passwordKeptHint: this.page
      .getByTestId('connection-settings')
      .getByText('Leave blank to keep the current one'),
    qanSection: this.page.getByTestId('query-analytics-settings'),
    querySourceRestriction: this.page.getByTestId('query-source-restriction'),
    rdsCredentials: this.page.getByTestId('rds-credentials'),
    rdsHostCredentialsNote: this.page.getByTestId('rds-host-credentials-note'),
    serviceDetailControls: this.page
      .getByTestId('edit-service-form')
      .getByTestId('service-details')
      .locator('input, textarea, select, [contenteditable]'),
    serviceDetails: this.page.getByTestId('edit-service-form').getByTestId('service-details'),
    serviceNameLabels: this.page.getByTestId('edit-service-form').getByText(/^(Service name|Name)$/),
    settingsChangedInfo: this.page.getByTestId('settings-changed-info'),
    skipConnectionCheck: this.page.getByTestId('skip-connection-check'),
    unauthorized: this.page.getByTestId('unauthorized'),
  };
  inputs = {
    agentPassword: this.page.getByTestId('text-input-agent-password'),
    authenticationDatabase: this.page.getByTestId('text-input-authentication-database'),
    authenticationMechanism: this.page.getByTestId('text-input-authentication-mechanism'),
    autoDiscoveryLimit: this.page.getByTestId('text-input-auto-discovery-limit'),
    awsAccessKey: this.page.getByTestId('text-input-aws-access-key'),
    awsRoleArn: this.page.getByTestId('text-input-aws-role-arn'),
    awsSecretKey: this.page.getByTestId('text-input-aws-secret-key'),
    cluster: this.page.getByTestId('text-input-cluster'),
    collectionsLimit: this.page.getByTestId('text-input-collections-limit'),
    // Its own htmlInput props replace the ones peak-ui puts the test ID in, so the field has none.
    connectionTimeout: this.page.getByRole('spinbutton', { name: 'Connection timeout (seconds)' }),
    customLabels: this.page.getByTestId('text-input-custom-labels'),
    database: this.page.getByTestId('text-input-database'),
    disableCollectors: this.page.getByTestId('text-input-disable-collectors'),
    // The switches carry their test IDs on the MUI root, which wraps the checkbox input.
    disableCommentsParsing: this.page.getByTestId('switch-input-disable-comments-parsing').locator('input'),
    disableQueryExamples: this.page.getByTestId('switch-input-disable-query-examples').locator('input'),
    enableAllCollectors: this.page.getByTestId('switch-input-enable-all-collectors').locator('input'),
    enableDiagnosticDataHistograms: this.page
      .getByTestId('switch-input-enable-diagnostic-data-histograms')
      .locator('input'),
    environment: this.page.getByTestId('text-input-environment'),
    exposeExporter: this.page.getByTestId('switch-input-expose-exporter').locator('input'),
    extraDsnParams: this.page.getByTestId('text-input-extra-dsn-params'),
    group: this.page.getByTestId('text-input-group'),
    listenPort: this.page.getByTestId('text-input-listen-port'),
    logLevel: this.page.getByTestId('select-log-level-button'),
    logLevelValue: this.page.getByTestId('select-input-log-level'),
    maxExporterConnections: this.page.getByTestId('text-input-max-exporter-connections'),
    maxQueryLength: this.page.getByTestId('text-input-max-query-length'),
    maxSlowlogFileSize: this.page.getByTestId('text-input-max-slowlog-file-size'),
    metricsPath: this.page.getByTestId('text-input-metrics-path'),
    password: this.page.getByTestId('text-input-password'),
    replicationSet: this.page.getByTestId('text-input-replication-set'),
    skipConnectionCheck: this.page.getByTestId('skip-connection-check').locator('input'),
    statsCollections: this.page.getByTestId('text-input-stats-collections'),
    tablestatsGroupTableLimit: this.page.getByTestId('text-input-tablestats-group-table-limit'),
    tls: this.page.getByTestId('switch-input-tls').locator('input'),
    tlsCa: this.page.getByTestId('text-input-tls-ca'),
    tlsCert: this.page.getByTestId('text-input-tls-cert'),
    tlsCertificateKey: this.page.getByTestId('text-input-tls-certificate-key'),
    tlsCertificateKeyFilePassword: this.page.getByTestId('text-input-tls-certificate-key-file-password'),
    tlsKey: this.page.getByTestId('text-input-tls-key'),
    tlsSkipVerify: this.page.getByTestId('switch-input-tls-skip-verify').locator('input'),
    username: this.page.getByTestId('text-input-username'),
  };
  messages = {};

  editConnection = async ({ agentPassword, database, password, username }: ServiceConnection) => {
    if (database !== undefined) await this.inputs.database.fill(database);

    await this.inputs.username.fill(username);

    if (password !== undefined) await this.inputs.password.fill(password);
    if (agentPassword !== undefined) await this.inputs.agentPassword.fill(agentPassword);
  };

  editCustomLabels = async (customLabels: Record<string, string>) => {
    await this.inputs.customLabels.fill(this.toCustomLabelsText(customLabels));
  };

  editEndpoint = async ({
    group,
    listenPort,
    metricsPath,
    password,
    scheme,
    tlsSkipVerify,
    username,
  }: Partial<EndpointSettings> & { password?: string }) => {
    if (scheme) await this.builders.schemeOption(scheme).check();
    if (listenPort !== undefined) await this.inputs.listenPort.fill(listenPort);
    if (metricsPath !== undefined) await this.inputs.metricsPath.fill(metricsPath);
    if (username !== undefined) await this.inputs.username.fill(username);
    if (password !== undefined) await this.inputs.password.fill(password);
    if (tlsSkipVerify !== undefined) await this.inputs.tlsSkipVerify.setChecked(tlsSkipVerify);
    if (group !== undefined) await this.inputs.group.fill(group);
  };

  editMetrics = async ({
    connectionTimeout,
    exposeExporter,
    logLevel,
    metricsMode,
  }: Partial<ServiceMetricsSettings>) => {
    if (metricsMode) await this.builders.metricsModeOption(metricsMode).check();
    if (logLevel) {
      await this.inputs.logLevel.click();
      await this.builders.logLevelOption(logLevel).click();
    }
    if (exposeExporter !== undefined) await this.inputs.exposeExporter.setChecked(exposeExporter);
    if (connectionTimeout !== undefined) await this.inputs.connectionTimeout.fill(connectionTimeout);
  };

  editOption = async (field: OptionField, value: boolean | string) => {
    await (typeof value === 'boolean'
      ? this.inputs[field].setChecked(value)
      : this.inputs[field].fill(value));
  };

  editRdsCredentials = async ({ awsAccessKey, awsRoleArn, awsSecretKey, mode }: RdsCredentialsForm) => {
    await this.builders.rdsAuthModeOption(mode).check();

    if (awsAccessKey !== undefined) await this.inputs.awsAccessKey.fill(awsAccessKey);
    if (awsSecretKey !== undefined) await this.inputs.awsSecretKey.fill(awsSecretKey);
    if (awsRoleArn !== undefined) await this.inputs.awsRoleArn.fill(awsRoleArn);
  };

  editTls = async (
    { tls, tlsSkipVerify }: ServiceTlsSettings,
    certificates: Partial<Record<TlsCertificateField, string>> = {},
  ) => {
    await this.inputs.tls.setChecked(tls);
    await this.inputs.tlsSkipVerify.setChecked(tlsSkipVerify);

    for (const [field, value] of Object.entries(certificates)) {
      await this.inputs[field as TlsCertificateField].fill(value);
    }
  };

  open = async (serviceId: string) => {
    await this.page.goto(`${this.url}/${serviceId}/edit`);
    await expect(this.elements.form).toBeVisible({ timeout: Timeouts.THIRTY_SECONDS });
  };

  openFromServicesList = async (serviceName: string) => {
    await this.page.goto(`${this.url}?services.q=${encodeURIComponent(serviceName)}`);
    await this.builders.rowActions(serviceName).click({ timeout: Timeouts.THIRTY_SECONDS });
    await this.builders.rowMenuItem('Edit').click();
  };

  recordApiWrites = () => {
    const writes: string[] = [];

    // Custom methods named get, list or search are reads the API takes as a POST, such as the
    // services:getTypes the UI refetches after any inventory change.
    this.page.on('request', (request) => {
      const { pathname } = new URL(request.url());

      if (
        request.method() !== 'GET' &&
        /^\/v1\/(management|inventory)\//.test(pathname) &&
        !/:(get|list|search)\w*$/.test(pathname)
      ) {
        writes.push(`${request.method()} ${pathname}`);
      }
    });

    return writes;
  };

  saveChanges = async (
    serviceId: string,
    { exporterId, skipConnectionCheck = false }: SaveOptions = {},
  ): Promise<Response> => {
    const path = exporterId ? `/v1/inventory/agents/${exporterId}` : `/v1/management/services/${serviceId}`;

    await this.buttons.saveChanges.click();
    await expect(this.elements.confirmModal).toBeVisible();

    if (skipConnectionCheck) await this.inputs.skipConnectionCheck.check();

    const [response] = await Promise.all([
      // A connection check that cannot reach the database waits out its own 10 s timeout before the server answers.
      this.page.waitForResponse(
        (response) => response.url().includes(path) && response.request().method() === 'PUT',
        { timeout: Timeouts.THIRTY_SECONDS },
      ),
      this.buttons.confirmChanges.click(),
    ]);

    return response;
  };

  // pmm-managed saves an Agent status change over the whole Agent row, so a status the exporter reported while it
  // restarted can write the old settings back just after the save (PMM-15835); save again until they stay.
  saveUntilKept = async (
    serviceId: string,
    edit: () => Promise<void>,
    readStored: () => Promise<unknown>,
    expected: unknown,
    message: string,
  ) => {
    await expect(async () => {
      await this.open(serviceId);
      await edit();
      await this.verifySaved(await this.saveChanges(serviceId));
      await new Promise((resolve) => setTimeout(resolve, Timeouts.TWO_SECONDS));

      expect(await readStored(), message).toEqual(expected);
    }).toPass({ timeout: Timeouts.TWO_MINUTES });
  };

  // The form lists custom labels in the order the API returns them, which is sorted by name.
  toCustomLabelsText = (customLabels: Record<string, string>) =>
    Object.entries(customLabels)
      .toSorted(([a], [b]) => a.localeCompare(b))
      .map(([name, value]) => `${name}:${value}`)
      .join('\n');

  toLabels = ({ cluster, custom_labels, environment, replication_set }: GetService): ServiceLabels => ({
    cluster: cluster ?? '',
    customLabels: custom_labels ?? {},
    environment: environment ?? '',
    replicationSet: replication_set ?? '',
  });

  verifyConfirmDialog = async ({
    clusterChanged = false,
    credentialsChanged = false,
    dropsCredentials = false,
    settingsChanged = true,
  }: Partial<ConfirmDialogContent> = {}) => {
    await expect(this.elements.confirmModal).toBeVisible();
    await expect(this.elements.clusterChangedWarning).toBeVisible({ visible: clusterChanged });
    await expect(this.elements.settingsChangedInfo).toBeVisible({ visible: settingsChanged });
    await expect(this.elements.skipConnectionCheck).toBeVisible({ visible: settingsChanged });
    await expect(this.elements.credentialsChangedInfo).toBeVisible({ visible: credentialsChanged });
    await expect(this.elements.hostCredentialsWarning).toBeVisible({ visible: dropsCredentials });
  };

  // Passwords are never sent to the UI, so their fields always open empty.
  verifyConnection = async ({ database, username }: ServiceConnection) => {
    if (database !== undefined) await expect(this.inputs.database).toHaveValue(database);

    await expect(this.inputs.username).toHaveValue(username);

    for (const secret of [this.inputs.password, this.inputs.agentPassword]) {
      await expect(secret).toHaveAttribute('type', 'password');
      await expect(secret).toHaveValue('');
    }
  };

  verifyEndpoint = async ({
    group,
    listenPort,
    metricsPath,
    scheme,
    tlsSkipVerify,
    username,
  }: EndpointSettings) => {
    await expect(this.builders.schemeOption(scheme)).toBeChecked();
    await expect(this.inputs.listenPort).toHaveValue(listenPort);
    await expect(this.inputs.metricsPath).toHaveValue(metricsPath);
    await expect(this.inputs.username).toHaveValue(username);
    await expect(this.inputs.password).toHaveAttribute('type', 'password');
    await expect(this.inputs.password).toHaveValue('');
    await expect(this.inputs.tlsSkipVerify).toBeChecked({ checked: tlsSkipVerify });
    await expect(this.inputs.group).toBeVisible({ visible: group !== undefined });

    if (group !== undefined) await expect(this.inputs.group).toHaveValue(group);
  };

  verifyLabels = async (labels: ServiceLabels) => {
    await expect(this.inputs.environment).toHaveValue(labels.environment);
    await expect(this.inputs.cluster).toHaveValue(labels.cluster);
    await expect(this.inputs.replicationSet).toHaveValue(labels.replicationSet);
    await expect(this.inputs.customLabels).toHaveValue(this.toCustomLabelsText(labels.customLabels));
  };

  verifyLabelsChange = async (
    service: GetService,
    edits: ServiceLabels,
    getService: () => Promise<GetService>,
  ) => {
    await this.open(service.service_id);
    await this.verifyLabels(this.toLabels(service));

    await this.inputs.cluster.fill(edits.cluster);
    await this.inputs.environment.fill(edits.environment);
    await this.inputs.replicationSet.fill(edits.replicationSet);
    await this.editCustomLabels(edits.customLabels);

    await this.verifySaved(await this.saveChanges(service.service_id));
    await expect(this.builders.successMessage(service.service_name)).toBeVisible();
    await expect
      .poll(async () => this.toLabels(await getService()), {
        message: `${service.service_name} labels after edit`,
        timeout: Timeouts.THIRTY_SECONDS,
      })
      .toEqual(edits);

    await this.open(service.service_id);
    await this.verifyLabels(edits);
  };

  verifyLogLevelOptions = async (offered: LogLevel[]) => {
    await this.inputs.logLevel.click();
    await expect(this.elements.logLevelOptions).toHaveText(
      offered.map((logLevel) => logLevelLabels[logLevel]),
    );
    await this.page.keyboard.press('Escape');
  };

  verifyMetrics = async ({
    connectionTimeout,
    exposeExporter,
    logLevel,
    metricsMode,
  }: ServiceMetricsSettings) => {
    await expect(this.builders.metricsModeOption(metricsMode)).toBeChecked();
    await expect(this.inputs.logLevelValue).toHaveValue(logLevel);
    await expect(this.inputs.exposeExporter).toBeChecked({ checked: exposeExporter });
    await expect(this.inputs.connectionTimeout).toHaveValue(connectionTimeout);
  };

  verifyMetricsChange = async (
    serviceId: string,
    base: ServiceMetricsSettings,
    change: Partial<ServiceMetricsSettings>,
    getExporter: () => Promise<ServiceAgent>,
  ) => {
    const expected = { ...base, ...change };

    await this.editMetrics(change);
    await this.verifySaved(await this.saveChanges(serviceId));
    await expect
      .poll(async () => exporterMetricsState(await getExporter()), {
        message: `the exporter runs with ${JSON.stringify(change)}`,
        timeout: Timeouts.ONE_MINUTE,
      })
      .toEqual({ ...expected, status: AgentStatus.running });

    await this.open(serviceId);
    await this.verifyMetrics(expected);
  };

  verifyOption = async (field: OptionField, value: boolean | string) => {
    await (typeof value === 'boolean'
      ? expect(this.inputs[field]).toBeChecked({ checked: value })
      : expect(this.inputs[field]).toHaveValue(value));
  };

  verifyQuerySource = async (querySource: QuerySource, offered: QuerySource[]) => {
    for (const option of querySources) {
      const shown = offered.includes(option);

      await expect(this.builders.querySourceOption(option), `${option} offered`).toBeVisible({
        visible: shown,
      });

      if (shown) {
        await expect(this.builders.querySourceOption(option)).toBeChecked({
          checked: option === querySource,
        });
      }
    }
  };

  // The secret key is never sent to the UI, so its field always opens empty.
  verifyRdsCredentials = async (
    mode: RdsAuthMode,
    { awsAccessKey = '', awsRoleArn = '' }: Omit<RdsCredentialsForm, 'awsSecretKey' | 'mode'> = {},
  ) => {
    await expect(this.builders.rdsAuthModeOption(mode)).toBeChecked();
    await expect(this.inputs.awsAccessKey).toBeVisible({ visible: mode === RdsAuthMode.accessKey });
    await expect(this.inputs.awsSecretKey).toBeVisible({ visible: mode === RdsAuthMode.accessKey });
    await expect(this.inputs.awsRoleArn).toBeVisible({ visible: mode === RdsAuthMode.iamRole });
    await expect(this.elements.rdsHostCredentialsNote).toBeVisible({
      visible: mode === RdsAuthMode.hostCredentials,
    });

    if (mode === RdsAuthMode.accessKey) {
      await expect(this.inputs.awsAccessKey).toHaveValue(awsAccessKey);
      await expect(this.inputs.awsSecretKey).toHaveAttribute('type', 'password');
      await expect(this.inputs.awsSecretKey).toHaveValue('');
      await expect(this.inputs.awsSecretKey).toHaveAttribute(
        'placeholder',
        'Leave blank to keep the current secret key',
      );
    }
    if (mode === RdsAuthMode.iamRole) await expect(this.inputs.awsRoleArn).toHaveValue(awsRoleArn);
  };

  verifyRefused = async (response: Response, serviceId: string, reason: string) => {
    expect(response.status(), reason).not.toEqual(200);
    await expect(this.page).toHaveURL(new RegExp(`${serviceId}/edit$`));
  };

  verifySaved = async (response: Response) => {
    expect(response.status(), await response.text()).toEqual(200);
    await expect(this.page).toHaveURL(new RegExp(`${this.url}$`));
  };

  verifyServiceDetailsReadOnly = async (values: string[]) => {
    const { editableDetailFields, serviceDetailControls, serviceNameLabels } = this.elements;

    await expect(serviceNameLabels, 'the service name has no row of its own').toHaveCount(0);
    await expect(serviceDetailControls, 'the Service block has no form controls').toHaveCount(0);
    await expect(editableDetailFields, 'no field edits the service name, node or endpoint').toHaveCount(0);

    for (const value of values) {
      await expect(this.builders.serviceDetailValue(value)).toBeVisible();
    }

    await expect(this.buttons.saveChanges).toBeDisabled();
  };

  // Certificates are never sent to the UI, so the fields shown always open empty.
  verifyTls = async (
    { tls, tlsSkipVerify }: ServiceTlsSettings,
    shownCertificates: TlsCertificateField[],
  ) => {
    await expect(this.inputs.tls).toBeChecked({ checked: tls });
    await expect(this.inputs.tlsSkipVerify).toBeChecked({ checked: tlsSkipVerify });

    for (const field of tlsCertificateFields) {
      const shown = tls && shownCertificates.includes(field);

      await expect(this.inputs[field], `${field} field shown`).toBeVisible({ visible: shown });

      if (shown) await expect(this.inputs[field]).toHaveValue('');
    }
  };

  verifyTlsChange = async (
    serviceId: string,
    settings: ServiceTlsSettings,
    certificates: Partial<Record<TlsCertificateField, string>>,
    shownCertificates: TlsCertificateField[],
    getExporter: () => Promise<ServiceAgent>,
  ) => {
    await this.saveUntilKept(
      serviceId,
      () => this.editTls(settings, certificates),
      async () => {
        const { tls, tlsSkipVerify } = exporterTlsState(await getExporter());

        return { tls, tlsSkipVerify };
      },
      settings,
      'PMM Server keeps the saved TLS settings',
    );
    await expect
      .poll(async () => exporterTlsState(await getExporter()), {
        message: `the exporter runs with ${JSON.stringify(settings)}`,
        timeout: Timeouts.ONE_MINUTE,
      })
      .toEqual({ ...settings, status: AgentStatus.running });

    await this.open(serviceId);
    await this.verifyTls(settings, shownCertificates);
  };
}
