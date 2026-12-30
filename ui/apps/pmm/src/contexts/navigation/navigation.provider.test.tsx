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
  NAV_ASSISTANT,
  NAV_DASHBOARDS,
  NAV_DASHBOARDS_BROWSE,
  NAV_DASHBOARDS_HOME,
  NAV_HELP,
  NAV_HOME_PAGE,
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

const assistant = vi.hoisted(() => ({ available: false }));
vi.mock('webmcp/assistant/useAssistantAvailable', () => ({
  useAssistantAvailable: () => assistant.available,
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
  assistant.available = false;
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
    mcpEnabled?: boolean;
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

  describe('Home page', () => {
    const home = (user: User | null, mcpEnabled: boolean) => {
      const tree = renderNavTree(user, undefined, { mcpEnabled });
      return {
        url: tree[0].url,
        dashboards: findById(tree, NAV_DASHBOARDS.id)?.children?.map(
          ({ id }) => id
        ),
        activeAt: (path: string) => findActiveNavItem(tree, path)?.id,
      };
    };
    const withDashboard: User = {
      ...TEST_USER_VIEWER,
      preferences: { homeDashboardUID: 'mine' },
    };

    it('opens the native Home, and lists the Home dashboard with the others', () => {
      const { url, dashboards, activeAt } = home(TEST_USER_VIEWER, true);

      expect(url).toBe('/home');
      expect(dashboards?.slice(0, 2)).toEqual([
        NAV_DASHBOARDS_BROWSE.id,
        NAV_DASHBOARDS_HOME.id,
      ]);
      expect(activeAt('/home')).toBe(NAV_HOME_PAGE.id);
      expect(activeAt('/graph/d/pmm-home/home-dashboard')).toBe(
        NAV_DASHBOARDS_HOME.id
      );
    });

    it.each([
      ['the MCP endpoint is off', TEST_USER_VIEWER, false],
      ['the user has a home dashboard', withDashboard, true],
      ['nobody is signed in', null, true],
    ])('opens the Grafana home when %s', (_, user, mcpEnabled) => {
      const { url, dashboards, activeAt } = home(user, mcpEnabled);

      expect(url).toBe(NAV_HOME_PAGE.url);
      expect(dashboards).not.toContain(NAV_DASHBOARDS_HOME.id);
      expect(activeAt('/graph/d/pmm-home/home-dashboard')).toBe(
        NAV_HOME_PAGE.id
      );
    });
  });

  describe('PMM Assistant', () => {
    it('follows Home where the assistant can be used', () => {
      assistant.available = true;

      const ids = renderNavTree(TEST_USER_VIEWER).map((item) => item.id);

      expect(ids.slice(0, 2)).toEqual([NAV_HOME_PAGE.id, NAV_ASSISTANT.id]);
    });

    it('is left out elsewhere', () => {
      expect(
        findById(renderNavTree(TEST_USER_ADMIN), NAV_ASSISTANT.id)
      ).toBeUndefined();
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

    it('sits right below Inventory for an admin, moving nothing else', () => {
      const ids = renderNavTree().map((item) => item.id);
      // Only the block the section joins is pinned: asserting the whole tree
      // would break on any unrelated nav addition without telling us anything
      // about where Apps landed.
      const block = ids.slice(ids.indexOf('inventory-divider'));

      expect(block).toEqual([
        'inventory-divider',
        'inventory',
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

    it('opens the block for a viewer, who gets no Inventory of their own', () => {
      const ids = renderNavTree(TEST_USER_VIEWER).map((item) => item.id);

      expect(ids).not.toContain('inventory');
      expect(ids).not.toContain('backups');
      expect(ids).not.toContain('configuration');
      expect(ids.indexOf('management')).toBe(
        ids.indexOf('inventory-divider') + 1
      );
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
