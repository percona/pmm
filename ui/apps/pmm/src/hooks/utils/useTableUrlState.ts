import { useLocation, useSearchParams } from 'react-router-dom';
import {
  usePerconaTableUrlState,
  type UsePerconaTableUrlStateOptions,
  type UsePerconaTableUrlStateResult,
} from '@percona/peak-ui';

export type UseTableUrlStateOptions = Omit<
  UsePerconaTableUrlStateOptions,
  'searchParams' | 'setSearchParams' | 'navigationKey'
>;

export type UseTableUrlStateResult = UsePerconaTableUrlStateResult;

export const useTableUrlState = (
  options: UseTableUrlStateOptions = {}
): UseTableUrlStateResult => {
  const [searchParams, setSearchParams] = useSearchParams();
  const { key: navigationKey } = useLocation();

  return usePerconaTableUrlState({
    searchParams,
    setSearchParams,
    navigationKey,
    ...options,
  });
};
