import type { BlockSnapshot } from './blocks.types';
import { endedNow } from './blocks.utils';

const INPUT_NAMES = new Map([
  ['labelName', 'label_name'],
  ['serviceName', 'service_name'],
  ['orderBy', 'order_by'],
]);

// The input of pmm_ui_show_block that draws a block again, without its data. A period that ended when the block was
// drawn becomes the last time of that length, and any other keeps its two ends.
export const toBlockInput = (snapshot: BlockSnapshot) => {
  const { from, to, fetchedAt: _, data: __, ...fields } = snapshot;
  const block =
    fields.type === 'timeseries'
      ? {
          ...fields,
          queries: fields.queries.map(({ expr }) => expr),
          legends: fields.queries.map(({ legend }) => legend ?? ''),
        }
      : fields;
  const seconds = (Date.parse(to) - Date.parse(from)) / 1000;
  return Object.fromEntries(
    [
      ...Object.entries(block).map(([name, value]) => [
        INPUT_NAMES.get(name) ?? name,
        value,
      ]),
      ...(endedNow(snapshot)
        ? [['period_from', `now-${seconds}s`]]
        : [
            ['period_from', from],
            ['period_to', to],
          ]),
      // A block read from a saved chat has the same fields in another order.
    ].sort(([a], [b]) => a.localeCompare(b))
  );
};

// Whether a block always shows the same period.
export const hasFixedPeriod = ({ period_to }: { period_to?: unknown }) =>
  typeof period_to === 'string' && !/^now/i.test(period_to);
