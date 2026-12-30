export const Messages = {
  title: 'Pinned',
  empty:
    'Pin a chart, a number or a query from an answer to see it here with current data.',
  loading: 'Loading your pins',
  failed: 'PMM could not load your pins.',
  refresh: 'Refresh',
  loadingPin: (title: string) => `Loading ${title}`,
  noData: 'No data in this period.',
  pinFailed: (reason: string) => `PMM could not load this: ${reason}`,
  fixedPeriod: 'Fixed period: it does not move with time.',
  actions: (title: string) => `Actions for ${title}`,
  rename: 'Rename',
  renameTitle: 'Rename pin',
  moveEarlier: 'Move earlier',
  moveLater: 'Move later',
  remove: 'Remove',
};
