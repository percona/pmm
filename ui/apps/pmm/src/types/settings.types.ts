import { Severity } from './severity.types';

export interface ReadonlySettings {
  updatesEnabled: boolean;
  telemetryEnabled: boolean;
  advisorEnabled: boolean;
  alertingEnabled: boolean;
  nativeQanEnabled: boolean;
  pmmPublicAddress: string;
  backupManagementEnabled: boolean;
  azurediscoverEnabled: boolean;
  enableAccessControl: boolean;
  extensionsEnabled: boolean;
  omEnabled: boolean;
}

export interface MetricsResolutions {
  hr: string;
  mr: string;
  lr: string;
}

/** common.StringArray — lets the API tell an unset list from one cleared to empty. */
export interface StringArray {
  values: string[];
}

export interface GetReadonlySettingsResponse {
  settings: ReadonlySettings;
}

export interface Settings extends ReadonlySettings {
  updateSnoozeDuration?: string;
  metricsResolutions?: MetricsResolutions;
  dataRetention?: string;
  sshKey?: string;
  awsPartitions?: string[];
  advisorHistoryRetention?: string;
  advisorNotificationsEnabled?: boolean;
  advisorNotificationSeverities?: Severity[];
  advisorNotificationEmailAddresses?: string[];
  telemetrySummaries?: string[];
  enableInternalPgQan?: boolean;
  defaultRoleId?: number;
  otel?: OtelSettings;
}

export interface OtelSettings {
  collectorEnabled?: boolean;
  collector_enabled?: boolean;
  logsRetentionDays?: number;
  logs_retention_days?: number;
  tracesRetentionDays?: number;
  traces_retention_days?: number;
  metricsRetentionDays?: number;
  metrics_retention_days?: number;
}

/** Payload for PUT /server/settings - partial updates supported */
export interface UpdateSettingsPayload {
  sshKey?: string;
  metricsResolutions?: MetricsResolutions;
  dataRetention?: string;
  pmmPublicAddress?: string;
  enableTelemetry?: boolean;
  enableAlerting?: boolean;
  enableAdvisor?: boolean;
  advisorHistoryRetention?: string;
  enableAdvisorNotifications?: boolean;
  advisorNotificationSeverities?: Severity[];
  advisorNotificationEmailAddresses?: StringArray;
  enableBackupManagement?: boolean;
  enableAzurediscover?: boolean;
  enableUpdates?: boolean;
  enableAccessControl?: boolean;
  enableInternalPgQan?: boolean;
  enableNativeQan?: boolean;
  awsPartitions?: string[];
  otel?: {
    collectorEnabled?: boolean;
    logsRetentionDays?: number;
    tracesRetentionDays?: number;
    metricsRetentionDays?: number;
  };
  enableOm?: boolean;
}

export interface FrontendSettings extends GetFrontendSettingsResponse {}

export interface GetSettingsResponse {
  settings: Settings;
}

export interface GetFrontendSettingsResponse {
  anonymousEnabled: boolean;
  appSubUrl: string;
  apps: Record<string, GrafanaApp>;
  buildInfo: GrafanaBuildInfo;
  exploreEnabled: boolean;
  featureToggles: {
    exploreMetrics: boolean;
  };
  unifiedAlertingEnabled: boolean;
  disableLoginForm: boolean;
  auth: {
    disableLogin: boolean;
  };
  /** The data sources the user can query, by name. */
  datasources?: Record<string, GrafanaDataSourceRef>;
}

export interface GrafanaDataSourceRef {
  uid: string;
  type: string;
}

export interface GrafanaBuildInfo {
  version: string;
  versionString: string;
}

export interface GrafanaApp {
  id: string;
  preload: boolean;
}
