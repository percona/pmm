import { FC } from 'react';
import { StatTile } from '@percona/peak-ui';
import { useInstantQuery, useRangeQuery } from 'hooks/api/useMetrics';
import { formatValue } from '../../home.utils';
import { BlockFrame } from './BlockFrame';
import { BlockProps } from './blocks.types';

export const StatBlock: FC<BlockProps> = ({
  block,
  window,
  shared,
  onEmptyChange,
}) => {
  const expr = block.query?.expr ?? '';
  const instant = useInstantQuery(expr, window.to);
  const range = useRangeQuery(expr, window);

  const value = instant.data?.[0]?.value;
  const points = (range.data?.[0]?.points ?? []).map((p) => ({
    timestamp: p.time,
    value: p.value,
  }));

  return (
    <BlockFrame
      id={block.id}
      title={block.title}
      loading={instant.isLoading}
      error={instant.error}
      empty={value === undefined}
      shared={shared}
      onEmptyChange={onEmptyChange}
    >
      <StatTile
        label=""
        value={value === undefined ? '' : formatValue(value, block.unit)}
        sparkline={{
          data: points,
          valueFormatter: (v) => formatValue(v, block.unit),
        }}
        loading={instant.isLoading}
        sx={{ border: 0, p: 0, bgcolor: 'transparent' }}
      />
    </BlockFrame>
  );
};
