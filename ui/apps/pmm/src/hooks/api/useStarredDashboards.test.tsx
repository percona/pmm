import { QueryClient } from '@tanstack/react-query';
import { act, renderHook, waitFor } from '@testing-library/react';
import type { StarredDashboard } from 'types/dashboards.types';
import type { UserInfo } from 'types/user.types';
import { TEST_USER_ADMIN } from 'utils/testStubs';
import { wrapWithQueryProvider } from 'utils/testUtils';
import {
  refreshStarredDashboards,
  STARRED_DASHBOARDS_QUERY_KEY,
  useOrderedStarredDashboards,
} from './useStarredDashboards';
import { USER_INFO_QUERY_KEY, useUpdateUserInfo } from './useUser';

const {
  getStarredDashboards,
  unstarDashboard,
  getUserInfo,
  updateUserInfo,
  sendMessage,
} = vi.hoisted(() => ({
  getStarredDashboards: vi.fn(),
  unstarDashboard: vi.fn(),
  getUserInfo: vi.fn(),
  updateUserInfo: vi.fn(),
  sendMessage: vi.fn(),
}));

vi.mock('api/dashboards', () => ({ getStarredDashboards, unstarDashboard }));
vi.mock('api/user', () => ({ getUserInfo, updateUserInfo }));
vi.mock('lib/messenger', () => ({ default: { sendMessage } }));

const dashboard = (uid: string): StarredDashboard => ({
  uid,
  title: uid.toUpperCase(),
  url: `/graph/d/${uid}`,
});

const userInfo = (starredDashboardsOrder: string[]): UserInfo => ({
  ...TEST_USER_ADMIN.info,
  starredDashboardsOrder,
});

const savedOrder = (...uids: string[]) => ({
  starredDashboardsOrder: { values: uids },
});

const serve = (starred: string[], saved: string[]) => {
  getStarredDashboards.mockResolvedValue(starred.map(dashboard));
  getUserInfo.mockResolvedValue(userInfo(saved));
};

const renderOrdered = ({
  enabled = true,
  client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  }),
} = {}) => {
  const hook = renderHook(() => useOrderedStarredDashboards(enabled), {
    wrapper: ({ children }) => wrapWithQueryProvider(children, client),
  });

  return { ...hook, client };
};

const uidsOf = (dashboards?: StarredDashboard[]) =>
  dashboards?.map(({ uid }) => uid);

