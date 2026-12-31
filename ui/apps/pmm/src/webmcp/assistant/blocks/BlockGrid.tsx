import Box from '@mui/material/Box';
import type { FC, PropsWithChildren, Ref } from 'react';

interface BlockGridProps extends PropsWithChildren {
  label: string;
  // For the focus, once a card that had it is gone.
  ref?: Ref<HTMLUListElement>;
}

// A list of cards, as many next to each other as the page has room for.
export const BlockGrid: FC<BlockGridProps> = ({ label, ref, children }) => (
  <Box
    component="ul"
    ref={ref}
    tabIndex={ref ? -1 : undefined}
    aria-label={label}
    sx={{
      display: 'grid',
      gridTemplateColumns: 'repeat(auto-fill, minmax(min(100%, 340px), 1fr))',
      alignItems: 'start',
      gap: 2,
      m: 0,
      p: 0,
      listStyle: 'none',
      outline: 'none',
      // A grid can't break between pages in every browser.
      '@media print': { display: 'block', '& > li': { mb: 2 } },
    }}
  >
    {children}
  </Box>
);
