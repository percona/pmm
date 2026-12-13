import { GRAFANA_SUB_PATH } from '@pmm/shared';
import {
  AdvisorCheckResultStatus,
  AdvisorTechnology,
} from 'types/advisors.types';
import { Severity } from 'types/severity.types';
import { ManagedServiceType, ServiceType } from 'types/services.types';

export const PMM_TITLE = 'Percona Monitoring and Management';
// todo: remove completely in a follow up to reduce current scope
export const PMM_NEW_NAV_PATH = '';
export { GRAFANA_SUB_PATH };
export const PMM_BASE_PATH = `/pmm-ui${PMM_NEW_NAV_PATH}`;
export const PMM_NEW_NAV_GRAFANA_PATH = `${PMM_NEW_NAV_PATH}${GRAFANA_SUB_PATH}`;
export const PMM_HOME_URL = `${GRAFANA_SUB_PATH}/d/pmm-home`;
export const PMM_LOGIN_URL = `${GRAFANA_SUB_PATH}/login`;
export const PMM_LOGOUT_URL = `${GRAFANA_SUB_PATH}/logout`;
/** Shared so useFirstLoginRedirect's boot check and auth.returnTo's rejection list cannot drift. */
export const GRAFANA_HOME_PATHS: string[] = [
  GRAFANA_SUB_PATH,
  `${GRAFANA_SUB_PATH}/`,
];
export const PMM_SETTINGS_URL = `${PMM_BASE_PATH}/settings`;
export const PMM_ASSISTANT_PATH = `${PMM_NEW_NAV_PATH}/assistant`;
export const PMM_LOGS_PATH = `${PMM_NEW_NAV_PATH}/logs`;
export const PMM_ASSISTANT_CONFIG_PATH = `${PMM_NEW_NAV_PATH}/configuration/assistant`;
export const PMM_ASSISTANT_CONFIG_URL = `/pmm-ui${PMM_ASSISTANT_CONFIG_PATH}/configuration`;
export const PMM_AI_AGENTS_PATH = `${PMM_NEW_NAV_PATH}/ai-agents`;
export const PMM_AI_AGENT_RUNS_PATH = `${PMM_AI_AGENTS_PATH}/runs`;
export const PMM_AI_INVENTORY_PATH = `${PMM_AI_AGENTS_PATH}/agents`;
export const aiAgentUrl = (name: string) =>
  `${PMM_AI_INVENTORY_PATH}/${encodeURIComponent(name)}`;
export const PMM_AI_APPROVALS_PATH = `${PMM_AI_AGENTS_PATH}/approvals`;
export const PMM_AI_ROLES_PATH = `${PMM_AI_AGENTS_PATH}/roles`;
// AI agent alerts are Grafana alert rules labelled category=ai-agents, in the folder AI agents.
export const PMM_AI_ALERT_RULES_URL = `${PMM_NEW_NAV_GRAFANA_PATH}/alerting/list?${new URLSearchParams({ search: 'label:category=ai-agents' })}`;
export const PMM_AI_AUDIT_PATH = `${PMM_AI_AGENTS_PATH}/audit`;
// AI agent settings are a tab of Settings; the content switch sits with the OTEL collector that strips content.
export const PMM_AI_SETTINGS_PATH = `${PMM_NEW_NAV_PATH}/settings/ai-agents`;
export const PMM_AI_CONTENT_SETTINGS_PATH = `${PMM_NEW_NAV_PATH}/settings/otel`;
// Everything people read about agents lives in these Grafana dashboards, tagged ai-agents.
export const AI_DASHBOARD_UIDS = {
  overview: 'ai-agents-overview',
  details: 'ai-agent-details',
  coding: 'claude-code-usage',
  llm: 'ai-agent-llm',
  sql: 'ai-agent-sql',
} as const;
export const aiDashboardUrl = (
  uid: (typeof AI_DASHBOARD_UIDS)[keyof typeof AI_DASHBOARD_UIDS],
  vars?: Record<string, string>
) =>
  `${PMM_NEW_NAV_GRAFANA_PATH}/d/${uid}${vars ? `?${new URLSearchParams(Object.entries(vars).map(([k, v]) => [`var-${k}`, v]))}` : ''}`;
export const agentRunUrl = (traceId: string) =>
  `${PMM_AI_AGENT_RUNS_PATH}/${encodeURIComponent(traceId)}`;
// The AI agent API of pmm-managed.
export const AI_GOVERNANCE_API_URL = '/v1/ai-agents/';
export const PMM_HELP_PATH = `${PMM_NEW_NAV_PATH}/help`;
export const PMM_NEW_NAV_UPDATES_PATH = `${PMM_NEW_NAV_PATH}/updates`;
export const PMM_SUPPORT_URL = 'https://per.co.na/pmm_documentation';
export const PMM_DOCS_UPDATES_URL = 'https://per.co.na/pmm-upgrade';
export const PMM_DOCS_UPDATE_CLIENT_URL = 'https://per.co.na/pmm-upgrade-agent';
export const PMM_DOCS_INVENTORY_SERVICES_URL =
  'https://per.co.na/pmm/inventory_services';
export const PMM_NEW_NAV_HOME_URL = `${PMM_NEW_NAV_PATH}/graph/d/pmm-home`;
export const PMM_INVENTORY_PATH = `${PMM_NEW_NAV_PATH}/inventory`;
export const PMM_INVENTORY_SERVICES_PATH = `${PMM_INVENTORY_PATH}/services`;
export const PMM_INVENTORY_NODES_PATH = `${PMM_INVENTORY_PATH}/nodes`;
export const PMM_INVENTORY_AI_AGENTS_PATH = `${PMM_INVENTORY_PATH}/ai-agents`;
export const PMM_ADD_SERVICE_URL = `${PMM_NEW_NAV_GRAFANA_PATH}/add-instance`;
export const PMM_QAN_URL = `${PMM_NEW_NAV_GRAFANA_PATH}/d/pmm-qan/pmm-query-analytics`;

