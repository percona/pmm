export const Messages = {
  title: 'AI Agents',
  tabs: {
    agents: 'Agents',
    approvals: 'Approvals',
    evals: 'Evals',
    audit: 'Audit',
    rca: 'Root cause',
    gateway: 'Gateway',
  },
  errors: {
    unreachable:
      'The AI governance service is unreachable. Check that the governance container runs next to PMM Server.',
    generic: 'The AI governance service returned an error.',
  },
  agents: {
    empty: 'No agents are registered with the governance service',
    columns: {
      name: 'Agent',
      identity: 'Identity',
      spend: 'Spend / budget (USD)',
      status: 'Status',
      promptVersion: 'Prompt version',
      permissions: 'MCP permissions',
      pendingApprovals: 'Pending approvals',
    },
    noLlmKey: 'No LLM key yet',
    verified: 'Verified',
    notVerified: 'Not verified',
    identityTooltip: (iss: string, sub: string, seen: string) =>
      `${sub}, vouched for by ${iss}; last token ${seen}`,
    discovered: {
      title: (n: number) =>
        n === 1
          ? 'An agent platform vouched for 1 agent PMM does not know yet'
          : `Agent platforms vouched for ${n} agents PMM does not know yet`,
      help: 'It gets no gateway access until you adopt it as one of the agents below.',
      platform: (name: string) => `via ${name}`,
      seen: (n: number, first: string) =>
        `${n} token request${n === 1 ? '' : 's'} since ${first}`,
      adoptAs: 'Adopt as',
      adopt: 'Adopt',
      reject: 'Reject',
      adopted: (sub: string, agent: string) => `${sub} is now ${agent}`,
      rejected: (sub: string) => `${sub} is rejected`,
    },
    active: 'Active',
    blocked: 'Blocked',
    noPermissions: 'None',
    block: 'Block',
    unblock: 'Unblock',
    budget: 'Budget (USD)',
    setBudget: 'Set budget',
    setBudgetMenu: 'Set budget…',
    budgetTitle: (name: string) => `Budget of ${name}`,
    budgetHelp: 'The LLM gateway refuses calls once the spend reaches it.',
    cancel: 'Cancel',
    moreActions: 'More actions',
    actionsFor: (name: string) => `Actions for ${name}`,
    blockedDone: (name: string) => `${name} is blocked`,
    unblockedDone: (name: string) => `${name} is unblocked`,
    budgetDone: (name: string, usd: number) =>
      `Budget of ${name} set to $${usd.toFixed(2)}`,
    promptVersionDone: (name: string, version: string) =>
      `${name} now uses prompt ${version}`,
    gatewayFailed: (gateway: string) =>
      `Saved, but the LLM gateway did not apply it: ${gateway}`,
    remove: {
      menu: 'Remove agent',
      title: 'Confirmation required',
      warning: 'Attention! This action is irreversible!',
      message: (name: string) =>
        `By removing agent “${name}” you will not be able to recover it. Are you sure you want to remove it?`,
      effects: [
        'Its gateway key and its telemetry token stop working.',
        'Its history stays in the dashboards.',
        'Its database role, if it has one, is not dropped: drop it yourself if you want.',
      ],
      confirm: 'Yes, remove agent',
      done: (name: string) => `Agent “${name}” was removed`,
      partlyDone: (name: string, problems: string[]) =>
        `Agent “${name}” was removed, but ${problems.join('; ')}`,
      gatewayFailed: (result: string) =>
        `its gateway key may still work: ${result}`,
      telemetryFailed: (result: string) =>
        `its telemetry token may still work: ${result}`,
    },
  },
  add: {
    title: 'Add AI agent',
    help: 'PMM creates the agent, its gateway key and a PMM token for its telemetry, then gives you a prompt your AI assistant can follow to wire the agent up.',
    name: 'Name',
    nameHelp:
      'Lowercase letters, digits and dashes, as it appears in traces (service.name)',
    harness: 'Runs on',
    description: 'What it does',
    model: 'Model (gateway name)',
    budget: 'Budget (USD)',
    team: 'Team (optional)',
    repo: 'Repository (optional)',
    submit: 'Add agent',
    done: 'Done',
    created: (name: string) =>
      `${name} is added. It shows up in the dashboards after its first task.`,
    secretsOnce:
      'The gateway key and the PMM token below are shown only now. Copy them before you close this.',
    prompt: 'Prompt for your AI assistant',
    env: 'Environment variables',
    copy: 'Copy',
    copied: 'Copied',
    dashboard: 'Open its dashboard',
  },
  observed: {
    title: 'Seen in telemetry, not managed',
    help: 'These agents send traces, metrics or tagged SQL to PMM, so PMM monitors them. To give them budgets, blocking and approvals, manage them in PMM.',
    manage: 'Manage in PMM',
    columns: {
      name: 'Agent',
      kind: 'What it is',
      sources: 'Seen in',
      lastSeen: 'Last seen',
    },
  },
  approvals: {
    empty: 'No approval requests',
    columns: {
      id: '#',
      agent: 'Agent',
      request: 'Request',
      status: 'Status',
      createdAt: 'Created',
      result: 'Result',
      actions: 'Actions',
    },
    approve: 'Approve',
    reject: 'Reject',
    decided: (id: number, status: string) => `Approval ${id} ${status}`,
  },
  evals: {
    sqlTitle: 'Latest SQL scores',
    sqlStatus: (status: string) => `SQL eval: ${status || 'not run yet'}`,
    sqlEmpty: 'No agent SQL seen yet',
    columns: {
      agent: 'Agent',
      promptVersion: 'Prompt',
      tool: 'Tool',
      queryid: 'Query ID',
      score: 'Score',
      meanMs: 'Mean ms',
      calls: 'Calls',
      reasons: 'Reasons',
    },
    noReasons: 'No penalties',
    recallTitle: 'Vector recall',
    recallStatus: (status: string) => `Recall eval: ${status || 'not run yet'}`,
    recallEmpty: 'No recall sample yet.',
    recallValue: (recall: number) => `recall@10 = ${recall}`,
    recallDetails: (
      efSearch: number | null,
      indexPresent: boolean,
      questions: number,
      at: string
    ) =>
      `ef_search ${efSearch ?? 'default'}, HNSW index ${indexPresent ? 'present' : 'absent'}, ${questions} questions, at ${at}`,
  },
  audit: {
    empty: 'No audit records yet',
    columns: {
      ts: 'Time',
      actor: 'Actor',
      agent: 'Agent',
      action: 'Action',
      tool: 'Tool',
      result: 'Result',
      detail: 'Detail',
    },
  },
  rca: {
    description:
      'PMM watches the agents, the LLM gateway, the models, MCP tools and the database, finds when a signal leaves its normal range, groups what went wrong together into an incident and points at the most likely cause.',
    lookback: 'Look back',
    hours: (h: number) => (h < 1 ? `${h * 60} min` : `${h} h`),
    refresh: 'Refresh',
    empty: (h: string) =>
      `No incidents in the last ${h}: every signal is in its normal range.`,
    notes: 'Part of the data could not be read:',
    columns: {
      status: 'Status',
      started: 'Started',
      incident: 'Incident',
      rootCause: 'Likely root cause',
      confidence: 'Confidence',
      agents: 'Agents affected',
    },
    status: { ongoing: 'Ongoing', resolved: 'Resolved' },
    confidence: { high: 'High', medium: 'Medium', low: 'Low' },
    resolvedAt: (t: string) => `resolved at ${t}`,
    symptom: 'What users see',
    rootCause: 'Likely root cause',
    precededBy: 'Preceded by',
    fix: 'Suggested fix',
    askAssistant: 'Ask the Assistant about this incident',
    evidence: 'Evidence',
    timeline: 'Timeline',
    event: { change: 'Change', anomaly: 'Anomaly', recovered: 'Recovered' },
  },
  gateway: {
    intro:
      'PMM governs one LLM gateway at a time: it holds every agent key, and all model and MCP calls go through it. Use the gateway built into PMM, or your own LiteLLM. The gateway that is not active gets no agent keys.',
    active: (mode: string) =>
      mode === 'external'
        ? 'Active: your LiteLLM gateway'
        : 'Active: the gateway built into PMM',
    reachable: 'Reachable',
    unreachable: 'Unreachable',
    agentUrl: 'Agents send model and MCP calls to',
    models: (models: string[]) =>
      `Models it serves: ${models.join(', ') || 'none'}`,
    missingModels: (models: string[]) =>
      `This gateway does not serve ${models.join(', ')}, which agents use. Add these model names to it, or the agents that use them fail.`,
    changedAt: (time: string) => `Changed ${time}`,
    builtin: (url: string) => `Built into PMM (${url})`,
    external: 'Your own LiteLLM gateway',
    url: 'Gateway URL',
    urlHelp:
      'The URL PMM uses to manage keys, for example http://litellm:4000. PMM calls its admin API.',
    masterKey: 'Admin (master) key',
    masterKeyHelp:
      'PMM uses it to create, limit and block agent keys. It is stored in PMM and never shown again.',
    masterKeySaved: 'A key is saved. Leave empty to keep it.',
    publicUrl: 'URL for agents (optional)',
    publicUrlHelp:
      'The URL agents outside PMM use, if it differs from the gateway URL.',
    mcpNote:
      'Agents get only the MCP servers that this gateway has. To give them the database tools of PMM, register the app_db server of PMM on your gateway.',
    switchWarning:
      'Saving moves every agent: PMM deletes their keys on the current gateway and creates new keys on the other one. Agents pick up the new gateway on their next token exchange. The PMM Assistant moves too.',
    save: 'Save',
    saved: (mode: string) =>
      mode === 'external'
        ? 'PMM now governs your LiteLLM gateway.'
        : 'PMM now governs its built-in gateway.',
    builtinSwitch: 'Built-in gateway',
    builtinNote:
      'Runs LiteLLM inside PMM Server, which uses about 0.9 GB of RAM while it is on. Choosing your own gateway stops it.',
    builtinState: (state: string) =>
      ({
        running: 'Running',
        starting: 'Starting',
        stopped: 'Stopped',
        backoff: 'Restarting',
        fatal: 'Failed',
      })[state] ?? 'Unknown',
    builtinPending: (enabling: boolean) =>
      enabling ? 'Starting, this can take a minute' : 'Stopping',
    builtinSaved: (enabled: boolean) =>
      enabled ? 'The built-in gateway is on.' : 'The built-in gateway is off.',
    builtinOff:
      'The built-in gateway is off. Turn it on above to let PMM govern it.',
  },
};
