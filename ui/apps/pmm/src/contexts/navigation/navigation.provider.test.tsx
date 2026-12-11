import { renderHook } from '@testing-library/react';
import { ReactElement } from 'react';
import { MemoryRouterProps } from 'react-router-dom';
import { NavItem } from 'types/navigation.types';
import { User } from 'types/user.types';
import {
  EXTENSIONS_ATW_PATH,
  EXTENSIONS_MYSQL_BACKUPS_PATH,
  EXTENSIONS_PATH,
  OM_PATH,
  PMM_AI_AGENTS_PATH,
  PMM_AI_SETTINGS_PATH,
  PMM_ASSISTANT_PATH,
  PMM_NEW_NAV_PATH,
} from 'lib/constants';
import { useExtensionsApps } from 'hooks/api/useExtensionsApps';
import {
  DEFAULT_EXTENSIONS_APP_ICON,
  type ExtensionsApp,
} from 'extensions/extensionsApps';
import { findActiveNavItem } from 'utils/navigation.utils';
import {
  TEST_USER_ADMIN,
  TEST_USER_EDITOR,
  TEST_USER_VIEWER,
} from 'utils/testStubs';
import { TestWrapper } from 'utils/testWrapper';
import { wrapWithSettings, wrapWithUpdatesProvider } from 'utils/testUtils';
import type { AuthContextProps } from 'contexts/auth';
import { NavigationProvider } from './navigation.provider';
import { useNavigation } from './navigation.hooks';
import {
  NAV_ALERTS,
  NAV_HELP,
  NAV_INVENTORY,
  NAV_MONGO,
  NAV_MYSQL,
  NAV_OS,
  NAV_POSTGRESQL,
  NAV_QAN,
  NAV_SIGN_IN,
  NAV_VALKEY,
} from './navigation.constants';

vi.mock('hooks/api/useServices', () => ({
  useServiceTypes: () => ({ data: { serviceTypes: [] } }),
}));

vi.mock('hooks/api/useFolders', () => ({
  useFolders: () => ({ data: [] }),
}));

vi.mock('hooks/api/useHA', () => ({
  useHaInfo: () => ({ data: { enabled: false, nodes: [] } }),
}));

vi.mock('hooks/theme', () => ({
  useColorMode: () => ({ colorMode: 'light', toggleColorMode: () => {} }),
}));

// The list is fetched from the side-car; these tests decide what it returned.
vi.mock('hooks/api/useExtensionsApps', () => ({
  useExtensionsApps: vi.fn(() => ({ data: undefined })),
}));

const extensionsApps = vi.mocked(useExtensionsApps);

const listApps = (apps: ExtensionsApp[]) =>
  extensionsApps.mockReturnValue({ data: apps } as ReturnType<
    typeof useExtensionsApps
  >);

const listedApp = (overrides: Partial<ExtensionsApp>): ExtensionsApp => ({
  key: 'pg_backups',
  slug: 'pg-backups',
  label: 'PostgreSQL Backups',
  icon: DEFAULT_EXTENSIONS_APP_ICON,
  order: 10,
  enabled: true,
  customUi: false,
  blockedBy: [],
  ...overrides,
});

beforeEach(() => {
  extensionsApps.mockReturnValue({ data: undefined } as ReturnType<
    typeof useExtensionsApps
  >);
});

const renderNavTree = (
  user: User | null = TEST_USER_ADMIN,
  routerProps?: MemoryRouterProps,
  settings?: {
    extensionsEnabled?: boolean;
    backupManagementEnabled?: boolean;
    omEnabled?: boolean;
  },
  authContext?: AuthContextProps
) => {
  const { result } = renderHook(() => useNavigation(), {
    wrapper: ({ children }) => (
      <TestWrapper
        authContext={authContext}
        userContext={{ isLoading: false, user: user ?? undefined }}
        routerProps={routerProps}
      >
        {wrapWithSettings(
          wrapWithUpdatesProvider(
            <NavigationProvider>{children}</NavigationProvider>
          ) as ReactElement,
          {
            settings: {
              backupManagementEnabled: true,
              extensionsEnabled: true,
              omEnabled: true,
              ...settings,
            },
          }
        )}
      </TestWrapper>
    ),
  });

  return result.current.navTree;
};

const findById = (items: NavItem[], id: string): NavItem | undefined =>
  items.find((item) => item.id === id);

const ANONYMOUS_AUTH: AuthContextProps = {
  isLoading: false,
  isLoggedIn: false,
  isAnonymous: true,
};

