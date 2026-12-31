export const Messages = {
  period: (from: string, to: string) => `${from} to ${to}`,
  lastPeriod: (duration: string, to: string) => `Last ${duration}, until ${to}`,
  at: (time: string) => `At ${time}`,
  enlarge: 'Enlarge',
  pin: 'Pin to Home',
  unpin: 'Remove the pin',
  pinned: 'Pinned to Home',
  openInExplore: 'Open in Explore',
  openInQan: 'Open in Query Analytics',
  openProblems: 'Open the full list',
  lastValue: 'Latest value',
  highestSeries: (shown: number, total: number) =>
    `Showing the ${shown} highest of ${total} series.`,
  threshold: (label: string, value: string) =>
    `Dashed line: ${label}, ${value}.`,
  farThreshold: (label: string, value: string) =>
    `${label}: ${value}, far above this chart.`,
  seriesTable: 'Series of the chart',
  series: 'Series',
  stats: { min: 'Min', avg: 'Avg', max: 'Max', last: 'Last' },
  // The name is left out when the chart has one series.
  changed: (time: string, before: string, after: string, name?: string) =>
    `${name ? `${name} changed` : 'Changed'} at ${time}: ${before} to ${after}`,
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
