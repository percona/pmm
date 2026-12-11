import { useQuery, type UseQueryOptions } from '@tanstack/react-query';
import {
  getNodeCapacity,
  hasKubernetesData,
  type NodeCapacity,
} from 'api/kubernetes';

export const useHasKubernetesData = (
  options?: Partial<UseQueryOptions<boolean>>
) =>
  useQuery({
    queryKey: ['kubernetes:has-data'],
    queryFn: () => hasKubernetesData(),
    ...options,
  });

export const useNodeCapacity = (
  options?: Partial<UseQueryOptions<NodeCapacity[]>>
) =>
  useQuery({
    queryKey: ['kubernetes:node-capacity'],
    queryFn: () => getNodeCapacity(),
    ...options,
  });
