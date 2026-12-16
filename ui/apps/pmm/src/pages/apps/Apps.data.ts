import type { SvgIconComponent } from '@mui/icons-material';
import ArchiveOutlined from '@mui/icons-material/ArchiveOutlined';
import BackupOutlined from '@mui/icons-material/BackupOutlined';
import DescriptionOutlined from '@mui/icons-material/DescriptionOutlined';
import FactCheckOutlined from '@mui/icons-material/FactCheckOutlined';
import HubOutlined from '@mui/icons-material/HubOutlined';
import LayersOutlined from '@mui/icons-material/LayersOutlined';
import MedicalServicesOutlined from '@mui/icons-material/MedicalServicesOutlined';
import NotificationsActiveOutlined from '@mui/icons-material/NotificationsActiveOutlined';
import SpeedOutlined from '@mui/icons-material/SpeedOutlined';
import StorageOutlined from '@mui/icons-material/StorageOutlined';
import TableChartOutlined from '@mui/icons-material/TableChartOutlined';
import TerminalOutlined from '@mui/icons-material/TerminalOutlined';
import TimerOutlined from '@mui/icons-material/TimerOutlined';

// Prototype catalog: every value below is invented to populate the marketplace.

export const PMM_VERSION = '3.7.1';

export type AppSource = 'included' | 'percona' | 'community';
export type AppState = 'enabled' | 'disabled' | 'available' | 'incompatible';
export type AppDatabase = 'MySQL' | 'PostgreSQL' | 'MongoDB';
export type AppPrivilege = 'low' | 'medium' | 'high';

export interface AppAccess {
  title: string;
  description: string;
}

export interface AppRelease {
  version: string;
  date: string;
  notes: string[];
}

export interface CatalogApp {
  slug: string;
  name: string;
  icon: SvgIconComponent;
  category: string;
  databases: AppDatabase[];
  source: AppSource;
  publisher: string;
  state: AppState;
  version: string;
  update?: string;
  requires?: string;
  size?: string;
  preview?: string;
  privilege: AppPrivilege;
  summary: string;
  description: string;
  adds: string[];
  access: AppAccess[];
  releases: AppRelease[];
  installs: number;
  rating: number;
  runs?: number;
  enabledAt?: string;
}

export const CATEGORIES = [
  'Backups',
  'Diagnostics',
  'Schema',
  'Data maintenance',
  'Alerting',
  'Operations',
];

export const DATABASES: AppDatabase[] = ['MySQL', 'PostgreSQL', 'MongoDB'];

export const PRIVILEGE_LABELS: Record<AppPrivilege, [string, string]> = {
  low: ['Read only', 'Reads data PMM already has. Changes nothing on hosts.'],
  medium: [
    'Runs read-only commands',
    'Runs read-only collectors on monitored hosts.',
  ],
  high: [
    'Changes hosts',
    'Runs commands that change monitored hosts or write files.',
  ],
};

const release = (
  version: string,
  date: string,
  ...notes: string[]
): AppRelease => ({
  version,
  date,
  notes,
});

