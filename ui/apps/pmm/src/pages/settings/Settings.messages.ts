import { type ConnectivityStatus } from '@pmm-extensions/api';
import { PERCONA_SUPPORT_CONTACT_URL } from 'lib/constants';

export const Messages = {
  title: 'Settings',
  tabs: {
    ssh: 'SSH key',
    metrics: 'Metrics resolution',
    advanced: 'Advanced settings',
    advisors: 'Advisors',
    otel: 'OTEL',
    serviceNow: 'ServiceNow connection',
  },
  advanced: {
    validation: {
      required: 'Required field',
      retentionRange: (min: number, max: number) =>
        `Value should be in the range from ${min} to ${max}`,
    },
    retentionLabel: 'Data retention',
    retentionTooltip:
      'How long PMM keeps collected data. Older data is automatically deleted.',
    retentionUnits: 'days',
    retentionLockedByHa:
      "Fixed by your high availability deployment. Change it with the chart's dataRetentionDays value and run helm upgrade.",
    retentionLink: 'https://per.co.na/data_retention',
    telemetryLabel: 'Telemetry',
    telemetryLink: 'https://per.co.na/telemetry',
    telemetryDialogLink: 'What we collect',
    telemetryTooltip:
      'Sends anonymous usage statistics to help improve PMM. No personal or database content is collected.',
    telemetrySummaryTitle:
      'We gather and send the following information to Percona:',
    updatesLabel: 'Check for updates',
    updatesLink: 'https://per.co.na/updates',
    updatesTooltip:
      'Option to check new versions and ability to update PMM from UI.',
    azureDiscoverLabel: 'Microsoft Azure monitoring',
    azureDiscoverTooltip:
      'Option to enable/disable Microsoft Azure DB instances discovery and monitoring',
    azureDiscoverLink: 'https://per.co.na/azure_monitoring',
    accessControl: 'Access control',
    accessControlTooltip:
      'Restrict data visibility based on user roles and labels.',
    accessControlLink: 'https://per.co.na/roles_permissions',
    openManagerLabel: 'Operations for MongoDB',
    openManagerTooltip:
      'Fleet management for Percona Server for MongoDB: the health of every MongoDB cluster PMM monitors, the nodes behind them, and provisioning. Appears under MongoDB in the menu. Turning it off hides those pages and stops the periodic collection; nothing already collected is deleted.',
    openManagerRequiresExtensions:
      'Needs PMM Extensions, which is not enabled on this server. Enable it first, then turn on Operations for MongoDB.',
    // Said instead of the generic "Settings updated" the first time it is turned
    // on. A toggle that reports success by naming nothing leaves the reader to
    // guess both what they enabled and where it went (P9).
    openManagerEnabled: 'Operations for MongoDB is now enabled.',
    openManagerEnabledAction: 'Open it',
    publicAddressLabel: 'Public address',
    publicAddressTooltip:
      'The address or hostname PMM Server will be accessible at.',
    publicAddressPlaceholder: 'https://...',
    publicAddressButton: 'Get from browser',
    alertingLabel: 'Percona Alerting',
    alertingTooltip: 'Option to enable/disable Percona Alerting features.',
    alertingLink: 'https://per.co.na/alerting',
    backupLabel: 'Backup Management',
    backupTooltip:
      'Enable scheduled and on-demand backups for supported databases.',
    backupLink: 'https://per.co.na/backup_management',
    enableInternalPgQanLabel: 'QAN for PMM Server',
    enableInternalPgQanTooltip:
      "Displays queries from PMM Server's internal PostgreSQL database in Query Analytics (QAN). Enable to troubleshoot PMM Server's database performance alongside your monitored instances.",
    enableInternalPgQanLink: 'https://per.co.na/qan-pmm-server',
    nativeQanLabel: 'Native Query Analytics UI',
    nativeQanTooltip:
      'Use the native PMM Query Analytics page instead of the Grafana QAN panel. Technical preview — Grafana QAN remains available via direct link.',
    nativeQanLink: 'https://per.co.na/pmm-feature-status',
    featureManagementLabel: 'Feature management',
    featureManagementDescription:
      'Enable or disable core PMM capabilities. Turning off unused features can help conserve system resources and simplify your navigation menu.',
    technicalPreviewLegend: 'Technical preview features',
    technicalPreviewDescription: 'These are technical preview features, ',
    technicalPreviewWarning: 'not recommended',
    technicalPreviewDescriptionSuffix:
      ' to be used in production environments. Read more about feature status',
    technicalPreviewLinkText: 'here.',
    developerPreviewLegend: 'Developer preview features',
    developerPreviewDescription: 'These are developer preview features, ',
    developerPreviewWarning: 'not recommended',
    developerPreviewDescriptionSuffix:
      ' to be used in production environments. They are earlier than a technical preview and change without notice. Read more about feature status',
    developerPreviewLinkText: 'here.',
  },
  advisors: {
    validation: {
      required: 'Fill in this field.',
      retentionRange: (min: number, max: number) =>
        `Enter a value from ${min} to ${max}`,
      emailsRequired:
        'Add at least one recipient, or turn Advisor notifications off',
      severitiesRequired:
        'Select at least one severity, or turn Advisor notifications off',
      emailInvalid: (email: string) => `Not a valid address: ${email}`,
      emailsMax: (max: number) => `Enter up to ${max} recipients`,
    },
    advisorsLabel: 'Advisors',
    advisorsLink: 'https://per.co.na/advisors',
    advisorsTooltip:
      'Check your services for security, performance and configuration issues. Turn Advisors off to stop all checks and schedules.',
    advisorRetentionLabel: 'Advisor history retention',
    advisorRetentionTooltip:
      'Keep Advisor results long enough to compare runs over time. PMM deletes older runs and their results automatically.',
    retentionUnits: 'days',
    advisorNotificationsLabel: 'Advisor notifications',
    advisorNotificationsTooltip:
      'Get an email report after each Advisor run that finds issues, so you learn about them without opening PMM.',
    advisorSeveritiesLabel: 'Default severities',
    advisorSeveritiesTooltip: 'PMM emails only findings at these severities.',
    advisorEmailsLabel: 'Default recipients',
    advisorEmailsTooltip: 'Up to 20 addresses, separated by commas or spaces',
    schedulesOverride:
      'Each Advisor schedule emails these recipients and severities unless it sets its own. Manage schedules in the',
    schedulerLink: 'Scheduler',
    sendTestEmail: 'Send test email',
    sendTestEmailPending: 'Sending…',
    sendTestEmailTooltip:
      'Sends a sample report to the recipients above for the selected severities, unsaved changes included. No checks are run.',
    sendTestEmailSuccess: (recipients: string) =>
      `Test email sent to ${recipients}`,
  },
  metrics: {
    label: 'Metrics resolution',
    link: 'https://per.co.na/metrics_resolution',
    options: {
      rare: 'Rare',
      standard: 'Standard',
      frequent: 'Frequent',
      custom: 'Custom',
    },
    intervals: {
      low: 'Low',
      medium: 'Medium',
      high: 'High',
    },
    tooltip:
      'How often PMM collects metrics, in seconds. Lower values provide more detail but use more resources.',
    validation: {
      required: 'Required',
      minMax: (min: number, max: number) => `Must be between ${min} and ${max}`,
    },
  },
  ssh: {
    label: 'SSH key',
    link: 'https://per.co.na/ssh_key',
    tooltip:
      'Paste your public SSH key (ssh-rsa format) to enable SSH access to PMM Server.',
    placeholder: 'ssh-rsa AAAA...',
    validation: {
      invalidFormat: 'Enter a valid SSH public key (e.g. ssh-rsa, ssh-ed25519)',
    },
  },
  serviceNow: {
    label: 'ServiceNow connection',
    description:
      "Connect this PMM instance to Percona's ServiceNow to enable features like Support Diagnostics. Once connected, all PMM users can work with your organization's support cases directly from PMM.",
    // Step 1 — obtaining the credentials. Both links go to the same shortlink:
    // requesting credentials and buying a subscription are the same Support
    // conversation, and the two labels say which one the reader wants.
    getCredentialsStep: '1. Get your credentials',
    getCredentialsBody:
      'Open a Percona Support ticket to request a ServiceNow API key and client token.',
    requestCredentials: 'Request ServiceNow credentials',
    requestCredentialsLink: PERCONA_SUPPORT_CONTACT_URL,
    subscriptionPrompt: 'No Percona Support subscription?',
    subscriptionLink: PERCONA_SUPPORT_CONTACT_URL,
    subscriptionLinkText: 'Get Percona Support',
    // Step 2 — entering them.
    connectStep: '2. Connect',
    connectBody: 'Enter the credentials from your Percona Support ticket.',
    endpointLabel: 'ServiceNow endpoint (optional)',
    endpointHelper:
      'Leave it empty to use the default endpoint https://percona.service-now.com',
    // Copy for the credentials this PMM version's delivery plan is known to
    // declare. A name not listed here is a side-car build the UI has no copy for, so
    // it falls back to the generic label and helper below.
    secretCopy: {
      sn_api_key: {
        label: 'ServiceNow API key',
        helper: "Authenticates PMM with Percona's ServiceNow.",
      },
      client_token: {
        label: 'Client token',
        helper: 'Identifies your PMM instance to ServiceNow.',
      },
    } as Record<string, { label: string; helper: string }>,
    secretHelper: (name: string) => `Saved as "${name}".`,
    revealSecret: 'Show value',
    hideSecret: 'Hide value',
    noSecrets:
      "This PMM version's delivery plan declares no credentials, so only the ServiceNow endpoint can be set here.",
    submit: 'Verify and connect',
    submitting: 'Connecting…',
    cancelRenew: 'Cancel',
    // The connection as it stands. Only the endpoint is shown: PMM stores no
    // author or timestamp for a saved setting, so the rest of the design's
    // detail row waits on a side-car endpoint that can answer it.
    connectedTitle: 'ServiceNow connected',
    endpointDetailLabel: 'Endpoint',
    defaultEndpoint: 'https://percona.service-now.com',
    renew: 'Renew credentials',
    saveSuccess: 'ServiceNow connection to PMM successfully established.',
    driftedWarning:
      'The saved credentials no longer match what this PMM version expects. Enter them again to reconnect.',
    unavailable:
      "This PMM version doesn't include diagnostics delivery, so there's nothing to connect.",
    retry: 'Try again',
    disconnect: 'Disconnect',
    disconnectTitle: 'Disconnect ServiceNow?',
    disconnectBody:
      'PMM will forget the stored endpoint and credentials, and Support Diagnostics will stop sending results until they are supplied again.',
    disconnectConfirm: 'Disconnect',
    disconnectCancel: 'Cancel',
    disconnectSuccess: 'ServiceNow connection removed',
    // The delivery connectivity probe. The side-car classifies every probe into one of
    // `ConnectivityStatusEnum`'s members, so the record is checked against the
    // generated union — `satisfies`, not `as`, so a member added to the side-car fails
    // to compile here rather than being asserted away and rendering nothing.
    // A member this build has never heard of still falls back to `unknown`
    // below at runtime.
    test: {
      action: 'Test connection',
      testing: 'Testing…',
      statuses: {
        reachable: 'ServiceNow answered. This connection works.',
        auth_failed:
          'ServiceNow rejected the stored credentials. Renew them and test again.',
        error:
          'ServiceNow answered with an error. Check the endpoint, and renew the credentials if it keeps failing.',
        unreachable:
          "Couldn't reach the ServiceNow endpoint. Check the endpoint and that this PMM server can reach it.",
        ssl_error:
          "The ServiceNow endpoint's certificate couldn't be verified.",
        timeout: "ServiceNow didn't answer in time. Try again.",
        not_configured:
          "There's nothing to test yet — connect ServiceNow first.",
        inputs_drifted:
          'The saved credentials no longer match what this PMM version expects. Renew them to reconnect.',
        // Not an error and not the operator's doing: this image's delivery plan
        // declares no probe, so there is nothing to reach out to.
        probe_undeclared:
          "This PMM version doesn't ship a connectivity test for ServiceNow, so there's nothing to check. The saved connection is unaffected.",
      } satisfies Record<ConnectivityStatus, string>,
      unknown: {
        reachable: 'ServiceNow answered. This connection works.',
        unreachable: "ServiceNow couldn't be reached.",
      },
      // A test that never ran. Deliberately separate from the save errors
      // below: a refused probe says nothing about whether the connection could
      // be saved, and telling an operator to ask an administrator to "save it"
      // answers a question they did not ask.
      errors: {
        forbidden:
          "Your account isn't allowed to test this connection. A PMM administrator can run it.",
        unauthenticated:
          "Your session isn't valid for this action anymore. Reload the page and try again.",
        unreachable:
          "Couldn't reach the Support Diagnostics service to run the test. The saved connection is unchanged.",
        generic: "Couldn't run the test. The saved connection is unchanged.",
      },
    },
    loading: 'Loading the ServiceNow connection…',
    validation: {
      invalidUrl: 'Enter a valid URL (e.g. https://example.service-now.com/)',
      required: 'Required field',
    },
    errors: {
      forbidden:
        "Your account isn't allowed to change this connection. A PMM administrator has to save it.",
      unauthenticated:
        "Your session isn't valid for this action anymore. Reload the page and try again.",
      unreachable:
        "Couldn't reach the Support Diagnostics service. The previous configuration is unchanged.",
      generic:
        "Couldn't save the connection. The previous configuration is unchanged.",
      loadFailed:
        "Couldn't load the ServiceNow connection. This is usually temporary — try again, or reload the page.",
    },
  },
  service: {
    success: 'Settings updated',
  },
  tooltipLinkText: 'Read more',
  unauthorized: 'Insufficient access permissions.',
  applyChanges: 'Apply changes',
  applying: 'Applying...',
  otel: {
    server: {
      title: 'Server OTEL',
      description:
        'Enable the OTEL collector on PMM Server (OTLP receiver) and set ClickHouse retention for logs, traces, and metrics.',
      collectorEnabledLabel: 'OTEL collector enabled',
      logsRetentionLabel: 'Log retention (days)',
      tracesRetentionLabel: 'Trace retention (days)',
      metricsRetentionLabel: 'Metrics retention (days)',
      retentionHelp:
        'Unless you change them, these follow the Data retention in Advanced settings. Enter 0 to make one follow it again.',
      disabledWarning:
        'When disabled, PMM Server stops receiving OTLP logs from agents. Existing ClickHouse data is kept until TTL expires.',
    },
    presets: {
      title: 'Log parser presets',
      summary: (builtIn: number, custom: number) =>
        `${builtIn} built-in + ${custom} custom preset${custom === 1 ? '' : 's'}.`,
      rawNote:
        'Use preset name raw for unparsed log lines (not stored as a DB row).',
      addButton: 'Add preset',
      loading: 'Loading presets…',
      loadError: 'Failed to load log parser presets.',
      builtIn: 'Built-in',
      custom: 'Custom',
      usedBy: (n: number) => `Used by ${n} collector${n === 1 ? '' : 's'}`,
      edit: 'Edit',
      delete: 'Delete',
      deleteBlocked: 'Remove this preset from all collectors before deleting',
      deleteConfirm: (name: string) => `Delete custom preset "${name}"?`,
      deleted: 'Preset deleted',
      saved: 'Preset saved',
      createTitle: 'Add log parser preset',
      editTitle: 'Edit log parser preset',
      nameLabel: 'Name',
      nameHelp:
        'Letters, digits, underscore; must start with a letter (used in pmm-admin and log_sources).',
      descriptionLabel: 'Description',
      yamlLabel: 'Operator YAML',
      lineStartLabel: 'Line start pattern (multi-line entries)',
      lineStartHelp:
        "Optional regex matching the first line of each log entry. Lines that don't match are joined to the previous entry (e.g. multi-line SQL statements). Leave empty for one entry per line.",
      yamlHelp:
        'YAML array of OTEL filelog operator objects (must include type on each item). Quote regex values and put each field on its own line.',
      invalidName: 'Invalid preset name',
      cancel: 'Cancel',
      save: 'Save',
      saving: 'Saving…',
    },
    collectors: {
      title: 'Log collectors',
      description:
        'OTEL collector agents on monitored nodes tail log files using parser presets. Install with pmm-admin add otel on nodes that do not appear here.',
      loading: 'Loading collectors…',
      loadError: 'Failed to load OTEL collectors.',
      empty:
        'No OTEL collector agents found. Run pmm-admin add otel on a node with pmm-agent.',
      agentMeta: (id: string, status: string, count: number) =>
        `Agent ${id} · ${status} · ${count} log source${count === 1 ? '' : 's'}`,
      configure: 'Configure log sources',
      configureTitle: (node: string) => `Log sources — ${node}`,
      configureHelp:
        'Each path is tailed by the node OTEL collector using the selected parser preset.',
      pathLabel: 'Log file path',
      presetLabel: 'Parser preset',
      addSource: 'Add log source',
      noSources: 'No log sources configured.',
      cancel: 'Cancel',
      save: 'Save',
      saving: 'Saving…',
      saved: 'Log sources updated',
    },
  },
};