// PMM Extensions apps mounted as native PMM routes. Shared by the router (route paths and
// each plugin's `routeBase`) and the navigation builder (`url` / `matches`), so
// the two cannot drift: a plugin's absolute nav links resolve against
// `routeBase`, and a mismatch silently sends them outside the mount.
// Every other schema-driven app is mounted under `EXTENSIONS_PATH` by slug.
export const EXTENSIONS_PATH = `${PMM_NEW_NAV_PATH}/extensions`;
export const EXTENSIONS_ATW_PATH = `${EXTENSIONS_PATH}/atw`;
export const EXTENSIONS_MYSQL_BACKUPS_PATH = `${EXTENSIONS_PATH}/mysql-backups`;

// In-app (router-relative, no basename) path of the settings tab that owns the
// ServiceNow connection — handed to the Support diagnostics app so its disabled
// send control can point an administrator at the thing that unblocks it.
export const PMM_SERVICENOW_SETTINGS_PATH = `${PMM_NEW_NAV_PATH}/settings/servicenow-connection`;

export const PERCONA_SUPPORT_URL = 'https://www.percona.com/services/support';
// Short link Support hands out for subscription and credential requests.
export const PERCONA_SUPPORT_CONTACT_URL = 'https://per.co.na/support';

// OM (OpenManager) is a PMM page, not a PMM Extensions one. Its API is pmm-managed's own
// `/v1/om`, authorised by the Grafana session, and no request it makes needs a PMM Extensions
// bearer -- which is why it sits beside the PMM Extensions mounts above rather than under them.
export const OM_PATH = `${PMM_NEW_NAV_PATH}/operations`;

export const INTERVALS_MS = {
  // 5 mins
  SERVICE_TYPES: 300000,
  // 1 min
  SERVER_VERSION: 60000,
};

export const ADVISOR_TECHNOLOGY: Record<AdvisorTechnology, string> = {
  [AdvisorTechnology.mysql]: 'MySQL',
  [AdvisorTechnology.postgresql]: 'PostgreSQL',
  [AdvisorTechnology.mongodb]: 'MongoDB',
  [AdvisorTechnology.unspecified]: 'Unspecified',
};

export const MANAGED_SERVICE_TYPE: Record<ManagedServiceType, string> = {
  [ManagedServiceType.mysql]: 'MySQL',
  [ManagedServiceType.postgresql]: 'PostgreSQL',
  [ManagedServiceType.mongodb]: 'MongoDB',
  [ManagedServiceType.proxysql]: 'ProxySQL',
  [ManagedServiceType.haproxy]: 'HAProxy',
  [ManagedServiceType.valkey]: 'Valkey',
  [ManagedServiceType.external]: 'External',
};

export const ADVISOR_RESULT_STATUS: Record<AdvisorCheckResultStatus, string> = {
  [AdvisorCheckResultStatus.ok]: 'OK',
  [AdvisorCheckResultStatus.failed]: 'Failed',
  [AdvisorCheckResultStatus.error]: 'Error',
  [AdvisorCheckResultStatus.pending]: 'Pending',
  [AdvisorCheckResultStatus.notRun]: 'Not run',
  [AdvisorCheckResultStatus.unspecified]: 'Unspecified',
};

export const SEVERITY: Record<Severity, string> = {
  [Severity.emergency]: 'Emergency',
  [Severity.alert]: 'Alert',
  [Severity.critical]: 'Critical',
  [Severity.error]: 'Error',
  [Severity.warning]: 'Warning',
  [Severity.notice]: 'Notice',
  [Severity.info]: 'Info',
  [Severity.debug]: 'Debug',
  [Severity.unspecified]: 'Unspecified',
};

export const ALL_SERVICE_TYPES = [
  ServiceType.external,
  ServiceType.haproxy,
  ServiceType.mongodb,
  ServiceType.mysql,
  ServiceType.posgresql,
  ServiceType.proxysql,
  ServiceType.valkey,
];

// 5 seconds
export const SHOW_UPDATE_INFO_DELAY_MS = 5000;
// 1 hour
export const SHOW_UPDATE_MODAL_AFTER_MS = 60 * 60 * 1000;
// 15 minutes — long enough for credential entry, an SSO round trip or a password reset, short
// enough that a user who wandered off is not dropped onto a stale deep link
export const AUTH_RETURN_TO_TTL_MS = 15 * 60 * 1000;
// 10 seconds — a restore that bounces straight back to login turns over in milliseconds, so this
// is wide enough to break that loop and far too narrow to catch a session that expires later on
// the very page we restored
export const AUTH_RETURN_TO_LOOP_WINDOW_MS = 10 * 1000;
// 7 days — UI-owned snooze window (settings update_snooze_duration was removed)
export const DEFAULT_UPDATE_SNOOZE_DURATION_MS = 7 * 24 * 60 * 60 * 1000;
// QA/dev only: localStorage.setItem(UPDATE_SNOOZE_DURATION_OVERRIDE_KEY, '10000')
export const UPDATE_SNOOZE_DURATION_OVERRIDE_KEY =
  'pmm-ui.dev.updateSnoozeDurationMs';

export const DOCS_URLS = {
  qan: 'https://per.co.na/QAN',
  forums: 'https://per.co.na/PMM3_forums',
  editingLabels: 'https://per.co.na/editing_labels',
};

export const TIME_FORMAT = 'yyyy-MM-dd HH:mm:ss';
