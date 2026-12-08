export const Messages = {
  title: 'AI Agents',
  dashboards: 'Grafana dashboards:',
  tabs: {
    agents: 'Agents',
    approvals: 'Approvals',
    evals: 'Evals',
    audit: 'Audit',
    rca: 'Root cause',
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
      spend: 'Spend / budget (USD)',
      status: 'Status',
      promptVersion: 'Prompt version',
      permissions: 'MCP permissions',
      pendingApprovals: 'Pending approvals',
      actions: 'Actions',
    },
    noLlmKey: 'No LLM key yet',
    active: 'Active',
    blocked: 'Blocked',
    noPermissions: 'None',
    block: 'Block',
    unblock: 'Unblock',
    budget: 'Budget (USD)',
    setBudget: 'Set budget',
    blockedDone: (name: string) => `${name} is blocked`,
    unblockedDone: (name: string) => `${name} is unblocked`,
    budgetDone: (name: string, usd: number) =>
      `Budget of ${name} set to $${usd.toFixed(2)}`,
    promptVersionDone: (name: string, version: string) =>
      `${name} now uses prompt ${version}`,
    gatewayFailed: (gateway: string) =>
      `Saved, but the LLM gateway did not apply it: ${gateway}`,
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
      'Compares the traces, SQL evals and vector recall of the last window with the window before it, and names what moved most.',
    window: 'Window (minutes)',
    windowHelper: 'From 1 to 1440',
    run: 'Run analysis',
  },
};
