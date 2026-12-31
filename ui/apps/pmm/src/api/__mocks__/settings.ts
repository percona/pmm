import type { AxiosRequestConfig } from 'axios';
import {
  FrontendSettings,
  ReadonlySettings,
  Settings,
  UpdateSettingsPayload,
} from 'types/settings.types';

export const READONLY_SETTINGS_MOCK: ReadonlySettings = {
  updatesEnabled: true,
  telemetryEnabled: false,
  advisorEnabled: true,
  alertingEnabled: true,
  pmmPublicAddress: '',
  backupManagementEnabled: true,
  azurediscoverEnabled: false,
  enableAccessControl: false,
  extensionsEnabled: false,
  omEnabled: false,
};

export const SETTINGS_MOCK: Settings = {
  ...READONLY_SETTINGS_MOCK,
  metricsResolutions: {
    hr: '5s',
    mr: '10s',
    lr: '60s',
  },
  dataRetention: '2592000s',
  awsPartitions: ['aws'],
  enableInternalPgQan: false,
  defaultRoleId: 1,
  otel: {
    collectorEnabled: true,
    logsRetentionDays: 7,
    tracesRetentionDays: 7,
    maxDiskGb: 100,
    diskPauseEnabled: true,
    maskNames: ['badge_no', 'customer_pin'],
    maskPatterns: ['EMP-[0-9]{6}'],
  },
};

export const FRONTEND_SETTINGS_MOCK: FrontendSettings = {
  anonymousEnabled: false,
  appSubUrl: '',
  apps: {},
  buildInfo: {
    version: '',
    versionString: '',
  },
  exploreEnabled: true,
  featureToggles: {
    exploreMetrics: true,
  },
  unifiedAlertingEnabled: true,
  disableLoginForm: false,
  auth: {
    disableLogin: false,
  },
};

export const getSettings = vi.fn<
  (config?: AxiosRequestConfig) => Promise<Settings>
>(async () => SETTINGS_MOCK);

export const getReadonlySettings = vi.fn(
  async (): Promise<ReadonlySettings> => READONLY_SETTINGS_MOCK
);

export const getFrontendSettings = vi.fn(
  async (): Promise<FrontendSettings> => FRONTEND_SETTINGS_MOCK
);

export const updateSettings = vi.fn<
  (payload: UpdateSettingsPayload) => Promise<Settings>
>(async () => SETTINGS_MOCK);
