export const Messages = {
  period: (from: string, to: string) => `${from} to ${to}`,
  lastPeriod: (duration: string, to: string) => `Last ${duration}, until ${to}`,
  at: (time: string) => `At ${time}`,
  enlarge: 'Enlarge',
  pin: 'Pin to the PMM Assistant page',
  unpin: 'Remove the pin',
  pinned: 'Pinned to the PMM Assistant page',
  openInExplore: 'Open in Explore',
  openInQan: 'Open in Query Analytics',
  openProblems: 'Open the full list',
  lastValue: 'Latest value',
  highestSeries: (shown: number, total: number) =>
    `Showing the ${shown} highest of ${total} series.`,
  farThreshold: (label: string, value: string) =>
    `${label}: ${value}, far above this chart.`,
  highestBars: (shown: number, total: number) =>
    `Showing the ${shown} highest of ${total}.`,
  topQueries: (shown: number, total: number) =>
    `Showing ${shown} of ${total} queries.`,
  queryNumbers: (load: string, latency: string, count: string) =>
    `Load ${load} · avg ${latency} · ${count} calls`,
  load: 'Load',
  latency: 'Average latency',
  count: 'Calls',
  rowsExamined: 'Rows examined per call',
  rowsSent: 'Rows sent per call',
};