describe('useOrderedStarredDashboards', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    updateUserInfo.mockImplementation(({ starredDashboardsOrder }) =>
      Promise.resolve(userInfo(starredDashboardsOrder.values))
    );
  });

  it('lists the dashboards in the saved order, those starred since last, and saves that list', async () => {
    serve(['a', 'b', 'c', 'd'], ['c', 'gone', 'a']);
    const { result } = renderOrdered();

    await waitFor(() =>
      expect(updateUserInfo).toHaveBeenCalledExactlyOnceWith(
        savedOrder('c', 'a', 'b', 'd')
      )
    );
    expect(uidsOf(result.current.dashboards)).toEqual(['c', 'a', 'b', 'd']);
  });

  it("saves Grafana's order when there is none yet", async () => {
    serve(['b', 'a'], []);
    renderOrdered();

    await waitFor(() =>
      expect(updateUserInfo).toHaveBeenCalledExactlyOnceWith(
        savedOrder('b', 'a')
      )
    );
  });

  it('saves nothing while the list matches the saved order', async () => {
    serve(['a', 'b'], ['b', 'a']);
    const { result } = renderOrdered();

    await waitFor(() =>
      expect(uidsOf(result.current.dashboards)).toEqual(['b', 'a'])
    );
    expect(updateUserInfo).not.toHaveBeenCalled();
  });

  it('saves a new star only once the saved order has come back too', async () => {
    serve(['a', 'b'], ['b', 'a']);
    const { result, client } = renderOrdered();
    await waitFor(() => expect(result.current.dashboards).toBeDefined());
    let finishLoad = () => {};
    getStarredDashboards.mockResolvedValue(['a', 'b', 'c'].map(dashboard));
    // Another tab has saved a new order meanwhile.
    getUserInfo.mockImplementation(
      () =>
        new Promise((resolve) => {
          finishLoad = () => resolve(userInfo(['a', 'b']));
        })
    );

    act(() => {
      client.invalidateQueries();
    });
    await waitFor(() =>
      expect(uidsOf(result.current.dashboards)).toEqual(['b', 'a', 'c'])
    );
    act(() => finishLoad());

    await waitFor(() =>
      expect(updateUserInfo).toHaveBeenCalledExactlyOnceWith(
        savedOrder('a', 'b', 'c')
      )
    );
  });

  it('lists and saves nothing while the saved order fails to load', async () => {
    getStarredDashboards.mockResolvedValue([dashboard('a')]);
    getUserInfo.mockRejectedValue(new Error('down'));
    const { result, client } = renderOrdered();

    await waitFor(() =>
      expect(client.getQueryState(['user:me'])?.status).toBe('error')
    );
    expect(result.current.dashboards).toBeUndefined();
    expect(updateUserInfo).not.toHaveBeenCalled();
  });

  it('saves nothing while disabled, even from data cached before', async () => {
    const client = new QueryClient();
    client.setQueryData(
      STARRED_DASHBOARDS_QUERY_KEY,
      ['a', 'b'].map(dashboard)
    );
    client.setQueryData(USER_INFO_QUERY_KEY, userInfo(['b']));
    const { result } = renderOrdered({ enabled: false, client });

    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 100));
    });

    expect(uidsOf(result.current.dashboards)).toEqual(['b', 'a']);
    expect(updateUserInfo).not.toHaveBeenCalled();
  });

  it('shows a new order at once, and keeps it once saved', async () => {
    serve(['a', 'b', 'c'], ['a', 'b', 'c']);
    const { result, client } = renderOrdered();
    await waitFor(() => expect(result.current.dashboards).toBeDefined());
    let finishSave = () => {};
    updateUserInfo.mockImplementationOnce(
      ({ starredDashboardsOrder }) =>
        new Promise((resolve) => {
          finishSave = () => resolve(userInfo(starredDashboardsOrder.values));
        })
    );

    act(() => result.current.saveOrder(['c', 'a', 'b']));

    await waitFor(() =>
      expect(uidsOf(result.current.dashboards)).toEqual(['c', 'a', 'b'])
    );
    expect(updateUserInfo).toHaveBeenCalledExactlyOnceWith(
      savedOrder('c', 'a', 'b')
    );

    act(() => finishSave());

    await waitFor(() =>
      expect(client.getQueryData(['user:me'])).toEqual(
        userInfo(['c', 'a', 'b'])
      )
    );
    expect(uidsOf(result.current.dashboards)).toEqual(['c', 'a', 'b']);
    expect(updateUserInfo).toHaveBeenCalledOnce();
  });

  it('goes back to the saved order when a save fails', async () => {
    serve(['a', 'b'], ['a', 'b']);
    const { result } = renderOrdered();
    await waitFor(() => expect(result.current.dashboards).toBeDefined());
    let failSave = () => {};
    updateUserInfo.mockImplementationOnce(
      () =>
        new Promise((_, reject) => {
          failSave = () => reject(new Error('down'));
        })
    );

    act(() => result.current.saveOrder(['b', 'a']));
    await waitFor(() =>
      expect(uidsOf(result.current.dashboards)).toEqual(['b', 'a'])
    );
    act(() => failSave());

    await waitFor(() =>
      expect(uidsOf(result.current.dashboards)).toEqual(['a', 'b'])
    );
    expect(updateUserInfo).toHaveBeenCalledOnce();
  });

  it('does not send again a list whose save failed', async () => {
    serve(['a', 'b'], []);
    let failSave = () => {};
    updateUserInfo.mockImplementation(
      () =>
        new Promise((_, reject) => {
          failSave = () => reject(new Error('down'));
        })
    );
    renderOrdered();
    await waitFor(() => expect(updateUserInfo).toHaveBeenCalledOnce());

    await act(async () => {
      failSave();
      await new Promise((resolve) => setTimeout(resolve, 100));
    });

    expect(updateUserInfo).toHaveBeenCalledOnce();
  });

  it('hides an unstarred dashboard at once, and saves the order without it once the stars are back', async () => {
    serve(['a', 'b', 'c'], ['a', 'b', 'c']);
    const { result } = renderOrdered();
    await waitFor(() => expect(result.current.dashboards).toBeDefined());
    let finishUnstar = () => {};
    let finishLoad = () => {};
    unstarDashboard.mockImplementation(
      () =>
        new Promise<void>((resolve) => {
          finishUnstar = resolve;
        })
    );
    getStarredDashboards.mockImplementation(
      () =>
        new Promise((resolve) => {
          finishLoad = () => resolve(['a', 'c'].map(dashboard));
        })
    );

    let unstarring = Promise.resolve();
    act(() => {
      unstarring = result.current.unstar('b');
    });

    await waitFor(() =>
      expect(uidsOf(result.current.dashboards)).toEqual(['a', 'c'])
    );
    expect(unstarDashboard).toHaveBeenCalledExactlyOnceWith('b');

    expect(sendMessage).not.toHaveBeenCalled();

    act(() => finishUnstar());
    await waitFor(() => expect(getStarredDashboards).toHaveBeenCalledTimes(2));

    expect(sendMessage).toHaveBeenCalledExactlyOnceWith({
      type: 'REFRESH_DASHBOARD_STARS',
    });
    expect(uidsOf(result.current.dashboards)).toEqual(['a', 'c']);
    expect(updateUserInfo).not.toHaveBeenCalled();

    act(() => finishLoad());

    await waitFor(() =>
      expect(updateUserInfo).toHaveBeenCalledExactlyOnceWith(
        savedOrder('a', 'c')
      )
    );
    await expect(unstarring).resolves.toBeUndefined();
  });

  it('puts a dashboard back in its place, unsaved, when unstarring it fails', async () => {
    serve(['a', 'b', 'c'], ['a', 'b', 'c']);
    const { result } = renderOrdered();
    await waitFor(() => expect(result.current.dashboards).toBeDefined());
    let failUnstar = () => {};
    unstarDashboard.mockImplementation(
      () =>
        new Promise<void>((_, reject) => {
          failUnstar = () => reject(new Error('down'));
        })
    );

    let unstarError: unknown;
    act(() => {
      result.current.unstar('b').catch((error: unknown) => {
        unstarError = error;
      });
    });
    await waitFor(() =>
      expect(uidsOf(result.current.dashboards)).toEqual(['a', 'c'])
    );
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 100));
      failUnstar();
    });

    await waitFor(() =>
      expect(uidsOf(result.current.dashboards)).toEqual(['a', 'b', 'c'])
    );
    expect(unstarError).toEqual(new Error('down'));
    expect(sendMessage).not.toHaveBeenCalled();
    expect(updateUserInfo).not.toHaveBeenCalled();
  });

  it('keeps a saved order when an older reload of it comes back after the save', async () => {
    serve(['a', 'b', 'c'], ['a', 'b', 'c']);
    const { result, client } = renderOrdered();
    await waitFor(() => expect(result.current.dashboards).toBeDefined());
    let finishSave = () => {};
    let finishStaleLoad = () => {};
    updateUserInfo.mockImplementationOnce(
      ({ starredDashboardsOrder }) =>
        new Promise((resolve) => {
          finishSave = () => resolve(userInfo(starredDashboardsOrder.values));
        })
    );
    unstarDashboard.mockResolvedValue(undefined);
    getStarredDashboards.mockResolvedValue(['a', 'b'].map(dashboard));
    // Answered before the save is stored, but arrives after it.
    getUserInfo.mockImplementation(
      () =>
        new Promise((resolve) => {
          finishStaleLoad = () => resolve(userInfo(['a', 'b', 'c']));
        })
    );

    act(() => result.current.saveOrder(['b', 'a', 'c']));
    act(() => {
      void result.current.unstar('c');
    });
    await waitFor(() => expect(getUserInfo).toHaveBeenCalledTimes(2));
    await act(async () => {
      finishSave();
      await new Promise((resolve) => setTimeout(resolve, 50));
    });
    await act(async () => {
      finishStaleLoad();
      await new Promise((resolve) => setTimeout(resolve, 50));
    });

    await waitFor(() =>
      expect(updateUserInfo).toHaveBeenLastCalledWith(savedOrder('b', 'a'))
    );
    expect(uidsOf(result.current.dashboards)).toEqual(['b', 'a']);
    expect(client.getQueryData(USER_INFO_QUERY_KEY)).toEqual(
      userInfo(['b', 'a'])
    );
  });

  it('holds back other user info saves until an order save is back', async () => {
    serve(['a', 'b'], ['a', 'b']);
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const { result } = renderHook(
      () => ({
        ordered: useOrderedStarredDashboards(true),
        tour: useUpdateUserInfo(),
      }),
      { wrapper: ({ children }) => wrapWithQueryProvider(children, client) }
    );
    await waitFor(() =>
      expect(result.current.ordered.dashboards).toBeDefined()
    );
    let finishSave = () => {};
    updateUserInfo.mockImplementationOnce(
      ({ starredDashboardsOrder }) =>
        new Promise((resolve) => {
          finishSave = () => resolve(userInfo(starredDashboardsOrder.values));
        })
    );
    updateUserInfo.mockImplementationOnce(() =>
      Promise.resolve({ ...userInfo(['b', 'a']), productTourCompleted: true })
    );

    act(() => result.current.ordered.saveOrder(['b', 'a']));
    act(() => result.current.tour.mutate({ productTourCompleted: true }));
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 50));
    });

    expect(updateUserInfo).toHaveBeenCalledExactlyOnceWith(
      savedOrder('b', 'a')
    );

    act(() => finishSave());

    await waitFor(() =>
      expect(updateUserInfo).toHaveBeenLastCalledWith({
        productTourCompleted: true,
      })
    );
  });
});

describe('refreshStarredDashboards', () => {
  it('reloads the saved order together with the stars', async () => {
    const client = new QueryClient();
    const invalidate = vi.spyOn(client, 'invalidateQueries');

    await refreshStarredDashboards(client);

    expect(invalidate.mock.calls).toEqual([
      [{ queryKey: STARRED_DASHBOARDS_QUERY_KEY }],
      [{ queryKey: USER_INFO_QUERY_KEY }],
    ]);
  });
});
