import { useQuery, UseQueryOptions } from '@tanstack/react-query';
import {
  getNodeCapacity,
  hasKubernetesData,
  NodeCapacity,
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
