export const Messages = {
  intro:
    'How PMM connects to the two doors it controls for AI agents, and where it sends their audit events. What PMM stores of prompts and answers is set on the OTEL tab.',
  sections: {
    gateway: 'Gateway',
    export: 'Export to SIEM',
    identity: 'Agent identity',
    database: 'Database access for agents',
  },
  contentIntro:
    'AI agents send their traces to this OTEL collector. It removes what they sent to models and what models answered, unless you store that content here.',
  save: 'Save',
  saved: 'Settings saved',
  viewer: 'Only admins can change these settings.',
  gateway: {
    title: 'Your LLM gateway',
    intro:
      'PMM connects to your LiteLLM gateway with its admin key, the way it connects to a database. Through it, PMM sets budgets and allowed models, blocks agents and issues short-lived keys. Agents that call models another way are observed only.',
    kind: 'Gateway type',
    litellm: 'LiteLLM',
    url: 'Gateway URL',
    urlHelp:
      'The admin API PMM calls, for example http://litellm.internal:4000',
    key: 'Admin key',
    keyHelp: 'Stored encrypted in PMM and never shown again.',
    keySaved: 'A key is saved. Leave empty to keep it.',
    publicUrl: 'URL for agents (optional)',
    publicUrlHelp:
      'The URL agents outside PMM use, if it differs from the gateway URL.',
    fromEnvironment:
      'This gateway is set by environment variables on PMM Server. Saving a URL here takes over from them.',
    outageBypass: 'Outage bypass',
    outageBypassHelp:
      'Tells agents that support it, such as the Claude Code runner setup, to call the model provider directly while the gateway does not answer. PMM itself reroutes nothing. Blocks, budgets and per-person keys do not apply to those calls.',
    outageBypassOn: 'Outage bypass is on',
    outageBypassOff: 'Outage bypass is off',
    agentUrl: 'Agents send model and MCP calls to',
    missingModels: (models: string[]) =>
      `The gateway does not serve ${models.join(', ')}, which your agents use. Add these models to it, or those agents fail.`,
    changed: (ago: string) => `changed ${ago}`,
    test: 'Test connection',
    testDirty: 'Save first: the test uses the saved URL and key.',
    status: 'Status',
    reachable: 'Connected',
    unreachable: 'Not reachable',
    notSet: 'Not set up',
    models: 'Models it serves',
    noModels: 'None reported',
    providers: 'Passes to providers',
    providersHelp:
      'Any model of these providers, sent on to the provider. The caller’s own login pays for it, unless the gateway config holds a key for that provider.',
    testOk: (models: number, providers: number) =>
      `PMM reached the gateway. It serves ${models} model${models === 1 ? '' : 's'}${providers ? ` and passes ${providers} provider${providers === 1 ? '' : 's'}` : ''}.`,
    testFailed: (error: string) =>
      `PMM could not reach the gateway: ${error || 'no answer'}`,
  },
  content: {
    title: 'Prompt and response content',
    store: 'Store prompt and response content',
    offHelp:
      'Off (recommended): PMM’s collector removes prompts, model answers and tool arguments from traces before it stores them. Runs still show models, tools, timings, tokens and cost.',
    onHelp:
      'On: PMM stores what agents send and what models answer, after the masking rules below replace sensitive values. Anyone who can see runs can read it.',
    rules: 'Masking rules',
    rulesHelp:
      'Each rule replaces text that matches its pattern before anything is stored. They apply only while content is stored.',
    rulesDisabled: 'Turn on storing content to edit the masking rules.',
    columns: {
      on: 'On',
      name: 'Name',
      pattern: 'Pattern (regular expression)',
      replacement: 'Replace with',
    },
    add: 'Add rule',
    reset: 'Restore defaults',
    remove: (name: string) => `Remove ${name || 'rule'}`,
    badPattern: 'Not a valid regular expression',
    newRule: 'New rule',
  },
  export: {
    title: 'Audit events',
    intro:
      'PMM posts each audit event to this URL as it happens, for your SIEM or chat tool.',
    alertsBefore: 'Alerts on AI agents are Grafana alert rules in Alerts > ',
    alertsLink: 'Alert rules',
    alertsAfter:
      ', folder “AI agents”. They reach your SIEM through the “SIEM” contact point.',
    url: 'Webhook URL',
    urlHelp: 'Leave empty to send nothing.',
    format: 'Format',
    formats: { json: 'JSON', splunk_hec: 'Splunk HTTP Event Collector' },
    token: 'Token',
    tokenHelp:
      'Sent as the Authorization header. Stored encrypted and never shown again.',
    tokenSaved: 'A token is saved. Leave empty to keep it.',
    test: 'Send a test event',
    testDirty: 'Save first: the test uses the saved webhook.',
    testOk: (status: number | null) =>
      `The webhook accepted the test event${status ? ` (HTTP ${status})` : ''}.`,
    testFailed: (error: string, status: number | null) =>
      `The webhook did not accept the test event${status ? ` (HTTP ${status})` : ''}: ${error || 'no answer'}`,
  },
  identity: {
    title: 'Agent identities',
    intro:
      'Agent platforms can vouch for the agents they run. PMM gives a vouched-for agent gateway access only after you adopt its identity as one of your agents.',
    platforms: 'Trusted agent platforms',
    noPlatforms: 'No agent platform is trusted yet.',
    identities: 'Identities seen',
    empty: 'No agent platform has vouched for an agent yet.',
    columns: {
      sub: 'Identity',
      platform: 'Platform',
      agent: 'Agent',
      status: 'Status',
      lastSeen: 'Last seen',
    },
    status: {
      discovered: 'Waiting for review',
      adopted: 'Adopted',
      rejected: 'Rejected',
    },
  },
  database: {
    title: 'Database access through PMM',
    intro:
      'PMM’s monitoring user can only read statistics. To run approved changes and fix agent roles, PMM needs an admin user. To run an agent’s own SQL as that agent, it needs the agent role’s password.',
    admin: 'Admin user',
    adminHelp:
      'Used for approved changes and role fixes on every service. It needs CREATEROLE and the rights of the objects approved changes touch.',
    adminSaved: (user: string) => `Saved: ${user}`,
    adminNone: 'Not set',
    username: 'User name',
    password: 'Password',
    passwordHelp: 'Stored encrypted and never shown again.',
    saveAdmin: 'Save admin user',
    roles: 'Agent roles',
    rolesHelp:
      'PMM runs an agent’s SQL as its own role, never as a more privileged one.',
    noRoles: 'No agent role is saved.',
    role: 'Role',
    addRole: 'Save role',
    removeRole: (role: string) => `Remove ${role}`,
    perService: (svc: string) => (svc === '*' ? 'Every service' : svc),
  },
};
