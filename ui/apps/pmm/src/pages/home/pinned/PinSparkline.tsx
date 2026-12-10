import { FC, ReactNode } from 'react';
import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import { Sparkline } from '@percona/peak-ui';
import { useRangeQuery } from 'hooks/api/useMetrics';
import { Block, TimeWindow, View } from 'types/home.types';
import { formatValue, viewWindow } from '../home.utils';

interface PinSparklineProps {
  view: View;
  window: TimeWindow;
  action?: ReactNode;
}

const exprOf = (block: Block) =>
  block.type === 'timeseries' ? block.queries?.[0]?.expr : block.query?.expr;

const Footer: FC<{ caption?: string; action?: ReactNode }> = ({
  caption,
  action,
}) => (
  <Box
    sx={{
      display: 'flex',
      justifyContent: 'space-between',
      alignItems: 'center',
      gap: 1,
    }}
  >
    <Typography variant="caption" color="text.secondary" noWrap>
      {caption}
    </Typography>
    {action}
  </Box>
);

const Trend: FC<{
  block: Block;
  expr: string;
  window: TimeWindow;
  action?: ReactNode;
}> = ({ block, expr, window, action }) => {
  const { data } = useRangeQuery(expr, window);
  const points = data?.[0]?.points ?? [];
  const last = points.at(-1);

  if (!last) {
    return action ? <Footer action={action} /> : null;
  }

  return (
    <Box>
      <Sparkline
        data={points.map((p) => ({ timestamp: p.time, value: p.value }))}
        variant="area"
        height={48}
        ariaLabel={`${block.title} trend`}
        valueFormatter={(v) => formatValue(v, block.unit)}
      />
      <Footer
        caption={`${block.title} · ${formatValue(last.value, block.unit)}`}
        action={action}
      />
    </Box>
  );
};

export const PinSparkline: FC<PinSparklineProps> = ({
  view,
  window,
  action,
}) => {
  const block = view.blocks.find(
    (b) => (b.type === 'timeseries' || b.type === 'stat') && exprOf(b)
  );
  const expr = block && exprOf(block);
  if (!block || !expr) {
    return action ? <Footer action={action} /> : null;
  }
  return (
    <Trend
      block={block}
      expr={expr}
      window={viewWindow(view, window)}
      action={action}
    />
  );
};
