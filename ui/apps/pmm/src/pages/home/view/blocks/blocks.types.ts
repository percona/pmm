import { Block, TimeWindow } from 'types/home.types';

export interface BlockProps {
  block: Block;
  window: TimeWindow;
  shared?: boolean;
  onEmptyChange?: (blockId: string, empty: boolean) => void;
  onAsk?: (prompt: string) => void;
}
