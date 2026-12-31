export const Messages = {
  title: 'From an alert',
  description:
    'Choose one or more alerts that fire now, and PMM Assistant looks for their cause.',
  loading: 'Loading the alerts',
  failed: 'PMM could not load the alerts.',
  empty: 'No alerts are firing',
  showAll: (count: number) => `Show all ${count}`,
  showLess: 'Show less',
  investigate: (count: number) =>
    count > 1 ? `Investigate ${count} alerts` : 'Investigate',
  limit: (max: number) => `You can investigate up to ${max} alerts at a time.`,
  openRule: (name: string) => `Open the alert rule: ${name}`,
  seenBefore: 'Seen before:',
  seenElsewhere: 'Seen on another service:',
};
