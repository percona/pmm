import { getMetricsDatasourceUid } from 'api/metrics';
import type { BlockSnapshot } from '../blocks/blocks.types';
import { loadBlock } from '../blocks/loadBlock';
import { parseBlock } from '../blocks/parseBlock';
import { failureReason } from '../blocks/showBlockTool';
import { hasFixedPeriod } from '../blocks/toBlockInput';
import type { PageRange } from '../pages/pageContent';

export interface PinPeriod {
  // In place of the period of a pin that follows the present; left out, each pin keeps its own.
  range?: PageRange;
  // What "now" means for the pins.
  end: Date;
}

export interface LoadedPin {
  snapshot: BlockSnapshot;
  hasFixedPeriod: boolean;
}

interface LoadOptions extends PinPeriod {
  datasourceUid?: string;
  signal: AbortSignal;
}

// Reads the data of a pinned block, as the signed-in user.
export const loadPin = async (
  json: string,
  { range, end, datasourceUid, signal }: LoadOptions
): Promise<LoadedPin> => {
  const input = JSON.parse(json) as Record<string, unknown>;
  const isFixed = hasFixedPeriod(input);
  const { period_from: _, period_to: __, ...rest } = input;
  const { block, period } = parseBlock(
    range && !isFixed ? { ...rest, period_from: `now-${range}` } : input,
    end
  );
  try {
    return {
      snapshot: await loadBlock(block, {
        period,
        signal,
        getDatasourceUid: async () =>
          datasourceUid ?? (await getMetricsDatasourceUid()),
      }),
      hasFixedPeriod: isFixed,
    };
  } catch (err) {
    throw failureReason(err);
  }
};
