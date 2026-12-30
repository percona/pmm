import { getMetricsDatasourceUid } from 'api/metrics';
import type { BlockSnapshot } from '../blocks/blocks.types';
import { loadBlock } from '../blocks/loadBlock';
import { parseBlock } from '../blocks/parseBlock';
import { failureReason } from '../blocks/showBlockTool';
import { hasFixedPeriod } from '../blocks/toBlockInput';

export interface LoadedPin {
  snapshot: BlockSnapshot;
  hasFixedPeriod: boolean;
}

// Reads the data of a pinned block as of now, as the signed-in user.
export const loadPin = async (
  json: string,
  datasourceUid: string | undefined,
  signal: AbortSignal
): Promise<LoadedPin> => {
  const input = JSON.parse(json) as object;
  const { block, period } = parseBlock(input, new Date());
  try {
    return {
      snapshot: await loadBlock(block, {
        period,
        signal,
        getDatasourceUid: async () =>
          datasourceUid ?? (await getMetricsDatasourceUid()),
      }),
      hasFixedPeriod: hasFixedPeriod(input),
    };
  } catch (err) {
    throw failureReason(err);
  }
};
