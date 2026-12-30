import type { MetricPoint } from 'types/metrics.types';
import type { Problems } from 'types/problems.types';
import type { QueryDetail, TopQuery } from 'types/qan.types';
import type { z } from 'zod';
import type { blockSchema } from './parseBlock';

export type Block = z.output<typeof blockSchema>;
export type BlockType = Block['type'];
export type Unit = NonNullable<Extract<Block, { type: 'timeseries' }>['unit']>;

export interface BlockSeries {
  name: string;
  points: MetricPoint[];
}

export interface Bar {
  label: string;
  value: number;
}

interface BlockData {
  timeseries: {
    series: BlockSeries[];
    // Matching series that the chart doesn't show.
    leftOut: number;
    // Seconds between points.
    step: number;
    threshold?: { value: number; label: string };
  };
  stat: { value: number; points: MetricPoint[]; step: number };
  bars: { bars: Bar[]; leftOut: number };
  top_queries: { queries: TopQuery[]; total: number };
  query: QueryDetail;
  problems: Problems;
}

// What a block showed when the answer was written: the model's block, its absolute period and the data, all as JSON.
export type BlockSnapshot<T extends BlockType = BlockType> = {
  [K in T]: Extract<Block, { type: K }> & {
    // RFC 3339, like fetchedAt.
    from: string;
    to: string;
    fetchedAt: string;
    data: BlockData[K];
  };
}[T];

export interface BlockProps<T extends BlockType> {
  snapshot: BlockSnapshot<T>;
  // The enlarged view, with room for the full text and a taller chart.
  expanded?: boolean;
}
