import type { HomeRange } from './HomePage.constants';

export const Messages = {
  title: 'Home',
  dashboard: 'Open the Home dashboard',
  refresh: 'Refresh',
  range: 'Time range of your pins',
  asSaved: 'As saved',
  asSavedHelp: 'Each pin shows the period that it was saved with',
  ranges: {
    '15m': 'Last 15 minutes',
    '1h': 'Last hour',
    '6h': 'Last 6 hours',
    '24h': 'Last 24 hours',
  } satisfies Record<HomeRange, string>,
};
