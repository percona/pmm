import type { FC } from 'react';
import { Box, Tooltip, useTheme } from '@mui/material';
import type { NodeCapacity } from 'api/kubernetes';
import { Messages } from './NodeCapacity.messages';
import { DISK_FULL, HOT, percent, pointRadius } from './NodeCapacity.utils';

const W = 960;
const H = 520;
const M = { top: 16, right: 20, bottom: 52, left: 64 };
const TICKS = [0, 0.25, 0.5, 0.75, 1];

interface Props {
  nodes: NodeCapacity[];
  colors: Record<string, string>;
  maxPods: number;
  onSelect: (node: NodeCapacity) => void;
}

const x = (v: number) =>
  M.left + Math.min(1, Math.max(0, v)) * (W - M.left - M.right);
const y = (v: number) =>
  H - M.bottom - Math.min(1, Math.max(0, v)) * (H - M.top - M.bottom);

export const NodeScatter: FC<Props> = ({
  nodes,
  colors,
  maxPods,
  onSelect,
}) => {
  const theme = useTheme();
  const muted = theme.palette.text.secondary;
  const grid = theme.palette.divider;
  const alarm = theme.palette.error.main;
  const label = {
    fill: muted,
    fontSize: 13,
    fontFamily: theme.typography.fontFamily,
  };

  return (
    <Box
      component="svg"
      viewBox={`0 0 ${W} ${H}`}
      role="img"
      aria-label={`${Messages.cpu} and ${Messages.memory}`}
      sx={{ width: '100%', height: 'auto', display: 'block' }}
    >
      <rect
        x={x(HOT)}
        y={y(1)}
        width={x(1) - x(HOT)}
        height={y(HOT) - y(1)}
        fill={alarm}
        opacity={0.1}
      />
      <text x={x(HOT) + 8} y={y(1) + 18} style={{ ...label, fill: alarm }}>
        {Messages.hotZone}
      </text>
      {TICKS.map((t) => (
        <g key={t}>
          <line x1={x(t)} x2={x(t)} y1={y(0)} y2={y(1)} stroke={grid} />
          <line x1={x(0)} x2={x(1)} y1={y(t)} y2={y(t)} stroke={grid} />
          <text
            x={x(t)}
            y={H - M.bottom + 20}
            textAnchor="middle"
            style={label}
          >
            {percent(t)}
          </text>
          <text x={M.left - 10} y={y(t) + 4} textAnchor="end" style={label}>
            {percent(t)}
          </text>
        </g>
      ))}
      <text x={x(0.5)} y={H - 10} textAnchor="middle" style={label}>
        {Messages.cpu}
      </text>
      <text
        transform={`translate(18 ${y(0.5)}) rotate(-90)`}
        textAnchor="middle"
        style={label}
      >
        {Messages.memory}
      </text>
      {nodes.map((n) => {
        const r = pointRadius(n.pods, maxPods);
        const cx = x(n.cpu);
        const cy = y(n.memory);
        return (
          <Tooltip
            key={`${n.cluster}/${n.node}`}
            arrow
            title={
              <>
                <b>{n.node}</b>
                <br />
                {n.cluster}
                <br />
                CPU {percent(n.cpu)} · memory {percent(n.memory)} · root disk{' '}
                {percent(n.disk)}
                <br />
                {n.pods} running pods, {n.failingPods} failing
              </>
            }
          >
            <g
              data-testid="node-dot"
              role="link"
              tabIndex={0}
              style={{ cursor: 'pointer' }}
              onClick={() => onSelect(n)}
              onKeyDown={(e) => e.key === 'Enter' && onSelect(n)}
            >
              {n.disk > DISK_FULL && (
                <circle
                  cx={cx}
                  cy={cy}
                  r={r + 5}
                  fill="none"
                  stroke={alarm}
                  strokeWidth={2}
                  strokeDasharray="4 3"
                />
              )}
              <circle
                cx={cx}
                cy={cy}
                r={r}
                fill={colors[n.cluster]}
                fillOpacity={0.75}
                stroke={n.failingPods > 0 ? alarm : colors[n.cluster]}
                strokeWidth={n.failingPods > 0 ? 3 : 1}
              />
            </g>
          </Tooltip>
        );
      })}
    </Box>
  );
};