describe('NavigationProvider', () => {
  describe('Anonymous visitors', () => {
    const anonymousIds = () =>
      renderNavTree(null, undefined, undefined, ANONYMOUS_AUTH).map(
        (item) => item.id
      );

    it('get every database menu, since they cannot list service types', () => {
      expect(anonymousIds()).toEqual(
        expect.arrayContaining([
          NAV_MYSQL.id,
          NAV_MONGO.id,
          NAV_POSTGRESQL.id,
          NAV_VALKEY.id,
          NAV_OS.id,
        ])
      );
    });

    it('get a sign-in entry and nothing that needs PMM APIs', () => {
      const ids = anonymousIds();

      expect(ids).toContain(NAV_SIGN_IN.id);
      for (const id of [
        NAV_QAN.id,
        NAV_INVENTORY.id,
        NAV_ALERTS.id,
        NAV_HELP.id,
        'account',
      ]) {
        expect(ids).not.toContain(id);
      }
    });

    it('leave Query Analytics in place for a signed-in Viewer', () => {
      const ids = renderNavTree(TEST_USER_VIEWER).map((item) => item.id);

      expect(ids).toContain(NAV_QAN.id);
      expect(ids).not.toContain(NAV_SIGN_IN.id);
    });
  });

  describe('Apps section', () => {
    it.each([
      ['admin', TEST_USER_ADMIN],
      ['editor', TEST_USER_EDITOR],
      ['viewer', TEST_USER_VIEWER],
    ])('is a single collapsible group for %s', (_role, user) => {
      const navTree = renderNavTree(user);
      const management = findById(navTree, 'management');

      expect(management).toBeDefined();
      expect(management?.text).toBe('Apps');
      expect(management?.url).toBeUndefined();
      expect(management?.children?.map((child) => child.id)).toEqual([
        'extensions-atw',
        'extensions-mysql-backups',
      ]);
    });

    it('does not leave the PMM Extensions apps as top-level entries', () => {
      const ids = renderNavTree().map((item) => item.id);

      expect(ids).not.toContain('extensions-atw');
      expect(ids).not.toContain('extensions-mysql-backups');
    });

    it('preserves each child url, matches and icon', () => {
      const management = findById(renderNavTree(), 'management');
      const [atw, mysqlBackups] = management?.children || [];

      expect(mysqlBackups).toMatchObject({
        text: 'MySQL Backups',
        url: EXTENSIONS_MYSQL_BACKUPS_PATH,
        matches: ['*'],
      });
      expect(mysqlBackups?.icon).toBeDefined();

      expect(atw).toMatchObject({
        text: 'Support diagnostics',
        url: EXTENSIONS_ATW_PATH,
        matches: ['*'],
      });
      expect(atw?.icon).toBeDefined();
    });

    it('sits right below Inventory and Governance for an admin, moving nothing else', () => {
      const ids = renderNavTree().map((item) => item.id);
      // Only the block the section joins is pinned: asserting the whole tree
      // would break on any unrelated nav addition without telling us anything
      // about where Apps landed.
      const block = ids.slice(ids.indexOf('inventory-divider'));

      expect(block).toEqual([
        'inventory-divider',
        'inventory',
        'governance',
        'management',
        'backups',
        'backups-divider',
        'configuration',
        'users-and-access',
        'account',
        'help',
      ]);
    });

    it('is withheld when PMM Extensions is disabled in server settings', () => {
      const ids = renderNavTree(TEST_USER_ADMIN, undefined, {
        extensionsEnabled: false,
      }).map((item) => item.id);

      expect(ids).not.toContain('management');
    });

    it('is built from the app list once it arrives', () => {
      listApps([
        listedApp({ key: 'atw', slug: 'atw', order: 3, customUi: true }),
        listedApp({ key: 'mysql_backups', slug: 'mysql-backups', order: 8 }),
        listedApp({}),
      ]);

      const management = findById(
        renderNavTree(TEST_USER_VIEWER),
        'management'
      );

      expect(management?.children?.map((child) => child.id)).toEqual([
        'extensions-atw',
        'extensions-mysql-backups',
        'extensions-pg-backups',
      ]);
      expect(management?.children?.[2]).toMatchObject({
        text: 'PostgreSQL Backups',
        url: `${EXTENSIONS_PATH}/pg-backups`,
      });
    });

    it('leaves out the apps the list reports as disabled', () => {
      listApps([
        listedApp({ key: 'atw', slug: 'atw', enabled: false, customUi: true }),
        listedApp({ key: 'mysql_backups', slug: 'mysql-backups' }),
      ]);

      const management = findById(renderNavTree(), 'management');

      expect(management?.children?.map((child) => child.id)).toEqual([
        'extensions-mysql-backups',
      ]);
    });

    it('is withheld when the list enables no app', () => {
      listApps([listedApp({ enabled: false })]);

      const ids = renderNavTree().map((item) => item.id);

      expect(ids).not.toContain('management');
    });

    it('is withheld when PMM Extensions is disabled, whatever the list says', () => {
      listApps([listedApp({})]);

      const ids = renderNavTree(TEST_USER_ADMIN, undefined, {
        extensionsEnabled: false,
      }).map((item) => item.id);

      expect(ids).not.toContain('management');
    });

    it('follows Governance for a viewer, who gets no Inventory of their own', () => {
      const ids = renderNavTree(TEST_USER_VIEWER).map((item) => item.id);

      expect(ids).not.toContain('inventory');
      expect(ids).not.toContain('backups');
      expect(ids).not.toContain('configuration');
      expect(ids.indexOf('governance')).toBe(
        ids.indexOf('inventory-divider') + 1
      );
      expect(ids.indexOf('management')).toBe(ids.indexOf('governance') + 1);
    });
  });

  describe('Operations (OpenManager)', () => {
    const mongoChildIds = (navTree: NavItem[]) =>
      findById(navTree, 'mongo')?.children?.map((child) => child.id);

    it('is nested in the MongoDB menu, not a top-level entry', () => {
      const navTree = renderNavTree();

      expect(navTree.map((item) => item.id)).not.toContain('om');
      // No MongoDB service is monitored here, so the menu exists for OM alone.
      expect(mongoChildIds(navTree)).toEqual(['om']);
    });

    it('is withheld when the switch is off', () => {
      // Gated on its own settings flag rather than on the PMM Extensions group:
      // it is served by pmm-managed (PMM-15360).
      const navTree = renderNavTree(TEST_USER_ADMIN, undefined, {
        omEnabled: false,
      });

      expect(findById(navTree, 'mongo')).toBeUndefined();
    });

    it.each([
      ['an editor', TEST_USER_EDITOR],
      ['a viewer', TEST_USER_VIEWER],
    ])('is shown to %s, who may look but not act', (_, user) => {
      expect(mongoChildIds(renderNavTree(user))).toEqual(['om']);
    });

    it('is withheld from an anonymous reader', () => {
      const navTree = renderNavTree(null, undefined, undefined, ANONYMOUS_AUTH);

      expect(mongoChildIds(navTree)).not.toContain('om');
    });

    it.each([
      ['om-fleet', OM_PATH],
      ['om-nodes', `${OM_PATH}/nodes`],
      ['om-automations', `${OM_PATH}/automations`],
      ['om-settings', `${OM_PATH}/settings`],
    ])('marks %s active inside the MongoDB menu', (childId, path) => {
      const navTree = renderNavTree(TEST_USER_ADMIN, {
        initialEntries: [path],
      });
      const om = findById(findById(navTree, 'mongo')?.children ?? [], 'om');
      const active = findActiveNavItem(navTree, path);

      expect(active?.id).toBe(childId);
      expect(om?.children).toContain(active);
    });
  });

  describe('deep links into a PMM Extensions app', () => {
    it('marks a listed app active for a path below it', () => {
      listApps([listedApp({})]);
      const path = `${EXTENSIONS_PATH}/pg-backups/backups/123`;
      const navTree = renderNavTree(TEST_USER_VIEWER, {
        initialEntries: [path],
      });
      const management = findById(navTree, 'management');
      const active = findActiveNavItem(navTree, path);

      expect(active?.id).toBe('extensions-pg-backups');
      expect(management?.children).toContain(active);
    });

    it.each([
      ['extensions-atw', EXTENSIONS_ATW_PATH],
      ['extensions-atw', `${EXTENSIONS_ATW_PATH}/runs/abc`],
      ['extensions-mysql-backups', EXTENSIONS_MYSQL_BACKUPS_PATH],
      [
        'extensions-mysql-backups',
        `${EXTENSIONS_MYSQL_BACKUPS_PATH}/backups/123`,
      ],
    ])('marks %s active and keeps it inside Apps for %s', (childId, path) => {
      const navTree = renderNavTree(TEST_USER_VIEWER, {
        initialEntries: [path],
      });
      const management = findById(navTree, 'management');
      const active = findActiveNavItem(navTree, path);

      expect(active?.id).toBe(childId);
      // The sidebar expands a section when its active child is the very object
      // held in `children`, so identity — not just the id — has to match.
      expect(management?.children).toContain(active);
    });
  });
});

