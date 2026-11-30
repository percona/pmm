import { CHARTS_EMPTY_TEXT } from '../charts.constants';
import type { SparklinePoint } from './sparkline.types';

export const summarize = (
  data: SparklinePoint[],
  valueFormatter: (value: number) => string
) => {
  if (data.length === 0) return CHARTS_EMPTY_TEXT;
  const values = data.map((point) => point.value);
  return `Latest ${valueFormatter(values[values.length - 1])}, lowest ${valueFormatter(
    Math.min(...values)
  )}, highest ${valueFormatter(Math.max(...values))}`;
};
