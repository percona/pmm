export const Messages = {
  pageTitle: 'Create dataset',
  sections: {
    services: 'Services',
    timeRange: 'Time range',
    data: 'Data to include',
    security: 'Security',
    serverLoad: 'Server load',
  },
  timeRangeDescription:
    'A longer window makes a larger archive and a longer export.',
  timeZone: (timezone: string) => `Times are in ${timezone}.`,
  allServices: (count?: number) =>
    count === undefined ? 'All services' : `All services (${count})`,
  selectedServices: 'Only selected services',
  services: 'Services',
  noServices: 'No services available',
  servicesError: 'Could not load services.',
  retry: 'Retry',
  startTime: 'Start time',
  endTime: 'End time',
  exportQan: 'Include Query Analytics (QAN) data',
  exportQanHelp:
    'Adds query examples, which can contain data from your queries.',
  enableEncryption: 'Encrypt the archive',
  enableEncryptionHelp: 'You need the password to open the archive.',
  encryptionPassword: 'Encryption password',
  passwordRules:
    'At least 8 characters, with a letter, a number and a special character.',
  passwordWarning:
    "PMM doesn't store this password and can't recover it. Share it with Percona Support in your ticket, separately from the archive.",
  ignoreLoad: 'Export even when PMM Server is busy',
  ignoreLoadHelp:
    'Dashboards may slow down while the export runs. Turn this off to stop the export when PMM Server is busy.',
  create: 'Create dataset',
  creating: 'Creating...',
  cancel: 'Cancel',
  success: 'Dataset creation started. It runs in the background.',
  validation: {
    validRange: 'Choose a start time before the end time.',
    futureDate: "Choose a time that isn't in the future.",
    servicesRequired: 'Select at least one service.',
    dateRequired: 'Enter a date and time.',
  },
};
