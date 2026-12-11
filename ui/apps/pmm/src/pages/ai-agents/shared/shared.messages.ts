export const Shared = {
  kind: { governed: 'Governed', observed: 'Observed' },
  kindHelp: {
    governed:
      'Registered in PMM and uses at least one door PMM controls: PMM can see, control and audit it.',
    observed:
      'Only sends telemetry. PMM can see and audit it, but not control it.',
  },
  door: { gateway: 'Gateway', database: 'Database via PMM' },
  doorHelp: {
    gateway: (on: boolean) =>
      on
        ? 'Calls models through your LLM gateway, where PMM sets budgets, allowed models and blocks.'
        : 'Does not call models through your LLM gateway.',
    database: (on: boolean) =>
      on
        ? 'Reaches databases through PMM, where risky writes need approval and its role is reviewed.'
        : 'Does not reach databases through PMM.',
  },
  yes: 'yes',
  no: 'no',
  status: { active: 'Active', blocked: 'Blocked', idle: 'Idle' },
  severity: { critical: 'Critical', warning: 'Warning', info: 'Info' },
  range: 'Time range',
  ranges: { '24h': '24 hours', '7d': '7 days', '30d': '30 days' },
  adminOnly: 'Only admins can change this.',
  dashboards: {
    agentDetails: 'Agent details dashboard',
    overview: 'AI overview dashboard',
  },
  observedOnly:
    'It does not use your gateway or PMM’s database tools, so PMM can see and audit it but not control it.',
};
