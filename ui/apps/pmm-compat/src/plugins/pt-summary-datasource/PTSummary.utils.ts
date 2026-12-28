import type { DataQuery } from '@grafana/data';
import type { PTSummaryQueryType } from './PTSummary.types';

// Saved dashboards store an object in queryType, which DataQuery types as a string.
export const getQueryType = (query?: DataQuery): PTSummaryQueryType =>
  (query?.queryType ?? {}) as unknown as PTSummaryQueryType;

export const withQueryType = (
  query: DataQuery,
  queryType: PTSummaryQueryType
): DataQuery => ({
  ...query,
  queryType: queryType as unknown as string,
});
