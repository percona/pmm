import { PMM_VERSION } from './Apps.data';

export const Messages = {
  title: 'Apps',
  subtitle:
    'Add capabilities to PMM. Enabled apps appear in the menu for everyone; what each user can do inside follows their PMM role.',
  upload: 'Upload package',
  tabs: {
    discover: 'Discover',
    enabled: 'Enabled',
    updates: 'Updates',
  },
  status: {
    enabled: 'Enabled',
    update: 'Update available',
    disabled: 'Disabled',
    needs: (version?: string) => `Needs PMM ${version}`,
  },
  actions: {
    open: 'Open',
    enable: 'Enable',
    get: 'Get',
    getApp: 'Get app',
    openApp: 'Open app',
    disable: 'Disable',
    update: 'Update',
    updateAll: 'Update all',
    view: 'View app',
  },
  featured: {
    eyebrow: 'New from Percona',
  },
  filters: {
    search: 'Search apps',
    allCategories: 'All',
    database: 'Database',
    allDatabases: 'All databases',
    community: 'Show community apps',
    clear: 'Clear filters',
  },
  groups: {
    included: {
      title: 'Included with PMM',
      subtitle: 'Already on this server. Enable one to add it to the menu.',
    },
    percona: {
      title: 'More from Percona',
      subtitle:
        'Signed by Percona, downloaded and verified before they appear.',
    },
    community: {
      title: 'Community',
      subtitle: 'Built by PMM users. Not reviewed or signed by Percona.',
    },
  },
  empty: {
    title: 'No apps match these filters',
    description: 'Try another category or database, or clear the search.',
  },
  card: {
    youRun: `You run ${PMM_VERSION}`,
    installs: (count: number) =>
      count >= 1000
        ? `${(count / 1000).toFixed(1)}k installs`
        : `${count} installs`,
    notReviewed: 'not reviewed by Percona',
  },
  enabled: {
    columns: {
      app: 'App',
      status: 'Status',
      version: 'Version',
      activity: 'Activity',
    },
    activity: (runs: number, since?: string) =>
      `${runs} runs since ${since ?? 'today'}`,
    noData: 'No apps enabled yet',
  },
  updates: {
    title: (count: number) =>
      `${count} ${count === 1 ? 'app has' : 'apps have'} an update`,
    subtitle:
      'Updates are verified before they are applied. Running tasks finish first.',
    none: 'Every app is up to date',
    noneDescription: 'PMM checks the catalog for new versions every day.',
    from: (from: string, to: string) => `${from} → ${to}`,
  },
  detail: {
    back: 'All apps',
    tabs: {
      overview: 'Overview',
      access: 'Access',
      versions: 'Versions',
    },
    adds: 'What it adds',
    about: 'About',
    details: 'Details',
    version: 'Version',
    size: 'Size',
    category: 'Category',
    databases: 'Databases',
    publisher: 'Publisher',
    requires: 'Requires',
    installs: 'Installs',
    access: 'Access level',
    released: (date: string) => `Released ${date}`,
    incompatible: (version?: string) =>
      `This version needs PMM ${version}. You run ${PMM_VERSION}. Update PMM to enable it.`,
    community:
      'Community apps are built by PMM users. Percona has not reviewed or signed this package.',
  },
  dialog: {
    title: (name: string) => `Enable ${name}?`,
    body: 'It will appear in the menu for every user. Before you enable it, check what it can do:',
    confirm: 'I understand this app can run commands on monitored hosts',
    cancel: 'Cancel',
  },
  toast: {
    enabled: (name: string) => `${name} is enabled and in the menu`,
    disabled: (name: string) => `${name} is disabled. Its data is kept.`,
    added: (name: string) => `${name} was verified and added`,
    updated: (name: string) => `${name} was updated`,
  },
};
