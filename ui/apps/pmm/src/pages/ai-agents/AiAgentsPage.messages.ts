export const Messages = {
  errors: {
    unreachable:
      'PMM could not reach its AI agent service. Try again in a moment.',
    generic: 'The AI agent service of PMM returned an error.',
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
    emptyHint:
      'Risky writes and schema changes that agents ask for through PMM wait here for a person.',
    columns: {
      agent: 'Agent · acting for',
      request: 'Request',
      rows: 'Rows',
      status: 'Status',
      createdAt: 'Asked',
      actions: 'Decision',
    },
    forUser: (user: string) => `for ${user}`,
    noUser: 'no user given',
    via: (tool: string) => `via ${tool}`,
    kind: { write: 'Write', ddl: 'Schema change', other: 'Statement' },
    status: {
      pending: 'Waiting',
      approved: 'Approved',
      executed: 'Approved and ran',
      rejected: 'Rejected',
      failed: 'Approved, failed to run',
    } as Record<string, string>,
    reasons: {
      rows: (verb: string, rows: number, limit: number) =>
        `Would ${verb} about ${rows.toLocaleString('en-US')} rows. Writes over ${limit.toLocaleString('en-US')} rows need approval.`,
      index: (table: string, column: string) =>
        `Wants an index on ${table || 'a table'}${column ? ` (${column})` : ''}. Schema changes need approval.`,
      generic: 'Needs approval before it runs.',
    },
    decidedAt: (by: string, when: string) => (by ? `by ${by}, ${when}` : when),
    approve: 'Approve',
    reject: 'Reject',
    viewer: 'Only admins can approve or reject a request.',
    decided: (id: number, status: string) => `Request ${id}: ${status}`,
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
};
