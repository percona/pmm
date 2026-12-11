import { useSortable } from '@dnd-kit/sortable';
import { CSS } from '@dnd-kit/utilities';
import { useTheme } from '@mui/material/styles';
import type { FC } from 'react';
import SidebarNavItem from '../nav-item/SidebarNavItem';
import type { NavItemProps } from '../nav-item/SidebarNavItem.types';
import { getStyles } from './StarredSection.styles';

interface Props extends NavItemProps {
  sortable: boolean;
}

const SortableNavItem: FC<Props> = ({ sortable, ...props }) => {
  const theme = useTheme();
  const styles = getStyles(theme);
  const { setNodeRef, listeners, transform, transition, isDragging } =
    useSortable({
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
