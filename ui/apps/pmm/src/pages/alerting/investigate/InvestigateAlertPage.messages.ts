export const Messages = {
  title: 'Investigate an alert',
  loading: 'Loading the alert',
  failed: 'PMM could not load this alert.',
  invalid: 'This link is not valid',
  invalidReason:
    'It does not name an alert rule. Open the alert from the notification again, or from the list of alerts.',
  notFound: 'Alert not found',
  notFoundReason:
    'Its rule was deleted, or you do not have permission to see it.',
  unavailable: 'PMM Assistant is not available, so it cannot investigate.',
  openRule: 'Open the alert rule',
  several: (count: number) =>
    `${count} alerts match this link. Choose the one to investigate.`,
  others: 'Other alerts of this rule',
  service: 'Service',
  node: 'Node',
  since: (time: string) => `since ${time}`,
  ended: (from: string, until: string) =>
    `Not firing now. It last fired from ${from} until ${until}.`,
  endedAt: (until: string) => `Not firing now. It last fired until ${until}.`,
  endedUnknown:
    'Not firing now, and PMM does not know when this alert last fired.',
  investigations: (serviceName: string) =>
    `Saved investigations of ${serviceName}`,
};
