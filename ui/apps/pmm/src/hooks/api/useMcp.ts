import { useQuery, type UseQueryOptions } from '@tanstack/react-query';
import { listMcpTools } from 'api/mcp';
import type { McpToolDescriptor } from 'types/mcp.types';

export const useMcpTools = (
  options?: Partial<UseQueryOptions<McpToolDescriptor[]>>
) =>
  useQuery({
    queryKey: ['mcp:listTools'],
    queryFn: () => listMcpTools(),
    staleTime: Infinity,
    ...options,
  });
