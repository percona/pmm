import type { NavItem } from 'types/navigation.types';

// Sorts the entries by the ids' order; entries it lacks go last, as they came.
export const orderItems = (items: NavItem[], order: string[]): NavItem[] => {
  const rank = ({ id }: NavItem) => {
    const index = order.indexOf(id);

    return index === -1 ? order.length : index;
  };

  return [...items].sort((a, b) => rank(a) - rank(b));
};

export const moveItem = <T>(list: T[], from: number, to: number): T[] => {
  const next = [...list];
  const [moved] = next.splice(from, 1);

  next.splice(to, 0, moved);

  return next;
};
