import type { UseTableUrlStateResult } from 'hooks/utils/useTableUrlState';
import type {
  InvestigationStatus,
  SearchInvestigationsParams,
} from 'types/assistant.types';

type TableState = UseTableUrlStateResult['tableProps']['state'];

const SCOPES = ['mine', 'shared'] as const;
const STATUSES: InvestigationStatus[] = ['open', 'resolved'];
// What PMM Server takes.
const MAX_SEARCH = 200;

// The search that the table shows. The filters come from the URL, so they can hold anything.
export const toSearchParams = ({
  columnFilters,
  globalFilter,
  pagination: { pageIndex, pageSize },
}: TableState): SearchInvestigationsParams => {
  const pick = <T extends string>(id: string, values: readonly T[]) => {
    const filter = columnFilters.find((filter) => filter.id === id);
    return values.find((value) => value === filter?.value);
  };
  return {
    search: globalFilter.trim().slice(0, MAX_SEARCH) || undefined,
    scope: pick('author', SCOPES),
    status: pick('status', STATUSES),
    pageIndex,
    pageSize,
  };
};
