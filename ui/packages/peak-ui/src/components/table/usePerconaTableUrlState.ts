import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type MutableRefObject,
} from 'react';
import {
  MRT_ColumnFiltersState,
  MRT_PaginationState,
  MRT_SortingState,
  MRT_Updater,
} from 'material-react-table';
import {
  cloneColumnFilters,
  isSameTableState,
  mergePerconaTableState,
  resolveUpdater,
  stableDependencyKey,
} from './tableState.utils';
import {
  type TableControlledState,
  type TableStateValues,
} from './tableState.types';
import {
  parseTableUrlState,
  serializeTableUrlState,
  hasActiveColumnFilters,
  resolveTableUrlSync,
  normalizeSearchParamsKey,
  type TableUrlStateOptions,
  type TableUrlSyncKey,
} from './tableUrlState.utils';

export interface UsePerconaTableUrlStateOptions extends TableUrlStateOptions {
  /** Current URL query parameters, for example from React Router's `useSearchParams`. */
  searchParams: URLSearchParams;
  /** A value that changes on every navigation, even one that keeps the URL, such as React Router's `location.key`; lets the table tell a late URL write from one the router skipped, so a slow page keeps showing the newest value. */
  navigationKey?: string;
  /** Writes updated query parameters back to the URL. */
  setSearchParams: (
    next: URLSearchParams,
    options?: { replace?: boolean }
  ) => void;
  /** Delay in ms before typed filters and search text reach the URL, so keystrokes are batched. Defaults to 300. */
  debounceMs?: number;
  /** Rewrites the current history entry on every change, so the back button skips filter, sort, and page changes; false adds entries. Defaults to true. */
  replace?: boolean;
  /** Extra Material React Table state to merge into `tableProps.state`, such as row selection. */
  additionalState?: Record<string, unknown>;
  /** Opens the column filter row at first render even when no filter is active. */
  initialShowColumnFilters?: boolean;
  /** Opens the search box at first render even when it is empty. */
  initialShowGlobalFilter?: boolean;
}

export type PerconaTableUrlControlledState = TableStateValues & {
  /** Whether the column filter row is open. */
  showColumnFilters: boolean;
  /** Whether the search box is open. */
  showGlobalFilter: boolean;
} & Record<string, unknown>;

export interface UsePerconaTableUrlStateResult {
  /** Filters, search text, sorting, and pagination with their handlers, for hooks such as `useNavigableRows`. */
  tableState: TableControlledState;
  /** Spread onto `Table` so filters, search, sorting, and pagination follow the URL; the filter row and search box open when the URL fills them. */
  tableProps: Pick<
    TableControlledState,
    | 'state'
    | 'onColumnFiltersChange'
    | 'onGlobalFilterChange'
    | 'onSortingChange'
    | 'onPaginationChange'
  > & {
    /** Table state, including whether the filter row and the search box are open. */
    state: PerconaTableUrlControlledState;
    /** Receives the new open or closed state of the filter row. */
    onShowColumnFiltersChange: (updater: MRT_Updater<boolean>) => void;
    /** Receives the new open or closed state of the search box. */
    onShowGlobalFilterChange: (updater: MRT_Updater<boolean>) => void;
  };
}

type FullTableUrlState = TableStateValues & {
  showColumnFilters: boolean;
  showGlobalFilter: boolean;
};

const DEFAULT_DEBOUNCE_MS = 300;

const clearDebouncedUrlWriteTimers = (
  columnFilterTimerRef: MutableRefObject<ReturnType<typeof setTimeout> | null>,
  globalFilterTimerRef: MutableRefObject<ReturnType<typeof setTimeout> | null>
) => {
  if (columnFilterTimerRef.current) {
    clearTimeout(columnFilterTimerRef.current);
    columnFilterTimerRef.current = null;
  }
  if (globalFilterTimerRef.current) {
    clearTimeout(globalFilterTimerRef.current);
    globalFilterTimerRef.current = null;
  }
};

const isUrlSyncEnabled = (
  sync: Partial<Record<TableUrlSyncKey, boolean>> | undefined,
  key: TableUrlSyncKey
) => resolveTableUrlSync(sync)[key];

