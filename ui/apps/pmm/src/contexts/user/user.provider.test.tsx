import { renderHook } from '@testing-library/react';
import type { PropsWithChildren } from 'react';
import { AuthContext } from 'contexts/auth';
import { OrgRole } from 'types/user.types';
import { TEST_USER_ADMIN } from 'utils/testStubs';
import { UserProvider } from './user.provider';
import { useUser } from './user.hooks';

const {
  useCurrentUser,
  useCurrentUserOrgs,
  useHomeDashboardUrl,
  useUserInfo,
  useUserPreferences,
} = vi.hoisted(() => ({
  useCurrentUser: vi.fn(),
  useCurrentUserOrgs: vi.fn(),
  useHomeDashboardUrl: vi.fn(),
  useUserInfo: vi.fn(),
  useUserPreferences: vi.fn(),
}));

vi.mock('hooks/api/useUser', () => ({
  useCurrentUser,
  useCurrentUserOrgs,
  useHomeDashboardUrl,
  useUserInfo,
  useUserPreferences,
}));

const loaded = <T,>(data: T) => ({ data, isLoading: false, error: null });

const mockQueries = (
  preferences: object = loaded({}),
  home: object = loaded('/d/pmm-home/home-dashboard')
) => {
  useCurrentUser.mockReturnValue(
    loaded({ id: 1, login: 'admin', name: 'admin', orgId: 1 })
  );
  useCurrentUserOrgs.mockReturnValue(
    loaded([{ orgId: 1, name: 'Main Org.', role: OrgRole.Admin }])
  );
  useUserInfo.mockReturnValue(loaded(TEST_USER_ADMIN.info));
  useUserPreferences.mockReturnValue(preferences);
  useHomeDashboardUrl.mockReturnValue(home);
};

const renderUser = (isLoggedIn: boolean) =>
  renderHook(() => useUser(), {
    wrapper: ({ children }: PropsWithChildren) => (
      <AuthContext.Provider
        value={{ isLoading: false, isLoggedIn, isAnonymous: false }}
      >
        <UserProvider>{children}</UserProvider>
      </AuthContext.Provider>
    ),
  }).result.current;

describe('UserProvider', () => {
  it('builds the user once every query has data', () => {
    mockQueries();

    expect(renderUser(true)).toMatchObject({
      isLoading: false,
      user: { id: 1, isPMMAdmin: true },
    });
  });

  it.each([true, false])(
    'enables every user query only when logged in (isLoggedIn=%s)',
    (isLoggedIn) => {
      mockQueries();

      renderUser(isLoggedIn);

      for (const query of [
        useCurrentUser,
        useCurrentUserOrgs,
        useHomeDashboardUrl,
        useUserInfo,
        useUserPreferences,
      ]) {
        expect(query).toHaveBeenLastCalledWith({ enabled: isLoggedIn });
      }
    }
  );

  it('builds no user while logged out, even from cached data', () => {
    mockQueries();

    expect(renderUser(false).user).toBeUndefined();
  });

  it('stays loading until preferences arrive', () => {
    mockQueries({ data: undefined, isLoading: true, error: null });

    expect(renderUser(true)).toEqual({ isLoading: true, user: undefined });
  });

  it('waits for the home dashboard, but does not need it', () => {
    mockQueries(loaded({}), { isPending: true, isLoading: true });
    expect(renderUser(true)).toEqual({ isLoading: true, user: undefined });

    mockQueries(loaded({}), {
      isPending: false,
      isLoading: false,
      error: new Error('Bad gateway'),
    });
    expect(renderUser(true).user).toMatchObject({
      id: 1,
      homeDashboardUrl: undefined,
    });

    mockQueries();
    expect(renderUser(true).user?.homeDashboardUrl).toBe(
      '/d/pmm-home/home-dashboard'
    );
  });
});
