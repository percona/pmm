import { keepPreviousData, useQuery } from '@tanstack/react-query';
import {
  getRunSpans,
  isTraceId,
  listAgentRuns,
  listUntracedAgents,
} from 'api/agentRuns';

export const AGENT_RUNS_REFETCH_INTERVAL = 30_000;
export const RUNS_LIMIT = 1000;

export const RUN_RANGES: Record<string, number> = {
  '1h': 60 * 60 * 1000,
  '6h': 6 * 60 * 60 * 1000,
  '24h': 24 * 60 * 60 * 1000,
  '7d': 7 * 24 * 60 * 60 * 1000,
};

export const useAgentRuns = (range: string) =>
  useQuery({
    queryKey: ['agentRuns:list', range],
    queryFn: () => {
      const to = Date.now();
      return listAgentRuns(
        to - (RUN_RANGES[range] ?? RUN_RANGES['24h']),
        to,
        RUNS_LIMIT
      );
    },
    refetchInterval: AGENT_RUNS_REFETCH_INTERVAL,
    placeholderData: keepPreviousData,
  });

export const useUntracedAgents = (range: string) =>
  useQuery({
    queryKey: ['agentRuns:untraced', range],
    queryFn: () => {
      const to = Date.now();
      return listUntracedAgents(
        to - (RUN_RANGES[range] ?? RUN_RANGES['24h']),
        to
      );
    },
    refetchInterval: AGENT_RUNS_REFETCH_INTERVAL,
  });

export const useAgentRunSpans = (traceId: string | undefined) =>
  useQuery({
    queryKey: ['agentRuns:spans', traceId],
    queryFn: () => getRunSpans(traceId ?? ''),
    enabled: isTraceId(traceId),
    refetchInterval: AGENT_RUNS_REFETCH_INTERVAL,
  });
