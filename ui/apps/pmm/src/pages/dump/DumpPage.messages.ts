export const Messages = {
  title: 'PMM Dump',
  description:
    'Export metrics and Query Analytics data from this PMM Server into an archive you can download or upload to Percona Support.',
  learnMore: 'Learn more',
  createDataset: 'Create dataset',
  oneExportAtATime:
    'Another dataset is being created. PMM Server runs one export at a time, so wait until it finishes.',
  loadError: "Couldn't load datasets. Refresh the page to try again.",
  notAvailable: 'N/A',
  emptyTitle: 'No datasets yet',
  emptyDescription:
    'Create a dataset to share metrics and Query Analytics data with Percona Support when they investigate an issue.',
  allServices: 'All services',
  moreServices: (count: number) => `+${count}`,
  encrypted: 'Encrypted',
  encryptedHint:
    'To open this archive, use the password set when the dataset was created.',
  columns: {
    status: 'Status',
    services: 'Services',
    dataFrom: 'Data from',
    created: 'Created',
  },
  status: {
    ready: 'Ready',
    creating: 'Creating…',
    failed: 'Failed',
    unknown: 'Unknown',
    startedAgo: (time: string) => `started ${time}`,
    seeWhatWentWrong: 'See what went wrong',
  },
  actions: {
    download: 'Download',
    sendToSupport: 'Send to Support',
    viewLogs: 'View logs',
    delete: 'Delete',
  },
  reasons: {
    notReady: 'Available once the dataset is ready',
    bulkNotReady: (count: number, total: number) =>
      `${count} of ${total} selected datasets ${count === 1 ? "isn't" : "aren't"} ready`,
  },
  downloading: (count: number) =>
    `Downloading ${count} archives. If your browser asks, allow multiple downloads.`,
  delete: {
    title: (count: number) =>
      count === 1 ? 'Delete this dataset?' : `Delete ${count} datasets?`,
    message: (count: number) =>
      count === 1
        ? "The archive is removed from PMM Server. Copies you already downloaded aren't affected."
        : "The archives are removed from PMM Server. Copies you already downloaded aren't affected.",
    confirm: (count: number) =>
      count === 1 ? 'Delete dataset' : `Delete ${count} datasets`,
    creatingWarning:
      "Deleting a dataset that is still being created doesn't stop its export.",
    success: 'Dataset deleted',
    multipleSuccess: 'Datasets deleted',
  },
  logs: {
    title: 'Dataset logs',
    running: "Export running. New lines appear as they're written.",
    finished: 'Export finished.',
    failed: 'Export failed.',
    empty: 'No logs available.',
    loading: 'Loading logs',
    error: "Couldn't load the dataset logs. Close the logs and try again.",
    close: 'Close',
  },
};
