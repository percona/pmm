import { DRAWER_WIDTH } from '../drawer/Drawer.constants';

export const styles = {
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
} as const;
