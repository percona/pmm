import { useSortable } from '@dnd-kit/sortable';
import { CSS } from '@dnd-kit/utilities';
import { useTheme } from '@mui/material/styles';
import type { FC, ReactNode } from 'react';
import SidebarNavItem from '../nav-item/SidebarNavItem';
import type { NavItemProps } from '../nav-item/SidebarNavItem.types';
import { getStyles } from './StarredSection.styles';

interface Props extends Omit<NavItemProps, 'trailingControl'> {
  sortable: boolean;
  // The ref goes on the row's handle: the keyboard picks the row up only from
  // there, while the pointer drags it from anywhere.
  renderControls: (
    handleRef: (element: HTMLElement | null) => void
  ) => ReactNode;
}

const SortableNavItem: FC<Props> = ({ sortable, renderControls, ...props }) => {
  const theme = useTheme();
  const styles = getStyles(theme);
  const {
    setNodeRef,
    setActivatorNodeRef,
    listeners,
    transform,
    transition,
    isDragging,
  } = useSortable({
    id: props.item.id,
    disabled: !sortable,
    transition: {
      duration: theme.transitions.duration.shorter,
      easing: theme.transitions.easing.easeInOut,
    },
  });

  return (
    <SidebarNavItem
      {...props}
      trailingControl={renderControls(setActivatorNodeRef)}
      rowProps={{
        ...listeners,
        ref: setNodeRef,
        style: { transform: CSS.Translate.toString(transform), transition },
        sx: isDragging ? styles.dragging : undefined,
      }}
    />
  );
};

export default SortableNavItem;
