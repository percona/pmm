import { useState } from 'react';
import type { NavItem } from 'types/navigation.types';
import { moveItem } from './StarredSection.utils';

// The entries in the order they come in. A move shows at once and is handed on
// to be saved; the order that comes back in then replaces it.
export const useStarredOrder = (
  items: NavItem[],
  onReorder: (ids: string[]) => void
) => {
  const [ordered, setOrdered] = useState(items);
  const [prevItems, setPrevItems] = useState(items);

  if (items !== prevItems) {
    setPrevItems(items);
    setOrdered(items);
  }

  const move = (from: number, to: number) => {
    const next = moveItem(ordered, from, to);

    setOrdered(next);
    onReorder(next.map(({ id }) => id));
  };

  return [ordered, move] as const;
};
