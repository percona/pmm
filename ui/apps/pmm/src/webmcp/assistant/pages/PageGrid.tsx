import Box from '@mui/material/Box';
import type { FC, ReactNode, Ref } from 'react';
import { ItemBoundary } from '../ItemBoundary';
import type { PageContent } from './pageContent';
import type { PageItem } from './pageEdits';
import { PageItemCard } from './PageItemCard';
import { Messages } from './pages.messages';

interface PageGridProps {
  content: PageContent;
  // The end of the period in RFC 3339; now by default.
  until?: string;
  renderActions?: (item: PageItem) => ReactNode;
  // For the focus, once a card that had it is gone.
  ref?: Ref<HTMLUListElement>;
}

// The texts and blocks of a page. Two halves go next to each other when the page is wide enough for both.
export const PageGrid: FC<PageGridProps> = ({
  content: { range, blocks },
  until,
  renderActions,
  ref,
}) => (
  // Paper has room for one card in a row. A grid and a size container can't break between pages in every browser.
  <Box
    sx={{
      containerType: 'inline-size',
      '@media print': {
        containerType: 'normal',
        '& > ul': { display: 'block' },
        '& > ul > li': { mb: 2 },
      },
    }}
  >
    <Box
      component="ul"
      ref={ref}
      tabIndex={ref ? -1 : undefined}
      aria-label={Messages.blocks}
      sx={{
        display: 'grid',
        gridTemplateColumns: 'repeat(12, minmax(0, 1fr))',
        gap: 2,
        m: 0,
        p: 0,
        listStyle: 'none',
        outline: 'none',
      }}
    >
      {blocks.map((item) => (
        <Box
          component="li"
          key={item.id}
          sx={{
            gridColumn: 'span 12',
            '& > *': { height: '100%' },
            ...(item.width === 'half' && {
              '@container (min-width: 720px)': { gridColumn: 'span 6' },
            }),
          }}
        >
          <ItemBoundary>
            <PageItemCard
              item={item}
              range={range}
              until={until}
              // Nothing in place of the pin button of a block.
              actions={renderActions?.(item) ?? <></>}
            />
          </ItemBoundary>
        </Box>
      ))}
    </Box>
  </Box>
);
