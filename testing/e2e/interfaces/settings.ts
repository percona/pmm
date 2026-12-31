export interface SettingsResponse {
  settings: {
    advisor_enabled: boolean;
    advisor_notification_email_addresses: string[];
    advisor_notification_severities: string[];
    advisor_notifications_enabled: boolean;
    alerting_enabled: boolean;
    azurediscover_enabled: boolean;
    backup_management_enabled: boolean;
    data_retention: string;
    default_role_id?: number | string;
    enable_access_control: boolean;
    om_enabled?: boolean;
    pmm_public_address: string;
    telemetry_enabled?: boolean;
    telemetry_summaries: string[];
    updates_enabled: boolean;
  };
}