describe('NavigationProvider AI entries', () => {
  const childIds = (navTree: NavItem[], id: string) =>
    findById(navTree, id)?.children?.map((child) => child.id);

  it('shows Logs to viewers', () => {
    const ids = renderNavTree(TEST_USER_VIEWER).map((item) => item.id);

    expect(ids).toContain('logs');
  });

  const AI_CHILDREN = [
    'assistant',
    'investigations',
    'ai-overview',
    'ai-agent-details',
    'ai-agent-runs',
    'ai-coding-agents',
    'ai-model-calls',
    'ai-agent-sql',
  ];

  it('puts AI first after Home page, above the database sections', () => {
    const navTree = renderNavTree(TEST_USER_ADMIN);
    const ids = navTree.map((item) => item.id);

    expect(ids.indexOf('ai')).toBe(ids.indexOf('home-divider') + 1);
    expect(ids.indexOf('ai')).toBeLessThan(ids.indexOf('system'));
    expect(ids).not.toContain('assistant');
    expect(ids).not.toContain('investigations');
    expect(childIds(navTree, 'ai')).toEqual(AI_CHILDREN);
  });

  it('shows the AI pages to viewers too', () => {
    expect(childIds(renderNavTree(TEST_USER_VIEWER), 'ai')).toEqual(
      AI_CHILDREN
    );
  });

  it('puts Governance right after Inventory, with AI agents in Inventory', () => {
    const navTree = renderNavTree(TEST_USER_ADMIN);
    const ids = navTree.map((item) => item.id);

    expect(ids.indexOf('governance')).toBe(ids.indexOf('inventory') + 1);
    expect(childIds(navTree, 'governance')).toEqual([
      'ai-approvals',
      'ai-db-roles',
      'ai-audit',
      'ai-alerts',
    ]);
    expect(childIds(navTree, 'inventory')).toEqual([
      'add-instance',
      'inventory-services',
      'inventory-nodes',
      'inventory-ai-agents',
    ]);
  });

  it('keeps AI settings out of the menu: they are a tab of Settings', () => {
    const navTree = renderNavTree(TEST_USER_ADMIN);
    const configuration = findById(navTree, 'configuration')?.children ?? [];

    expect(childIds(navTree, 'configuration')).toEqual([
      'configuration-settings',
      'updates',
      'assistant-config',
      'org-management',
    ]);
    expect(childIds(configuration, 'assistant-config')).toEqual([
      'assistant-configuration',
      'assistant-deployment',
      'assistant-usage',
    ]);
  });

  it('marks Settings active on the AI agents tab', () => {
    const path = PMM_AI_SETTINGS_PATH;
    const navTree = renderNavTree(TEST_USER_ADMIN, { initialEntries: [path] });

    expect(findActiveNavItem(navTree, path)?.id).toBe('configuration-settings');
  });

  it.each([
    ['assistant', 'ai', PMM_ASSISTANT_PATH],
    ['investigations', 'ai', `${PMM_NEW_NAV_PATH}/investigations/abc`],
    ['ai-overview', 'ai', '/graph/d/ai-agents-overview'],
    ['ai-coding-agents', 'ai', '/graph/d/claude-code-usage/coding-agents'],
    ['ai-agent-runs', 'ai', `${PMM_AI_AGENTS_PATH}/runs`],
    [
      'ai-agent-runs',
      'ai',
      `${PMM_AI_AGENTS_PATH}/runs/0af7651916cd43dd8448eb211c80319c`,
    ],
    ['inventory-ai-agents', 'inventory', '/inventory/ai-agents'],
    [
      'inventory-ai-agents',
      'inventory',
      `${PMM_AI_AGENTS_PATH}/agents/sql-analyst`,
    ],
    ['ai-approvals', 'governance', `${PMM_AI_AGENTS_PATH}/approvals`],
    ['ai-db-roles', 'governance', `${PMM_AI_AGENTS_PATH}/roles`],
    ['ai-audit', 'governance', `${PMM_AI_AGENTS_PATH}/audit`],
    ['ai-alerts', 'governance', `${PMM_AI_AGENTS_PATH}/alerts`],
  ])('marks %s active inside %s for %s', (childId, sectionId, path) => {
    const navTree = renderNavTree(TEST_USER_ADMIN, {
      initialEntries: [path],
    });
    const active = findActiveNavItem(navTree, path);

    expect(active?.id).toBe(childId);
    expect(findById(navTree, sectionId)?.children).toContain(active);
  });
});
