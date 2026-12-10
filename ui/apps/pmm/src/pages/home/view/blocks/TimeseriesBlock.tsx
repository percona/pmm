import { FC } from 'react';
import { TimeSeriesChart } from '@percona/peak-ui';
import { useInstantQuery, useRangeQueries } from 'hooks/api/useMetrics';
import { formatValue } from '../../home.utils';
import { BlockFrame } from './BlockFrame';
import { BlockProps } from './blocks.types';

const seriesName = (labels: Record<string, string>, legend?: string) => {
  if (legend) {
    return legend.replace(
      /\{\{\s*(\w+)\s*\}\}/g,
      (_, name: string) => labels[name] ?? ''
    );
  }
  return Object.values(labels).join(', ');
};

export const TimeseriesBlock: FC<BlockProps> = ({
  block,
  window,
  shared,
  onEmptyChange,
}) => {
  const queries = block.queries ?? [];
  const results = useRangeQueries(
    queries.map((q) => q.expr),
    window
  );
  const thresholdExpr = block.threshold?.expr;
  const instant = useInstantQuery(
    thresholdExpr ?? '',
    window.to,
    !!thresholdExpr
  );

  const series = results.flatMap((result, i) =>
    (result.data ?? []).map((s) => ({
      label: seriesName(s.labels, queries[i].legend) || block.title || 'Value',
      data: s.points.map((p) => ({ timestamp: p.time, value: p.value })),
    }))
  );
  const loading = results.some((r) => r.isLoading);
  const error = results.find((r) => r.error)?.error ?? null;
  const thresholdValue = block.threshold?.value ?? instant.data?.[0]?.value;
  const threshold =
    block.threshold && thresholdValue !== undefined
      ? { value: thresholdValue, label: block.threshold.label }
      : undefined;

  return (
    <BlockFrame
      id={block.id}
      title={block.title}
      loading={loading}
      error={error}
      empty={series.length === 0}
      shared={shared}
      onEmptyChange={onEmptyChange}
    >
      <TimeSeriesChart
        series={series}
        threshold={threshold}
        loading={loading}
        valueFormatter={(v) => formatValue(v, block.unit)}
      />
    </BlockFrame>
  );
};
