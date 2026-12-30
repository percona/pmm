// A sample: its time in Unix seconds and its value.
export type MetricPoint = [time: number, value: number];

export interface MetricSeries {
  labels: Record<string, string>;
  points: MetricPoint[];
}

export interface MetricSample {
  labels: Record<string, string>;
  value: number;
}
