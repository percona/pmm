import { useMemo } from 'react';
import { useLocation, useSearchParams } from 'react-router-dom';
import {
  usePerconaTableUrlState,
  type UsePerconaTableUrlStateOptions,
  type UsePerconaTableUrlStateResult,
} from '@percona/peak-ui';

export type UseTableUrlStateOptions = Omit<
  UsePerconaTableUrlStateOptions,
  'searchParams' | 'setSearchParams'
>;

export type UseTableUrlStateResult = UsePerconaTableUrlStateResult;

export const useTableUrlState = (
  options: UseTableUrlStateOptions = {}
): UseTableUrlStateResult => {
  const [, setSearchParams] = useSearchParams();
  const location = useLocation();
  // A new object for every navigation, even to the same URL, so the hook sees each of its writes land.
  const searchParams = useMemo(
    () => new URLSearchParams(location.search),
    [location]
  );

  return usePerconaTableUrlState({
    searchParams,
    setSearchParams,
    ...options,
  });
};
