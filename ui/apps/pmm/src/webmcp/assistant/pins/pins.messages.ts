export const Messages = {
  title: 'Pinned',
  empty:
    'Pin a chart, a number, a query or a page from an answer to see it here with current data.',
  loading: 'Loading your pins',
  failed: 'PMM could not load your pins.',
  loadingPin: (title: string) => `Loading ${title}`,
  noData: 'No data in this period.',
  pinFailed: (reason: string) => `PMM could not load this: ${reason}`,
  fixedPeriod: 'Fixed period: it does not move with time.',
  actions: (title: string) => `Actions for ${title}`,
  rename: 'Rename',
  renameTitle: 'Rename pin',
  moveEarlier: 'Move earlier',
  moveLater: 'Move later',
  unpin: 'Unpin',
  page: 'Page',
  open: 'Open',
  openPage: (title: string) => `Open ${title}`,
  pageUnreadable:
    "This page comes from another version of PMM and can't be shown.",
};
