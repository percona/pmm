import {
  type QueryClient,
  useMutation,
  useMutationState,
  useQuery,
  useQueryClient,
  type UseQueryOptions,
} from '@tanstack/react-query';
import { getStarredDashboards, unstarDashboard } from 'api/dashboards';
import { enqueueSnackbar } from 'notistack';
import { useCallback, useEffect, useMemo, useRef } from 'react';
import type { StarredDashboard } from 'types/dashboards.types';
import { USER_INFO_QUERY_KEY, useUpdateUserInfo, useUserInfo } from './useUser';

export const STARRED_DASHBOARDS_QUERY_KEY = ['dashboards:starred'];
const UNSTAR_MUTATION_KEY = ['dashboards:unstar'];

export const useStarredDashboards = (
  options?: Partial<UseQueryOptions<StarredDashboard[]>>
) =>
  useQuery({
    queryKey: STARRED_DASHBOARDS_QUERY_KEY,
    queryFn: () => getStarredDashboards(),
    ...options,
  });

// Reloads the order with the stars: merging a star change into a stale order
// would undo a reorder made in another tab.
export const refreshStarredDashboards = (queryClient: QueryClient) =>
  Promise.all([
    queryClient.invalidateQueries({ queryKey: STARRED_DASHBOARDS_QUERY_KEY }),
    queryClient.invalidateQueries({ queryKey: USER_INFO_QUERY_KEY }),
  ]);

// Sorts the dashboards by the UIDs' order; those it lacks go last, as they came.
const inOrder = (dashboards: StarredDashboard[], order: string[]) => {
  const position = new Map(order.map((uid, index) => [uid, index]));
  const rank = ({ uid }: StarredDashboard) => position.get(uid) ?? order.length;

  return [...dashboards].sort((a, b) => rank(a) - rank(b));
};

const sameOrder = (a: string[], b: string[]) =>
  a.length === b.length && a.every((uid, index) => uid === b[index]);

// The starred dashboards in the order the user saved. Whenever the list differs
// from that order, after a new star, an unstar or on a first visit, it is saved.
export const useOrderedStarredDashboards = (enabled: boolean) => {
  const queryClient = useQueryClient();
  const starredQuery = useStarredDashboards({ enabled });
  const userInfoQuery = useUserInfo({ enabled });
  const { mutate, variables, isPending } = useUpdateUserInfo({
    // Quick moves reach the server in the order they were made.
    scope: { id: 'starred-dashboards-order' },
  });
  const { mutate: unstar } = useMutation({
    mutationKey: UNSTAR_MUTATION_KEY,
    mutationFn: (uid: string) => unstarDashboard(uid),
    // Pending until the list without the dashboard is in, so it doesn't show
    // again meanwhile.
    onSuccess: () => refreshStarredDashboards(queryClient),
    onError: () =>
      enqueueSnackbar('Failed to remove the dashboard from Starred', {
        variant: 'error',
      }),
  });
  const unstarring = useMutationState({
    filters: { mutationKey: UNSTAR_MUTATION_KEY, status: 'pending' },
    select: ({ state }) => state.variables as string,
  });
  const lastSent = useRef<string[]>(undefined);
  // A save in flight wins over the order it replaces, even when an earlier
  // save comes back first.
  const savedOrder = isPending
    ? variables.starredDashboardsOrder?.values
    : userInfoQuery.data?.starredDashboardsOrder;

  const dashboards = useMemo(
    () =>
      starredQuery.data &&
      userInfoQuery.data &&
      inOrder(
        starredQuery.data.filter(({ uid }) => !unstarring.includes(uid)),
        savedOrder ?? []
      ),
    [starredQuery.data, userInfoQuery.data, savedOrder, unstarring]
  );

  const saveOrder = useCallback(
    (uids: string[]) => {
      lastSent.current = uids;
      mutate({ starredDashboardsOrder: { values: uids } });
    },
    [mutate]
  );

  // Cached data stays a success after the user signs out.
  const settled =
    enabled &&
    starredQuery.isSuccess &&
    !starredQuery.isFetching &&
    userInfoQuery.isSuccess &&
    !userInfoQuery.isFetching &&
    !isPending &&
    !unstarring.length;

  useEffect(() => {
    if (!settled || !dashboards) {
      return;
    }

    const uids = dashboards.map(({ uid }) => uid);

    // Sending the same list twice in a row would repeat a failing save.
    if (
      sameOrder(uids, savedOrder ?? []) ||
      (lastSent.current && sameOrder(uids, lastSent.current))
    ) {
      return;
    }

    saveOrder(uids);
  }, [settled, dashboards, savedOrder, saveOrder]);

  return { dashboards, saveOrder, unstar };
};