const mergeStateFromUrl = (
  prev: FullTableUrlState,
  searchParams: URLSearchParams,
  urlOptions: TableUrlStateOptions
): FullTableUrlState => {
  const parsed = parseTableUrlState(searchParams, urlOptions);
  const sync = resolveTableUrlSync(urlOptions.sync);
  const columnFilters = sync.filters
    ? cloneColumnFilters(parsed.columnFilters)
    : prev.columnFilters;
  const globalFilter = sync.globalFilter
    ? parsed.globalFilter
    : prev.globalFilter;

  return {
    columnFilters,
    globalFilter,
    sorting: sync.sort ? parsed.sorting : prev.sorting,
    pagination: sync.pagination ? parsed.pagination : prev.pagination,
    showColumnFilters: hasActiveColumnFilters(columnFilters)
      ? true
      : prev.showColumnFilters,
    showGlobalFilter: globalFilter ? true : prev.showGlobalFilter,
  };
};

const toTableStateValues = ({
  columnFilters,
  globalFilter,
  sorting,
  pagination,
}: FullTableUrlState): TableStateValues => ({
  columnFilters,
  globalFilter,
  sorting,
  pagination,
});

const isSameFullTableUrlState = (
  a: FullTableUrlState,
  b: FullTableUrlState
): boolean => stableDependencyKey(a) === stableDependencyKey(b);

const createStateFromUrl = (
  searchParams: URLSearchParams,
  urlOptions: TableUrlStateOptions,
  initialShowColumnFilters = false,
  initialShowGlobalFilter = false
): FullTableUrlState => {
  const parsed = parseTableUrlState(searchParams, urlOptions);
  const columnFilters = cloneColumnFilters(parsed.columnFilters);
  return {
    ...parsed,
    columnFilters,
    showColumnFilters:
      hasActiveColumnFilters(columnFilters) || initialShowColumnFilters,
    showGlobalFilter: !!parsed.globalFilter || initialShowGlobalFilter,
  };
};

