import { FC } from 'react';
import { BarList } from '@percona/peak-ui';
import { useInstantQuery } from 'hooks/api/useMetrics';
import { formatValue } from '../../home.utils';
import { BlockFrame } from './BlockFrame';
import { BlockProps } from './blocks.types';

export const BarsBlock: FC<BlockProps> = ({
  block,
  window,
  shared,
  onEmptyChange,
}) => {
  const { data, isLoading, error } = useInstantQuery(
    block.query?.expr ?? '',
    window.to
  );
  const items = (data ?? [])
    .map((s) => ({
      label: s.labels[block.labelName ?? ''] ?? '',
      value: s.value,
    }))
    .sort((a, b) => b.value - a.value)
    .slice(0, block.limit || 10);

  return (
    <BlockFrame
      id={block.id}
      title={block.title}
      loading={isLoading}
      error={error}
      empty={items.length === 0}
      shared={shared}
      onEmptyChange={onEmptyChange}
    >
      <BarList
        items={items}
        valueFormatter={(v) => formatValue(v, block.unit)}
      />
    </BlockFrame>
  );
};
