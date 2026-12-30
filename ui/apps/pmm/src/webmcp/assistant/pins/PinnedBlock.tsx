import type { FC, ReactNode } from 'react';
import type { Pin } from 'types/assistant.types';
import { BlockCard } from '../blocks/BlockCard';
import type { PinPeriod } from './loadPin';
import { Messages } from './pins.messages';
import { PinState } from './PinState';
import { usePinnedData } from './usePinnedData';

interface PinnedBlockProps extends PinPeriod {
  pin: Pin;
  actions: ReactNode;
}

// A pinned block with the data of the period.
export const PinnedBlock: FC<PinnedBlockProps> = ({
  pin: { title, block },
  actions,
  ...period
}) => {
  const { data, error } = usePinnedData(block, period);

  return (
    <BlockCard
      title={title}
      // Older data would pass for the data of now.
      snapshot={error ? undefined : data?.snapshot}
      note={data?.hasFixedPeriod ? Messages.fixedPeriod : undefined}
      actions={actions}
    >
      <PinState title={title} error={error} height={120} />
    </BlockCard>
  );
};
