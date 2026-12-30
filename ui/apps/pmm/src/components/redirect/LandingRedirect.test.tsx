import { act, render, screen, waitFor } from '@testing-library/react';
import FirstLoginRedirect from 'components/first-login-redirect/FirstLoginRedirect';
import { SettingsContext } from 'contexts/settings';
import { UserContext } from 'contexts/user';
import { HomePage } from 'pages/home';
import { useState } from 'react';
import { createMemoryRouter, Outlet, RouterProvider } from 'react-router-dom';
import type { Settings } from 'types/settings.types';
import type { User } from 'types/user.types';
import { TEST_USER_ADMIN } from 'utils/testStubs';
import { LocationProbe } from 'utils/testUtils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import LandingRedirect from './LandingRedirect';

// The real page only leaves while the MCP endpoint is off; what it shows has its own tests.
vi.mock('components/page', () => ({ Page: () => <h1>Home</h1> }));
vi.mock('hooks/api/useProblems', () => ({ useProblems: () => ({}) }));
vi.mock('hooks/api/useAssistant', () => ({ usePins: () => ({}) }));
vi.mock('@tanstack/react-query', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  useIsFetching: () => 0,
}));
vi.mock('webmcp/assistant/useAssistantAvailable', () => ({
  useAssistantAvailable: () => false,
}));

const FIRST_LOGIN_KEY = `pmm-ui.first-login.user-${TEST_USER_ADMIN.id}`;
const mcp = (mcpEnabled: boolean) => ({ mcpEnabled }) as unknown as Settings;
const withDashboard: User = {
  ...TEST_USER_ADMIN,
  preferences: { homeDashboardUID: 'mine' },
};

const withTeamDashboard: User = {
  ...TEST_USER_ADMIN,
  homeDashboardUrl: '/graph/d/pmm-homemade/ours',
};

interface State {
  user?: User;
  settings: Settings | null;
}

const renderAt = (path: string, initial: State) => {
  let setState: (state: State) => void = () => {};
  const visited: string[] = [];

  // Like Providers and MainWithNav: the pages wait until both requests are done.
  const Root = () => {
    const [state, set] = useState(initial);
    setState = set;
    return (
      <UserContext.Provider value={{ isLoading: false, user: state.user }}>
        <SettingsContext.Provider
          value={{ isLoading: false, settings: state.settings } as never}
        >
          <FirstLoginRedirect />
          <LocationProbe />
          <Outlet />
        </SettingsContext.Provider>
      </UserContext.Provider>
    );
  };
  const router = createMemoryRouter(
    [
      {
        element: <Root />,
        children: [
          { path: '/', element: <LandingRedirect /> },
          { path: '/home', element: <HomePage /> },
          { path: '/graph', element: <LandingRedirect /> },
          { path: '*', element: null },
        ],
      },
    ],
    { initialEntries: [path] }
  );
  router.subscribe(({ location }) => visited.push(location.pathname));
  render(<RouterProvider router={router} />);

  return { router, visited, setState: (state: State) => setState(state) };
};

const expectLocation = async (path: string) => {
  await waitFor(() =>
    expect(screen.getByTestId('location-probe').textContent).toBe(path)
  );
  // Nothing moves the user on from there.
  await act(async () => {});
  expect(screen.getByTestId('location-probe').textContent).toBe(path);
};

beforeEach(() => localStorage.setItem(FIRST_LOGIN_KEY, 'false'));
afterEach(() => localStorage.clear());

describe('LandingRedirect', () => {
  it.each(['/', '/graph', '/graph/'])(
    'opens the native Home for %s, without a stop on the way',
    async (path) => {
      const { visited } = renderAt(path, {
        user: TEST_USER_ADMIN,
        settings: mcp(true),
      });

      await expectLocation('/home');
      expect(visited).toEqual(['/home']);
    }
  );

  it.each([
    [
      'the MCP endpoint is off',
      { user: TEST_USER_ADMIN, settings: mcp(false) },
    ],
    [
      'the user has a home dashboard',
      { user: withDashboard, settings: mcp(true) },
    ],
    [
      'a team or the organization has a home dashboard',
      { user: withTeamDashboard, settings: mcp(true) },
    ],
    [
      'Grafana did not say which home dashboard it opens',
      {
        user: { ...TEST_USER_ADMIN, homeDashboardUrl: undefined },
        settings: mcp(true),
      },
    ],
    [
      'the settings could not be read',
      { user: TEST_USER_ADMIN, settings: null },
    ],
    ['nobody is signed in', { user: undefined, settings: mcp(true) }],
  ])('leaves Grafana as the landing page when %s', async (_, state) => {
    renderAt('/graph/', state);
    await expectLocation('/graph/');
  });

  it("opens the native Home if Grafana's home is the one of PMM", async () => {
    renderAt('/', {
      user: {
        ...TEST_USER_ADMIN,
        homeDashboardUrl: '/d/pmm-home/home-dashboard',
      },
      settings: mcp(true),
    });
    await expectLocation('/home');
  });

  it('sends / to Grafana without the native Home', async () => {
    renderAt('/', { user: TEST_USER_ADMIN, settings: mcp(false) });
    await expectLocation('/graph');
  });

  it.each(['/graph/?orgId=2', '/graph/d/pmm-home'])(
    'leaves %s to Grafana',
    async (path) => {
      renderAt(path, { user: TEST_USER_ADMIN, settings: mcp(true) });
      await expectLocation(path);
    }
  );

  it('keeps nobody on Home while the MCP endpoint is off, and does not loop', async () => {
    const { visited } = renderAt('/home', {
      user: TEST_USER_ADMIN,
      settings: mcp(false),
    });

    await expectLocation('/graph');
    expect(visited).toEqual(['/graph']);
  });

  it('keeps Home open for a user with a home dashboard, and without the settings', async () => {
    const { setState } = renderAt('/home?range=1h', {
      user: withDashboard,
      settings: mcp(true),
    });
    await expectLocation('/home?range=1h');

    act(() => setState({ user: TEST_USER_ADMIN, settings: null }));

    await expectLocation('/home?range=1h');
  });

  describe('on the first login', () => {
    beforeEach(() => localStorage.clear());

    it.each([
      ['together', { settings: null }],
      ['after the settings', { settings: mcp(true) }],
      ['before the settings', { user: TEST_USER_ADMIN, settings: null }],
    ])(
      'shows the welcome page when the user arrives %s',
      async (_, initial) => {
        const { router, setState } = renderAt('/graph/', initial);

        act(() => setState({ user: TEST_USER_ADMIN, settings: mcp(true) }));

        await expectLocation('/help');
        expect(localStorage.getItem(FIRST_LOGIN_KEY)).toBe('false');

        // From then on, Grafana's home leads to the native one.
        await act(() => router.navigate('/graph/'));
        await expectLocation('/home');
      }
    );
  });
});
