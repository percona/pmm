import { FC } from 'react';
import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import { Sparkline } from '@percona/peak-ui';
import { useRangeQuery } from 'hooks/api/useMetrics';
import { Block, TimeWindow, View } from 'types/home.types';
import { formatValue, viewWindow } from '../home.utils';

interface PinSparklineProps {
  view: View;
  window: TimeWindow;
}

const exprOf = (block: Block) =>
  block.type === 'timeseries' ? block.queries?.[0]?.expr : block.query?.expr;

const Trend: FC<{ block: Block; expr: string; window: TimeWindow }> = ({
  block,
  expr,
  window,
}) => {
  const { data } = useRangeQuery(expr, window);
  const points = data?.[0]?.points ?? [];
  const last = points.at(-1);

  return (
    <Box>
      <Box
        sx={{
          display: 'flex',
          justifyContent: 'space-between',
          alignItems: 'baseline',
          gap: 1,
        }}
      >
        <Typography variant="caption" color="text.secondary" noWrap>
          {block.title}
        </Typography>
        {last && (
          <Typography variant="body2">
            {formatValue(last.value, block.unit)}
          </Typography>
        )}
      </Box>
      <Sparkline
        data={points.map((p) => ({ timestamp: p.time, value: p.value }))}
        variant="area"
        height={48}
        ariaLabel={`${block.title} trend`}
        valueFormatter={(v) => formatValue(v, block.unit)}
      />
    </Box>
  );
};

export const PinSparkline: FC<PinSparklineProps> = ({ view, window }) => {
  const block = view.blocks.find(
    (b) => (b.type === 'timeseries' || b.type === 'stat') && exprOf(b)
  );
  const expr = block && exprOf(block);
  if (!block || !expr) {
    return null;
  }
  return <Trend block={block} expr={expr} window={viewWindow(view, window)} />;
};
