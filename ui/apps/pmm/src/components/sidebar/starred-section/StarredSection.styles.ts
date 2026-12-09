import { listItemButtonClasses } from '@mui/material/ListItemButton';
import type { Theme } from '@mui/material/styles';
import { DRAWER_WIDTH } from '../drawer/Drawer.constants';

export const getStyles = (theme: Theme) => {
  const quick = { duration: theme.transitions.duration.shorter };

  return {
    // The edit button shows at half strength while the section is hovered or
    // holds keyboard focus, in full when it is itself, and always at half on
    // screens that can't hover.
    root: {
      '& [data-reveal]': {
        opacity: 0,
        transition: theme.transitions.create('opacity', quick),
      },
      '&:hover [data-reveal], &:has(:focus-visible) [data-reveal]': {
        opacity: 0.5,
      },
      '@media (hover: none)': {
        '& [data-reveal]': {
          opacity: 0.5,
        },
      },
      '& [data-reveal]:hover, & [data-reveal]:focus-visible': {
        opacity: 1,
      },
    },
    reordering: {
      userSelect: 'none',

      // Room for the handle beside the remove button.
      [`& [data-item-id] .${listItemButtonClasses.root}`]: {
        pr: 8.5,
      },

      '& [data-item-id]': {
        cursor: 'grab',
        touchAction: 'none',
        transition: theme.transitions.create(
          ['transform', 'box-shadow'],
          quick
        ),
      },

      // The dragged row follows the pointer and lifts above the others.
      '& [data-dragging]': {
        position: 'relative',
        zIndex: 1,
        cursor: 'grabbing',
        transition: 'none',

        [`.${listItemButtonClasses.root}`]: {
          backgroundColor: theme.palette.background.paper,
          boxShadow: theme.shadows[4],
        },
      },
    },
    // Icon buttons are 40px wide and the handle's icon is narrow, so the
    // buttons overlap to keep the icons close, short of covering the handle's.
    rowControls: {
      display: 'flex',

      '& > :not(:first-child)': {
        ml: -2,
      },
    },
    // Keeps the open drawer's width, so the drawer covers and reveals the note
    // instead of rewrapping it.
    empty: {
      boxSizing: 'border-box',
      width: DRAWER_WIDTH,
      px: 2,
      py: 0.5,
    },
    emptyNote: {
      display: 'flex',
      alignItems: 'center',
      gap: 1,
      // The dashed line's 2px, then 8px.
      p: '10px',
    },
    emptyText: {
      minWidth: 0,
      textWrap: 'pretty',
    },
    // The dashed line's colour.
    emptyStar: {
      flexShrink: 0,
      color: 'divider',
    },
  };
};
