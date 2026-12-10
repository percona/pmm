import { FC } from 'react';
import Box from '@mui/material/Box';
import { Block, TimeWindow, View } from 'types/home.types';
import { viewWindow } from '../home.utils';
import { BarsBlock } from './blocks/BarsBlock';
import { BlockProps } from './blocks/blocks.types';
import { ProblemsBlock } from './blocks/ProblemsBlock';
import { QueryBlock } from './blocks/QueryBlock';
import { StatBlock } from './blocks/StatBlock';
import { TextBlock } from './blocks/TextBlock';
import { TimeseriesBlock } from './blocks/TimeseriesBlock';
import { TopQueriesBlock } from './blocks/TopQueriesBlock';

interface ViewRendererProps {
  view: View;
  window: TimeWindow;
  shared?: boolean;
  onEmptyChange?: (blockId: string, empty: boolean) => void;
}

const renderBlock = (block: Block, props: BlockProps, lead: boolean) => {
  switch (block.type) {
    case 'text':
      return <TextBlock text={block.text ?? ''} lead={lead} />;
    case 'timeseries':
      return <TimeseriesBlock {...props} />;
    case 'stat':
      return <StatBlock {...props} />;
    case 'bars':
      return <BarsBlock {...props} />;
    case 'top_queries':
      return <TopQueriesBlock {...props} />;
    case 'query':
      return <QueryBlock {...props} />;
    case 'problems':
      return <ProblemsBlock {...props} />;
    default:
      return null;
  }
};

export const ViewRenderer: FC<ViewRendererProps> = ({
  view,
  window,
  shared,
  onEmptyChange,
}) => {
  const effective = shared ? window : viewWindow(view, window);
  const leadId = view.blocks.find((b) => b.type === 'text')?.id;

  return (
    <Box>
      <Box
        sx={{
          display: 'grid',
          gridTemplateColumns: 'repeat(12, 1fr)',
          gap: 2,
        }}
      >
        {view.blocks.map((block) => {
          const columns = block.width === 'half' ? 6 : 12;
          return (
            <Box
              key={block.id}
              data-testid={`block-${block.id}`}
              data-columns={columns}
              sx={{ gridColumn: { xs: 'span 12', md: `span ${columns}` } }}
            >
              {renderBlock(
                block,
                { block, window: effective, shared, onEmptyChange },
                block.id === leadId
              )}
            </Box>
          );
        })}
      </Box>
    </Box>
  );
};
