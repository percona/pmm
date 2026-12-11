import { Shared } from '../shared/shared.messages';

export const Messages = {
  back: 'AI agents',
  notFound: (name: string) => `PMM does not know an agent named “${name}”.`,
  notFoundHint:
    'It may have been removed, or it has not sent telemetry in the last 7 days.',
  verified: 'Verified identity',
  notVerified: 'No verified identity',
  verifiedHelp:
    'An agent platform vouched for this agent when it got gateway access.',
  owner: 'Owner',
  noOwner: 'No owner yet',
  team: 'Team',
  framework: 'Framework',
  none: '—',
  kpis: {
    runs: 'Runs, 7 days',
    failed: 'Failed',
    failedRuns: (n: number) =>
      `${n.toLocaleString('en-US')} run${n === 1 ? '' : 's'}`,
    cost: 'Cost, 7 days',
    budget: 'Budget used',
    budgetSub: (spend: string, budget: string) => `${spend} of ${budget}`,
    noBudget: 'No budget set',
    noGateway: 'Not through your gateway',
    people: 'Acting for',
    peopleSub: 'different people',
    lastSeen: 'Last seen',
  },
  tabs: {
    activity: 'Activity',
    controls: 'Controls',
    data: 'Data access',
    rca: 'Root cause',
    identity: 'Identity',
  },
  activity: {
    runs: 'Recent runs',
    allRuns: 'All runs of this agent',
    noRuns: 'No runs in the last 7 days.',
    runsError: 'Runs could not be loaded.',
    columns: {
      when: 'Started',
      actingFor: 'Acting for',
      calls: 'Model calls',
      duration: 'Took',
      cost: 'Cost',
      outcome: 'Outcome',
    },
    models: 'Models',
    tools: 'Tools',
    mcp: 'MCP servers',
    noneSeen: 'None seen',
  },
  controls: {
    observedTitle: 'Observed only',
    observedWhy: Shared.observedOnly,
    observedHow:
      'To control it, route its model calls through your LLM gateway or give it database access through PMM, then add it as an agent.',
    observedDoor:
      'It does not use your LLM gateway, so PMM cannot limit or block its model calls. It does reach databases through PMM, so that one door is controlled: risky writes wait for approval and its database role is reviewed.',
    gatewayTitle: 'Gateway',
    gatewayOn:
      'Its model calls go through your LLM gateway, so PMM can limit its spend and block it.',
    gatewayOff:
      'It does not call models through your LLM gateway, so PMM cannot limit its spend or block it.',
    spend: 'Spend',
    spendOf: (spend: string, budget: string) => `${spend} of ${budget}`,
    spendUnknown: 'The gateway did not report its spend.',
    setBudget: 'Set budget',
    block: 'Block',
    unblock: 'Unblock',
    blocked: 'Blocked: the gateway refuses its calls.',
    databaseTitle: 'Database via PMM',
    databaseOn:
      'It reaches databases through PMM. Risky writes wait for approval, and its database role is reviewed.',
    databaseOff:
      'It does not reach databases through PMM, so PMM cannot hold its writes for approval.',
    tools: 'Database tools it may use',
    toolsHelp:
      'Writes and schema changes always wait for a person to approve them.',
    toolNames: {
      top_queries: 'See the slowest queries',
      explain: 'Explain a query plan',
      create_index: 'Create an index',
      run_sql: 'Run SQL',
    } as Record<string, string>,
    saveTools: 'Save',
    toolsSaved: (name: string) => `Database tools of ${name} saved`,
    approvals: 'Approvals',
    role: 'Database role',
    removeTitle: 'Remove from PMM',
    removeHelp:
      'Its gateway key and telemetry token stop working. Its history stays.',
    remove: 'Remove agent',
    notInGovernance:
      'PMM has no gateway or database settings for this agent yet.',
  },
  data: {
    actions: 'Its data actions, last 7 days',
    role: 'Its database role',
  },
  identity: {
    telemetry: 'Telemetry name',
    telemetryHelp: 'The service.name its spans carry.',
    verified: 'Verified identity',
    platform: 'Vouched for by',
    subject: 'Subject',
    lastToken: 'Last token',
    none: 'No agent platform has vouched for this agent. It is known by its telemetry name only.',
    adopted: 'Identities adopted as this agent',
  },
};
