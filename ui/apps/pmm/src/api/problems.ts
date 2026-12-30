import type { Problem, Problems, SkippedSource } from 'types/problems.types';
import { callMcpTool } from './mcp';

interface ProblemsResult {
  problems: (Pick<Problem, 'severity' | 'source' | 'what' | 'since'> & {
    service_name?: string;
    node_name?: string;
    queryid?: string;
    pmm_url?: string;
  })[];
  page: { total: number };
  skipped?: SkippedSource[];
}

export interface ProblemsFilter {
  serviceName?: string;
  limit: number;
}

// What needs attention now, as PMM's pmm_problems tool finds it for the signed-in user.
export const getProblems = async (
  { serviceName, limit }: ProblemsFilter,
  signal?: AbortSignal
): Promise<Problems> => {
  const outcome = await callMcpTool(
    'pmm_problems',
    { service_name: serviceName, limit },
    signal
  );
  if ('error' in outcome) {
    // The first line repeats the error's code.
    throw new Error(outcome.message.replace(/^error: \w+\n/, ''));
  }
  const { problems, page, skipped } = outcome.structured as ProblemsResult;
  return {
    problems: problems.map(
      ({ service_name, node_name, pmm_url, ...problem }) => ({
        severity: problem.severity,
        source: problem.source,
        what: problem.what,
        since: problem.since,
        queryid: problem.queryid,
        serviceName: service_name,
        nodeName: node_name,
        pmmUrl: pmm_url,
      })
    ),
    total: page.total,
    skipped: skipped ?? [],
  };
};
