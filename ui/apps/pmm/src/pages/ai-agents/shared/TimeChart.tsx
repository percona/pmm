import Box from '@mui/material/Box';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { alpha, useTheme } from '@mui/material/styles';
import { format } from 'date-fns';
import { type FC, type MouseEvent, useEffect, useRef, useState } from 'react';

export interface ChartRow {
  key: string;
  label: string;
  kind: 'area' | 'bar';
  color: string;
  values: number[];
  format: (v: number) => string;
  /** Drawn over the bars from the baseline, for a part of the whole such as runs with errors. */
  part?: { label: string; color: string; values: number[] };
}

const LEFT = 52;
const RIGHT = 12;
const ROW_HEIGHT = 92;
const ROW_GAP = 36;
const AXIS = 22;

const niceMax = (v: number) => {
  if (v <= 0) {
    return 1;
  }
  const p = 10 ** Math.floor(Math.log10(v));
  const n = v / p;
  return (n <= 1 ? 1 : n <= 2 ? 2 : n <= 5 ? 5 : 10) * p;
};

const useWidth = () => {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(800);

  useEffect(() => {
    const el = ref.current;
    if (!el || typeof ResizeObserver === 'undefined') {
      return;
    }
    const observer = new ResizeObserver(([entry]) =>
      setWidth(Math.max(240, entry.contentRect.width))
    );
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  return { ref, width };
};

/** Small multiples over one time axis: each measure gets its own scale, never a second y-axis. */
export const TimeChart: FC<{
  times: number[];
  /** Bucket length, which picks the axis labels: hours or days. */
  bucketMs: number;
  rows: ChartRow[];
  testId?: string;
}> = ({ times, bucketMs, rows, testId }) => {
  const theme = useTheme();
  const { ref, width } = useWidth();
  const [hover, setHover] = useState<number | null>(null);
  const n = times.length;
  const plotW = width - LEFT - RIGHT;
  const band = n ? plotW / n : plotW;
  const x = (i: number) => LEFT + band * (i + 0.5);
  const height = rows.length * (ROW_HEIGHT + ROW_GAP) + AXIS;
  const daily = bucketMs >= 24 * 3_600_000;
  const tickEvery = Math.max(
    1,
    Math.ceil(n / Math.max(2, Math.floor(plotW / 90)))
  );
  const grid = alpha(theme.palette.text.primary, 0.1);
  const axisText = theme.palette.text.secondary;

  const onMove = (e: MouseEvent<SVGRectElement>) => {
    const box = e.currentTarget.getBoundingClientRect();
    const i = Math.floor((e.clientX - box.left) / band);
    setHover(i >= 0 && i < n ? i : null);
  };

  return (
    <Box
      ref={ref}
      sx={{ position: 'relative', width: '100%' }}
      data-testid={testId}
    >
      <svg
        width={width}
        height={height}
        role="img"
        aria-label={rows.map((r) => r.label).join(' and ')}
        style={{ display: 'block' }}
      >
        {rows.map((row, r) => {
          const top = r * (ROW_HEIGHT + ROW_GAP) + 26;
          const max = niceMax(Math.max(0, ...row.values));
          const y = (v: number) => top + ROW_HEIGHT - (v / max) * ROW_HEIGHT;
          const barW = Math.min(18, Math.max(2, band * 0.66));
          const line = row.values.map((v, i) => `${x(i)},${y(v)}`).join(' ');

          return (
            <g key={row.key}>
              <text
                x={0}
                y={top - 14}
                fontSize={12}
                fontWeight={600}
                fill={theme.palette.text.primary}
              >
                {row.label}
              </text>
              {row.part && (
                <g>
                  {[
                    { label: row.label, color: row.color },
                    { label: row.part.label, color: row.part.color },
                  ].map((l, k) => (
                    <g
                      key={l.label}
                      transform={`translate(${width - RIGHT - (k === 0 ? 150 : 80)}, ${top - 23})`}
                    >
                      <rect width={10} height={10} rx={2} fill={l.color} />
                      <text x={14} y={9} fontSize={11} fill={axisText}>
                        {l.label}
                      </text>
                    </g>
                  ))}
                </g>
              )}
              {[0, 0.5, 1].map((f) => (
                <g key={f}>
                  <line
                    x1={LEFT}
                    x2={width - RIGHT}
                    y1={y(max * f)}
                    y2={y(max * f)}
                    stroke={grid}
                    strokeDasharray={f ? '2 3' : undefined}
                  />
                  <text
                    x={LEFT - 8}
                    y={y(max * f) + 4}
                    fontSize={11}
                    textAnchor="end"
                    fill={axisText}
                    style={{ fontVariantNumeric: 'tabular-nums' }}
                  >
                    {row.format(max * f)}
                  </text>
                </g>
              ))}
              {row.kind === 'area' && n > 0 && (
                <>
                  <polygon
                    points={`${x(0)},${y(0)} ${line} ${x(n - 1)},${y(0)}`}
                    fill={alpha(row.color, 0.14)}
                  />
                  <polyline
                    points={line}
                    fill="none"
                    stroke={row.color}
                    strokeWidth={2}
                    strokeLinejoin="round"
                  />
                </>
              )}
              {row.kind === 'bar' &&
                row.values.map((v, i) => {
                  const h = ROW_HEIGHT - (y(v) - top);
                  const part = row.part?.values[i] ?? 0;
                  const ph = ROW_HEIGHT - (y(part) - top);
                  return (
                    <g
                      key={i}
                      opacity={hover === null || hover === i ? 1 : 0.55}
                    >
                      {h > 0 && (
                        <rect
                          x={x(i) - barW / 2}
                          y={y(v)}
                          width={barW}
                          height={h}
                          rx={Math.min(2, barW / 2)}
                          fill={row.color}
                        />
                      )}
                      {row.part && ph > 0 && (
                        <rect
                          x={x(i) - barW / 2}
                          y={y(part)}
                          width={barW}
                          height={ph}
                          rx={Math.min(2, barW / 2)}
                          fill={row.part.color}
                        />
                      )}
                    </g>
                  );
                })}
              {row.kind === 'area' && hover !== null && (
                <circle
                  cx={x(hover)}
                  cy={y(row.values[hover] ?? 0)}
                  r={4}
                  fill={row.color}
                  stroke={theme.palette.background.paper}
                  strokeWidth={2}
                />
              )}
            </g>
          );
        })}
        {times.map((t, i) =>
          i % tickEvery === 0 ? (
            <text
              key={t}
              x={x(i)}
              y={height - 6}
              fontSize={11}
              textAnchor="middle"
              fill={axisText}
            >
              {format(new Date(t), daily ? 'MMM d' : 'HH:mm')}
            </text>
          ) : null
        )}
        {hover !== null && (
          <line
            x1={x(hover)}
            x2={x(hover)}
            y1={12}
            y2={height - AXIS}
            stroke={alpha(theme.palette.text.primary, 0.35)}
          />
        )}
        <rect
          x={LEFT}
          y={0}
          width={Math.max(0, plotW)}
          height={height - AXIS}
          fill="transparent"
          onMouseMove={onMove}
          onMouseLeave={() => setHover(null)}
        />
      </svg>
      {hover !== null && (
        <Box
          sx={{
            position: 'absolute',
            top: 8,
            left: Math.min(x(hover) + 12, width - 190),
            minWidth: 170,
            pointerEvents: 'none',
            px: 1.5,
            py: 1,
            borderRadius: 1.5,
            bgcolor: 'background.paper',
            border: 1,
            borderColor: 'divider',
            boxShadow: 3,
          }}
          data-testid={testId ? `${testId}-tooltip` : undefined}
        >
          <Typography
            variant="caption"
            sx={{ color: 'text.secondary', display: 'block', mb: 0.5 }}
          >
            {format(
              new Date(times[hover]),
              daily ? 'EEE, MMM d' : 'MMM d, HH:mm'
            )}
          </Typography>
          {rows
            .flatMap((row) => [
              {
                label: row.label,
                color: row.color,
                value: row.format(row.values[hover] ?? 0),
              },
              ...(row.part
                ? [
                    {
                      label: row.part.label,
                      color: row.part.color,
                      value: row.format(row.part.values[hover] ?? 0),
                    },
                  ]
                : []),
            ])
            .map((item) => (
              <Stack
                key={item.label}
                direction="row"
                sx={{
                  gap: 1,
                  alignItems: 'center',
                  justifyContent: 'space-between',
                }}
              >
                <Stack direction="row" sx={{ gap: 0.75, alignItems: 'center' }}>
                  <Box
                    sx={{
                      width: 8,
                      height: 8,
                      borderRadius: 0.5,
                      bgcolor: item.color,
                    }}
                  />
                  <Typography variant="body2">{item.label}</Typography>
                </Stack>
                <Typography
                  variant="body2"
                  sx={{ fontWeight: 600, fontVariantNumeric: 'tabular-nums' }}
                >
                  {item.value}
                </Typography>
              </Stack>
            ))}
        </Box>
      )}
    </Box>
  );
};
