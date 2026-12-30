import { useQuery } from '@tanstack/react-query';
import { getProblems } from 'api/problems';

const STALE_MS = 5 * 60_000;
// The most that pmm_problems returns.
const LIMIT = 100;

// What needs attention now. PMM Server reads several sources for it, so it is asked only for a list that shows.
export const useProblems = ({ enabled }: { enabled: boolean }) =>
  useQuery({
    queryKey: ['mcp:problems'],
    queryFn: ({ signal }) => getProblems({ limit: LIMIT }, signal),
    staleTime: STALE_MS,
    enabled,
  });
