export const Messages = {
  title: 'Agent alerts',
  intro:
    'PMM checks every agent once a minute: budget use, failed runs, new agents and blocked calls. Alerts are also sent to your webhook when one is set.',
  firing: 'Firing',
  resolved: 'Resolved',
  thresholds: 'Change thresholds and the webhook',
  viewer: 'Only admins can acknowledge an alert.',
  columns: {
    severity: 'Severity',
    alert: 'Alert',
    agent: 'Agent',
    started: 'Started',
    state: 'State',
    acknowledged: 'Acknowledged',
  },
  rules: {
    budget: 'Budget',
    error_rate: 'Failed runs',
    new_agent: 'New agent',
    blocked_call: 'Blocked call',
  },
  state: { firing: 'Firing', resolved: 'Resolved' },
  ack: 'Acknowledge',
  ackedBy: (who: string) => `by ${who}`,
  acked: (title: string) => `Acknowledged: ${title}`,
  emptyFiring: 'No alert is firing',
  emptyResolved: 'No resolved alerts yet',
  emptyHint:
    'An alert fires when an agent nears its budget, fails too often, shows up for the first time, or has a call blocked.',
};
