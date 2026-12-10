import type { ListItemProps } from '@mui/material/ListItem';
import type { ReactNode } from 'react';
import type { NavItem } from 'types/navigation.types';

export interface NavItemProps {
  item: NavItem;
  level?: number;
  drawerOpen: boolean;
  activeItem?: NavItem;
  onClick?: () => void;
  // Listed in a rail group's panel, so drawn as a menu row.
  inFlyout?: boolean;
  // Shown at the end of a section heading or an entry while the drawer is open.
  trailingControl?: ReactNode;
  // Keeps the entry in view but stops it from being a link.
  disableLink?: boolean;
  // Passed on to an entry's row, such as what makes it sortable.
  rowProps?: ListItemProps;
}
