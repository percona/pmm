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
    people: 'People',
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
    addedTitle: 'Added, not used yet',
    addedText:
      'PMM created this agent and its gateway key, but has seen no model call through the gateway and no database call through PMM in this period. Its setup may not be finished yet, or it is idle. Remove it below if it was added by mistake.',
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
    allowedModels: 'Models its gateway key allows',
    allowedModelsHelp:
      'PMM sets this on the keys it issues. Which models exist, and their names, is up to the gateway.',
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
    keysFailed: (keys: string) =>
      `Blocked, but not every key made outside PMM: ${keys}`,
    blockDialog: {
      title: (name: string) => `Block ${name}?`,
      effects: [
        'The gateway refuses every model call made with the keys below.',
        'PMM’s database tools refuse it, and its database role cannot log in.',
      ],
      keys: 'Keys that PMM blocks',
      noKeys: 'No key that calls as this agent is active on the gateway.',
      outside: (n: number) =>
        `${n === 1 ? '1 key was' : `${n} keys were`} made on the gateway outside PMM. PMM blocks ${n === 1 ? 'it' : 'them'} too, and Unblock frees only the keys PMM blocked.`,
      listFailed: (error: string) =>
        `PMM could not list the agent’s gateway keys, so it blocks only the keys it issued: ${error}`,
      cancel: 'Cancel',
      confirm: 'Block',
    },
  },
  keys: {
    title: 'Gateway keys',
    subtitle:
      'Every key on your LLM gateway whose calls count for this agent, including keys made on the gateway outside PMM. Blocking the agent blocks all of them.',
    columns: {
      key: 'Key',
      person: 'Person',
      madeBy: 'Made by',
      lastUsed: 'Last used',
      spend: 'Spend',
      status: 'Status',
    },
    agentItself: 'The agent itself',
    madeBy: { pmm: 'PMM', gateway: 'Outside PMM' },
    madeByHelp: {
      pmm: 'PMM issued this key, for the agent or for one person.',
      gateway:
        'Someone made this key on the gateway directly. PMM can block it, but does not hold its secret.',
    },
    team: (team: string) => `Team ${team}`,
    status: {
      active: 'Active',
      blocked: 'Blocked',
      notBlocked: 'Not blocked',
    },
    blockedBy: {
      pmm: 'Blocked by PMM',
      gateway:
        'Blocked on the gateway, not by PMM: Unblock in PMM leaves it blocked.',
    },
    notBlocked:
      'The agent is blocked, but this key is not: it was made after the block, or the gateway refused to block it.',
    blockRest: 'Block the remaining keys',
    neverUsed: 'Not used yet',
    empty: 'No key on the gateway calls as this agent.',
    how: (name: string) =>
      `A key calls as ${name} when its alias is ${name} or starts with “${name}:”, or when it belongs to a team named ${name}. PMM never shows a key’s secret.`,
  },
  people: {
    title: 'People',
    subtitle: (days: number) =>
      `Everyone who worked through this agent in the last ${days} days. Each person has their own gateway key, so you can block one person and leave the agent and everyone else working.`,
    columns: {
      person: 'Person',
      lastSeen: 'Last seen',
      sessions: 'Sessions',
      cost: 'Cost',
      status: 'Status',
    },
    status: {
      active: 'Active',
      noKey: 'No key yet',
      blocked: 'Blocked',
      agentBlocked: 'Agent blocked',
    },
    notSeen: 'No telemetry from this person in this period',
    block: 'Block',
    unblock: 'Unblock',
    blockedBy: (who: string, when: string) => `Blocked by ${who}, ${when}`,
    blockedDone: (email: string) =>
      `${email} is blocked: the gateway refuses their calls`,
    unblockedDone: (email: string) => `${email} is unblocked`,
    gatewayFailed: (gateway: string) =>
      `Saved, but the gateway did not apply it: ${gateway}`,
    agentBlocked:
      'The agent is blocked, so the gateway refuses every person’s calls. Unblocking the agent keeps blocked people blocked.',
    empty: 'Nobody has worked through this agent yet.',
    notGoverned:
      'Add this agent to PMM to give each person their own gateway key and block people one by one.',
    how: 'A person gets their key when their session starts: the agent asks PMM for it. A block takes effect on their next model call; a session that started before the gateway was set up calls the model directly until it restarts.',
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