export function usePerconaTableUrlState({
  searchParams,
  setSearchParams,
  navigationKey,
  paramPrefix,
  defaults,
  sync,
  debounceMs = DEFAULT_DEBOUNCE_MS,
  replace = true,
  additionalState,
  initialShowColumnFilters = false,
  initialShowGlobalFilter = false,
}: UsePerconaTableUrlStateOptions): UsePerconaTableUrlStateResult {
  const syncKey = stableDependencyKey(sync);
  const defaultsKey = stableDependencyKey(defaults);
  const additionalStateKey = stableDependencyKey(additionalState);
  const urlOptions = useMemo(
    () => ({ paramPrefix, defaults, sync }),
    // defaults/sync objects are compared by serialized keys to avoid unstable deps
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [paramPrefix, defaultsKey, syncKey]
  );

  const searchParamsKey = searchParams.toString();

  const [state, setState] = useState<FullTableUrlState>(() =>
    createStateFromUrl(
      searchParams,
      urlOptions,
      initialShowColumnFilters,
      initialShowGlobalFilter
    )
  );

  const globalFilterTimerRef = useRef<ReturnType<typeof setTimeout> | null>(
    null
  );
  const columnFilterTimerRef = useRef<ReturnType<typeof setTimeout> | null>(
    null
  );
  // Keys written to the URL that the router has not rendered yet, oldest first, never repeated.
  const pendingWrittenKeysRef = useRef<string[]>([]);
  // A write whose key is already pending, held until the queue drains.
  const deferredWriteRef = useRef<URLSearchParams | null>(null);
  // The URL as it will be once pending writes land; the base for the next write.
  const latestSearchParamsRef = useRef(searchParams);
  // The URL the router rendered last.
  const renderedKeyRef = useRef(normalizeSearchParamsKey(searchParams));
  const reconciledUrlOptionsRef = useRef(urlOptions);
  const latestTableStateRef = useRef(state);
  const hasNavigationKey = navigationKey !== undefined;

  const sendUrlWrite = useCallback(
    (nextParams: URLSearchParams) => {
      pendingWrittenKeysRef.current.push(normalizeSearchParamsKey(nextParams));
      setSearchParams(nextParams, { replace });
    },
    [replace, setSearchParams]
  );
  const sendUrlWriteRef = useRef(sendUrlWrite);

  useEffect(() => {
    sendUrlWriteRef.current = sendUrlWrite;
  }, [sendUrlWrite]);

  useEffect(() => {
    latestTableStateRef.current = state;
  }, [state]);

  useEffect(() => {
    // Back and Forward land on another history entry, so no pending write will render as sent.
    const forgetPendingWrites = () => {
      pendingWrittenKeysRef.current = [];
      deferredWriteRef.current = null;
    };
    window.addEventListener('popstate', forgetPendingWrites);
    return () => window.removeEventListener('popstate', forgetPendingWrites);
  }, []);

  useEffect(() => {
    const incomingKey = normalizeSearchParamsKey(searchParams);
    renderedKeyRef.current = incomingKey;
    const pendingKeys = pendingWrittenKeysRef.current;
    const pendingIndex = pendingKeys.indexOf(incomingKey);
    if (pendingIndex !== -1) {
      // The router may skip superseded writes, so drop every older pending key too.
      pendingKeys.splice(0, pendingIndex + 1);
      if (pendingKeys.length > 0) {
        return;
      }
      const deferredWrite = deferredWriteRef.current;
      deferredWriteRef.current = null;
      if (
        deferredWrite &&
        normalizeSearchParamsKey(deferredWrite) !== incomingKey
      ) {
        sendUrlWriteRef.current(deferredWrite);
        return;
      }
      latestSearchParamsRef.current = searchParams;
      return;
    }

    const urlOptionsChanged = reconciledUrlOptionsRef.current !== urlOptions;
    reconciledUrlOptionsRef.current = urlOptions;
    // A navigation that keeps the URL, such as a hash or state change, leaves the table and its unwritten text alone.
    if (
      !urlOptionsChanged &&
      pendingKeys.length === 0 &&
      !deferredWriteRef.current &&
      incomingKey === normalizeSearchParamsKey(latestSearchParamsRef.current)
    ) {
      return;
    }

    pendingWrittenKeysRef.current = [];
    deferredWriteRef.current = null;
    latestSearchParamsRef.current = searchParams;
    clearDebouncedUrlWriteTimers(columnFilterTimerRef, globalFilterTimerRef);

    setState((prev) => {
      const next = mergeStateFromUrl(prev, searchParams, urlOptions);
      return isSameFullTableUrlState(prev, next) ? prev : next;
    });
  }, [searchParams, searchParamsKey, navigationKey, urlOptions]);

  const writeUrl = useCallback(
    (nextState: TableStateValues) => {
      const currentParams = latestSearchParamsRef.current;
      const nextParams = serializeTableUrlState(
        nextState,
        currentParams,
        urlOptions
      );
      const nextKey = normalizeSearchParamsKey(nextParams);
      const currentKey = normalizeSearchParamsKey(currentParams);

      if (nextKey === currentKey) {
        return;
      }
      latestSearchParamsRef.current = nextParams;
      const pendingKeys = pendingWrittenKeysRef.current;
      // Without a navigation key a router that skips writes onto the URL it shows sends no signal, so take them as skipped.
      if (
        !hasNavigationKey &&
        pendingKeys[pendingKeys.length - 1] === renderedKeyRef.current
      ) {
        pendingWrittenKeysRef.current = [];
      }
      // A repeated pending key would make its two renders indistinguishable.
      if (pendingWrittenKeysRef.current.includes(nextKey)) {
        deferredWriteRef.current = nextParams;
        return;
      }
      deferredWriteRef.current = null;
      sendUrlWrite(nextParams);
    },
    [hasNavigationKey, sendUrlWrite, urlOptions]
  );

  const scheduleDebouncedUrlWrite = useCallback(
    (timerRef: MutableRefObject<ReturnType<typeof setTimeout> | null>) => {
      if (timerRef.current) {
        clearTimeout(timerRef.current);
      }
      timerRef.current = setTimeout(() => {
        writeUrl(toTableStateValues(latestTableStateRef.current));
      }, debounceMs);
    },
    [debounceMs, writeUrl]
  );

  const commitState = useCallback(
    (
      updater: (prev: TableStateValues) => TableStateValues,
      writeToUrl = true
    ) => {
      const prev = latestTableStateRef.current;
      const nextTableState = updater(toTableStateValues(prev));
      if (isSameTableState(toTableStateValues(prev), nextTableState)) {
        return;
      }
      const next = { ...prev, ...nextTableState };
      latestTableStateRef.current = next;
      setState(next);
      if (writeToUrl) {
        writeUrl(nextTableState);
      }
    },
    [writeUrl]
  );

  const onColumnFiltersChange = useCallback(
    (updater: MRT_Updater<MRT_ColumnFiltersState>) => {
      const prev = latestTableStateRef.current;
      const nextColumnFilters = cloneColumnFilters(
        resolveUpdater(updater, cloneColumnFilters(prev.columnFilters))
      );
      const nextTableState = {
        ...toTableStateValues(prev),
        columnFilters: nextColumnFilters,
      };
      if (isSameTableState(toTableStateValues(prev), nextTableState)) {
        return;
      }
      const next = { ...prev, ...nextTableState };
      latestTableStateRef.current = next;
      setState(next);

      if (isUrlSyncEnabled(sync, 'filters')) {
        scheduleDebouncedUrlWrite(columnFilterTimerRef);
      }
    },
    [scheduleDebouncedUrlWrite, sync]
  );

  const onSortingChange = useCallback(
    (updater: MRT_Updater<MRT_SortingState>) => {
      commitState(
        (prev) => ({ ...prev, sorting: resolveUpdater(updater, prev.sorting) }),
        isUrlSyncEnabled(sync, 'sort')
      );
    },
    [commitState, sync]
  );

  const onPaginationChange = useCallback(
    (updater: MRT_Updater<MRT_PaginationState>) => {
      commitState(
        (prev) => ({
          ...prev,
          pagination: resolveUpdater(updater, prev.pagination),
        }),
        isUrlSyncEnabled(sync, 'pagination')
      );
    },
    [commitState, sync]
  );

  const onGlobalFilterChange = useCallback(
    (updater: MRT_Updater<string>) => {
      const prev = latestTableStateRef.current;
      // MRT's search clear button passes undefined.
      const nextGlobalFilter = resolveUpdater(updater, prev.globalFilter) ?? '';
      if (nextGlobalFilter === prev.globalFilter) {
        return;
      }
      const next = { ...prev, globalFilter: nextGlobalFilter };
      latestTableStateRef.current = next;
      setState(next);

      if (isUrlSyncEnabled(sync, 'globalFilter')) {
        scheduleDebouncedUrlWrite(globalFilterTimerRef);
      }
    },
    [scheduleDebouncedUrlWrite, sync]
  );

  useEffect(
    () => () => {
      clearDebouncedUrlWriteTimers(columnFilterTimerRef, globalFilterTimerRef);
    },
    []
  );

  const onShowColumnFiltersChange = useCallback(
    (updater: MRT_Updater<boolean>) => {
      const prev = latestTableStateRef.current;
      const next = {
        ...prev,
        showColumnFilters: resolveUpdater(updater, prev.showColumnFilters),
      };
      latestTableStateRef.current = next;
      setState(next);
    },
    []
  );

  const onShowGlobalFilterChange = useCallback(
    (updater: MRT_Updater<boolean>) => {
      const prev = latestTableStateRef.current;
      const next = {
        ...prev,
        showGlobalFilter: resolveUpdater(updater, prev.showGlobalFilter),
      };
      latestTableStateRef.current = next;
      setState(next);
    },
    []
  );

  const columnFiltersKey = stableDependencyKey(state.columnFilters);
  const columnFiltersForTable = useMemo(
    () => cloneColumnFilters(state.columnFilters),
    // columnFiltersKey keeps the clone reference stable when values are unchanged.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [columnFiltersKey]
  );

  const tableValues = useMemo(
    (): TableStateValues => ({
      columnFilters: columnFiltersForTable,
      globalFilter: state.globalFilter,
      sorting: state.sorting,
      pagination: state.pagination,
    }),
    [columnFiltersForTable, state.globalFilter, state.sorting, state.pagination]
  );

  const tableState = useMemo<TableControlledState>(
    () => ({
      state: tableValues,
      onColumnFiltersChange,
      onGlobalFilterChange,
      onSortingChange,
      onPaginationChange,
    }),
    [
      tableValues,
      onColumnFiltersChange,
      onGlobalFilterChange,
      onSortingChange,
      onPaginationChange,
    ]
  );

  const tableProps = useMemo(
    () => ({
      ...tableState,
      state: mergePerconaTableState(
        {
          ...tableValues,
          showColumnFilters: state.showColumnFilters,
          showGlobalFilter: state.showGlobalFilter,
        },
        additionalState
      ),
      onShowColumnFiltersChange,
      onShowGlobalFilterChange,
    }),
    // additionalState is compared by serialized key to avoid unstable deps
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [
      tableState,
      tableValues,
      state.showColumnFilters,
      state.showGlobalFilter,
      additionalStateKey,
      onShowColumnFiltersChange,
      onShowGlobalFilterChange,
    ]
  );

  return {
    tableState,
    tableProps,
  };
}

export default usePerconaTableUrlState;
