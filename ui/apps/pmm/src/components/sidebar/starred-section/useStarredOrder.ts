import { useState } from 'react';
import type { NavItem } from 'types/navigation.types';
import { moveItem, orderItems } from './StarredSection.utils';

const idsOf = (items: NavItem[]) => items.map(({ id }) => id);

// The order the user puts the entries in, kept while the page is open. A newly
// starred dashboard goes last, and an unstarred one leaves the order.
export const useStarredOrder = (items: NavItem[]) => {
  const [order, setOrder] = useState(() => idsOf(items));
  const [prevItems, setPrevItems] = useState(items);
  const ordered = orderItems(items, order);

  if (items !== prevItems) {
    setPrevItems(items);
    setOrder(idsOf(ordered));
  }

  const move = (from: number, to: number) =>
    setOrder(idsOf(moveItem(ordered, from, to)));

  return [ordered, move] as const;
};