export const APPS: CatalogApp[] = [
  {
    slug: 'mysql-backups',
    name: 'MySQL Backups',
    icon: BackupOutlined,
    category: 'Backups',
    databases: ['MySQL'],
    source: 'included',
    publisher: 'Percona',
    state: 'enabled',
    version: '3.7.1',
    preview: 'Tech preview',
    privilege: 'high',
    summary:
      'XtraBackup, Mydumper and binlog backups, on demand or on a schedule.',
    description:
      'Run physical and logical backups against your MySQL hosts without leaving PMM. Schedule full and incremental backups, keep binlogs for point-in-time recovery, and restore to the same host or a new one with a confirmation step.',
    adds: [
      'An entry under Apps with backups, schedules and restores',
      'Alerts when a scheduled backup fails',
      'Restore to the same or a new host',
    ],
    access: [
      {
        title: 'Runs backup tools on monitored hosts',
        description:
          'XtraBackup, Mydumper and mysqlbinlog run through the PMM Extensions task runner.',
      },
      {
        title: 'Uses service credentials from inventory',
        description:
          'Reads the MySQL user PMM already stores for each service.',
      },
      {
        title: 'Writes to storage locations',
        description:
          'Backup files go to the S3 or filesystem locations you configure.',
      },
    ],
    releases: [
      release(
        '3.7.1',
        '2026-11-12',
        'Incremental backups for MySQL 8.4',
        'Clearer errors when a storage location is unreachable'
      ),
      release(
        '3.7.0',
        '2026-10-02',
        'Binlog streaming for point-in-time recovery'
      ),
    ],
    installs: 4120,
    rating: 4.7,
    runs: 142,
    enabledAt: '2026-10-02',
  },
  {
    slug: 'operations-mongodb',
    name: 'Operations for MongoDB',
    icon: LayersOutlined,
    category: 'Operations',
    databases: ['MongoDB'],
    source: 'included',
    publisher: 'Percona',
    state: 'enabled',
    version: '3.7.1',
    preview: 'Developer preview',
    privilege: 'high',
    summary:
      'Fleet view, node bootstrap and automations for replica sets and clusters.',
    description:
      'See every MongoDB replica set and sharded cluster in one fleet view, bootstrap new nodes from PMM and run routine automations with a full history of who ran what.',
    adds: [
      'An entry under Apps with Fleet, Nodes, Automations and Settings',
      'Replica set bootstrap from the Nodes page',
    ],
    access: [
      {
        title: 'Runs bootstrap steps on monitored hosts',
        description: 'Only when an admin starts a bootstrap run.',
      },
      {
        title: 'Role needed',
        description: 'Any signed-in user can view. Actions are admin-only.',
      },
    ],
    releases: [
      release('3.7.1', '2026-11-12', 'Automations can target a whole cluster'),
    ],
    installs: 1380,
    rating: 4.4,
    runs: 18,
    enabledAt: '2026-09-14',
  },
  {
    slug: 'diagnostics',
    name: 'Diagnostics',
    icon: MedicalServicesOutlined,
    category: 'Diagnostics',
    databases: ['MySQL', 'PostgreSQL', 'MongoDB'],
    source: 'included',
    publisher: 'Percona',
    state: 'enabled',
    version: '3.7.0',
    update: '3.7.2',
    preview: 'Tech preview',
    privilege: 'medium',
    summary:
      'Run diagnostic checks and attach the results to a Percona Support case.',
    description:
      'Collect pt-summary style diagnostics from a database in one click, review them as an incident, then download the bundle or send it to Percona Support.',
    adds: [
      'An entry under Analyze',
      'Incident bundles you can download or send to Support',
    ],
    access: [
      {
        title: 'Runs read-only collectors on monitored hosts',
        description: 'No changes to the database.',
      },
      {
        title: 'Sends bundles to Percona Support',
        description: 'Only when you choose Send on an incident.',
      },
    ],
    releases: [
      release(
        '3.7.2',
        '2026-11-28',
        'Faster bundle uploads',
        'Clearer setup errors'
      ),
      release('3.7.0', '2026-10-02', 'Incident-first workspace'),
    ],
    installs: 3610,
    rating: 4.6,
    runs: 37,
    enabledAt: '2026-08-21',
  },
  {
    slug: 'schema-change',
    name: 'Schema Change',
    icon: TableChartOutlined,
    category: 'Schema',
    databases: ['MySQL'],
    source: 'included',
    publisher: 'Percona',
    state: 'enabled',
    version: '3.7.0',
    update: '3.7.2',
    preview: 'Tech preview',
    privilege: 'high',
    summary:
      'Plan and run online schema changes with pre-checks and a full history.',
    description:
      'Wraps pt-online-schema-change with pre-checks for missing primary keys, foreign keys and replica lag, then records every change so you can see who altered what and when.',
    adds: [
      'An entry under Apps',
      'Pre-checks before a change runs',
      'History of every change',
    ],
    access: [
      {
        title: 'Runs pt-online-schema-change on monitored hosts',
        description: 'Changes table structure. Pre-checks run first.',
      },
      {
        title: 'Uses service credentials from inventory',
        description: 'The stored user needs ALTER privileges.',
      },
    ],
    releases: [
      release('3.7.2', '2026-11-28', 'Pre-check for missing primary keys'),
    ],
    installs: 2240,
    rating: 4.5,
    runs: 9,
    enabledAt: '2026-11-03',
  },
  {
    slug: 'postgresql-backups',
    name: 'PostgreSQL Backups',
    icon: BackupOutlined,
    category: 'Backups',
    databases: ['PostgreSQL'],
    source: 'included',
    publisher: 'Percona',
    state: 'disabled',
    version: '3.7.1',
    preview: 'Tech preview',
    privilege: 'high',
    summary: 'pgBackRest backups with incremental and differential tasks.',
    description:
      'Configure pgBackRest repositories and run full, incremental or differential backups against your PostgreSQL hosts, on demand or on a schedule.',
    adds: [
      'An entry under Apps with backups and schedules',
      'Alerts when a scheduled backup fails',
    ],
    access: [
      {
        title: 'Runs pgBackRest on monitored hosts',
        description: 'Through the PMM Extensions task runner.',
      },
      {
        title: 'Writes to storage locations',
        description: 'Repositories you configure in the app.',
      },
    ],
    releases: [release('3.7.1', '2026-11-12', 'Differential backups')],
    installs: 2890,
    rating: 4.6,
  },
  {
    slug: 'mongodb-backups',
    name: 'MongoDB Backups',
    icon: BackupOutlined,
    category: 'Backups',
    databases: ['MongoDB'],
    source: 'included',
    publisher: 'Percona',
    state: 'disabled',
    version: '3.7.1',
    preview: 'Tech preview',
    privilege: 'high',
    summary:
      'Logical, physical and incremental backups with Percona Backup for MongoDB.',
    description:
      'Set up Percona Backup for MongoDB per cluster, run logical, physical or incremental backups and restore to any point in time.',
    adds: [
      'An entry under Apps',
      'PBM configuration per cluster',
      'Point-in-time restore',
    ],
    access: [
      {
        title: 'Runs PBM commands on monitored hosts',
        description: 'Through the PMM Extensions task runner.',
      },
      {
        title: 'Writes to storage locations',
        description: 'S3-compatible storage you configure.',
      },
    ],
    releases: [release('3.7.1', '2026-11-12', 'Incremental physical backups')],
    installs: 2310,
    rating: 4.5,
  },
  {
    slug: 'archives',
    name: 'Archives',
    icon: ArchiveOutlined,
    category: 'Data maintenance',
    databases: ['MySQL'],
    source: 'included',
    publisher: 'Percona',
    state: 'disabled',
    version: '3.7.1',
    privilege: 'high',
    summary: 'Purge or archive old rows from MySQL tables with pt-archiver.',
    description:
      'Schedule pt-archiver jobs that purge old rows or move them to an archive table, with a dry run that shows what would change first.',
    adds: ['An entry under Apps', 'Scheduled purge or archive jobs'],
    access: [
      {
        title: 'Runs pt-archiver on monitored hosts',
        description: 'Deletes or moves rows. A dry run is available.',
      },
    ],
    releases: [
      release('3.7.1', '2026-11-12', 'Dry run shows a row count per table'),
    ],
    installs: 980,
    rating: 4.2,
  },
  {
    slug: 'checksums',
    name: 'Checksums',
    icon: FactCheckOutlined,
    category: 'Data maintenance',
    databases: ['MySQL'],
    source: 'included',
    publisher: 'Percona',
    state: 'incompatible',
    requires: '3.8.0',
    version: '3.8.0',
    privilege: 'medium',
    summary: 'Verify MySQL replication consistency with pt-table-checksum.',
    description:
      'Pick the databases and tables to check, run pt-table-checksum and see which replicas drifted from the source.',
    adds: ['An entry under Apps', 'Pick databases and tables to check'],
    access: [
      {
        title: 'Runs pt-table-checksum on monitored hosts',
        description: 'Writes checksum rows to a dedicated table on the source.',
      },
    ],
    releases: [release('3.8.0', '2026-12-01', 'Multi-select table picker')],
    installs: 760,
    rating: 4.3,
  },
  {
    slug: 'topology',
    name: 'Topology',
    icon: HubOutlined,
    category: 'Diagnostics',
    databases: ['MySQL', 'PostgreSQL', 'MongoDB'],
    source: 'percona',
    publisher: 'Percona',
    state: 'available',
    version: '1.0.0',
    size: '1.2 MB',
    preview: 'Tech preview',
    privilege: 'low',
    summary: 'Live replication and cluster topology, with lag on every link.',
    description:
      'Draws every replication chain and cluster as a live diagram. Each link shows its current lag, and a failing replica turns red before it shows up in an alert.',
    adds: ['An entry under Analyze', 'A topology diagram per cluster'],
    access: [
      {
        title: 'Read only',
        description: 'Reads replication status PMM already collects.',
      },
    ],
    releases: [release('1.0.0', '2026-11-28', 'First release')],
    installs: 640,
    rating: 4.8,
  },
  {
    slug: 'health-report',
    name: 'Health & Security Report',
    icon: DescriptionOutlined,
    category: 'Diagnostics',
    databases: ['MySQL', 'PostgreSQL', 'MongoDB'],
    source: 'percona',
    publisher: 'Percona',
    state: 'available',
    version: '1.3.0',
    size: '31 MB',
    privilege: 'medium',
    summary:
      'A PDF health and security report per service, on demand or monthly.',
    description:
      'Generates a PDF that covers configuration, security settings and the advisor results for a service, ready to share with your team or auditors.',
    adds: ['An entry under Apps', 'Scheduled PDF reports'],
    access: [
      {
        title: 'Runs read-only collectors on monitored hosts',
        description: 'Configuration and security settings, no data.',
      },
    ],
    releases: [release('1.3.0', '2026-11-20', 'Monthly schedule')],
    installs: 1720,
    rating: 4.5,
  },
  {
    slug: 'alert-templates',
    name: 'Alert Templates',
    icon: NotificationsActiveOutlined,
    category: 'Alerting',
    databases: ['MySQL', 'PostgreSQL', 'MongoDB'],
    source: 'percona',
    publisher: 'Percona',
    state: 'available',
    version: '1.1.0',
    size: '0.4 MB',
    privilege: 'low',
    summary:
      'Curated alert rules for backups and replication, ready to enable.',
    description:
      'Thirty curated alert templates for backup failures, replication lag and disk growth, each with a runbook link.',
    adds: ['New templates in Alerts › Templates'],
    access: [
      {
        title: 'Creates alert rules',
        description: 'Only the ones you enable.',
      },
    ],
    releases: [
      release(
        '1.1.0',
        '2026-11-05',
        'Replication lag templates for PostgreSQL'
      ),
    ],
    installs: 2950,
    rating: 4.4,
  },
  {
    slug: 'query-advisor',
    name: 'Query Advisor',
    icon: SpeedOutlined,
    category: 'Diagnostics',
    databases: ['MySQL', 'PostgreSQL'],
    source: 'percona',
    publisher: 'Percona',
    state: 'available',
    version: '0.9.0',
    size: '2.4 MB',
    preview: 'Tech preview',
    privilege: 'low',
    summary: 'Index and rewrite suggestions for your slowest queries in QAN.',
    description:
      'Reads the plans PMM already collects for your top queries and suggests missing indexes and rewrites, with the expected gain for each.',
    adds: ['A Suggestions tab in Query Analytics'],
    access: [
      {
        title: 'Read only',
        description: 'Uses query examples and plans already stored in QAN.',
      },
    ],
    releases: [release('0.9.0', '2026-11-30', 'PostgreSQL support')],
    installs: 410,
    rating: 4.6,
  },
  {
    slug: 'snippets',
    name: 'Snippet Manager',
    icon: TerminalOutlined,
    category: 'Operations',
    databases: ['MySQL', 'PostgreSQL', 'MongoDB'],
    source: 'percona',
    publisher: 'Percona',
    state: 'available',
    version: '1.0.0',
    size: '0.3 MB',
    privilege: 'high',
    summary: 'Browse, approve and run operational scripts on monitored hosts.',
    description:
      'A shared library of operational scripts. Every new script, and every change to one, needs an admin’s approval before it can run.',
    adds: ['An entry under Apps', 'An approval queue for new scripts'],
    access: [
      {
        title: 'Runs approved scripts on monitored hosts',
        description:
          'Every script needs an admin’s approval of its exact content.',
      },
    ],
    releases: [release('1.0.0', '2026-10-18', 'First release')],
    installs: 530,
    rating: 4.1,
  },
  {
    slug: 'table-sizes',
    name: 'Table Sizes',
    icon: StorageOutlined,
    category: 'Diagnostics',
    databases: ['MySQL'],
    source: 'community',
    publisher: 'acme-dba',
    state: 'available',
    version: '0.4.1',
    size: '6 KB',
    privilege: 'medium',
    summary: 'The largest tables per schema, with growth since the last run.',
    description:
      'Lists the largest tables in each schema and how much each grew since the previous run.',
    adds: ['An entry under Apps', 'A form and a results table'],
    access: [
      {
        title: 'Runs a script on monitored hosts',
        description:
          'table_sizes.sh, after an admin approves its exact content.',
      },
    ],
    releases: [release('0.4.1', '2026-09-30', 'Growth column')],
    installs: 220,
    rating: 4.0,
  },
  {
    slug: 'replica-lag-report',
    name: 'Replica Lag Report',
    icon: TimerOutlined,
    category: 'Diagnostics',
    databases: ['PostgreSQL'],
    source: 'community',
    publisher: 'dbteam-oslo',
    state: 'available',
    version: '0.2.0',
    size: '4 KB',
    privilege: 'medium',
    summary: 'A daily summary of replica lag peaks across PostgreSQL clusters.',
    description:
      'Emails a daily summary of the worst replica lag per cluster, with the time each peak happened.',
    adds: ['An entry under Apps'],
    access: [
      {
        title: 'Runs a script on monitored hosts',
        description: 'After an admin approves its exact content.',
      },
    ],
    releases: [release('0.2.0', '2026-08-14', 'Per-cluster thresholds')],
    installs: 140,
    rating: 3.9,
  },
];

export const FEATURED_SLUG = 'topology';
