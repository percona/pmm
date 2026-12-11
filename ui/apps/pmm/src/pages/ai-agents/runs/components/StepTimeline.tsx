import ChevronRight from '@mui/icons-material/ChevronRight';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import FormControlLabel from '@mui/material/FormControlLabel';
import Stack from '@mui/material/Stack';
import Switch from '@mui/material/Switch';
import ToggleButton from '@mui/material/ToggleButton';
import ToggleButtonGroup from '@mui/material/ToggleButtonGroup';
import Typography from '@mui/material/Typography';
import { alpha, useTheme } from '@mui/material/styles';
import {
  type FC,
  type KeyboardEvent,
  type ReactNode,
  useMemo,
  useState,
} from 'react';
import type { RunDetail, RunStep } from 'types/agentRuns.types';
import { Messages } from '../AgentRuns.messages';
import {
  flattenSteps,
  formatCost,
  formatDuration,
  formatTokens,
} from '../runs.utils';
import { hue, Pill, stepColor, StepIcon } from '../runs.styles';

export type StepFilter = 'all' | 'model' | 'tools' | 'problems';

const MODEL_KINDS = ['llm', 'embedding'];
const NOT_TOOLS = [...MODEL_KINDS, 'wait', 'outcome', 'span'];

const matches = (step: RunStep, filter: StepFilter) =>
  filter === 'all' ||
  (filter === 'model' && MODEL_KINDS.includes(step.kind)) ||
  (filter === 'tools' && !NOT_TOOLS.includes(step.kind)) ||
  (filter === 'problems' &&
    (!!step.error || !!step.flag || step.kind === 'wait'));

// MCP session housekeeping; tools/call is the agent's actual work and always stays.
const PROTOCOL_METHODS =
  /^(initialize|notifications\/|ping$|tools\/list|resources\/|prompts\/|logging\/|completion\/)/;

export const isProtocolStep = (step: RunStep): boolean => {
  const method =
    step.attrs['mcp.method.name'] ||
    /^MCP send (\S+)/.exec(step.label)?.[1] ||
    '';
  return PROTOCOL_METHODS.test(method);
};

interface Row {
  step: RunStep;
  depth: number;
  index: number;
}

const visibleRows = (
  steps: RunStep[],
  collapsed: Set<string>,
  filter: StepFilter,
  showProtocol: boolean
): Row[] => {
  const rows: Row[] = [];
  const counted = (s: RunStep) => showProtocol || !isProtocolStep(s);
  const numbers = new Map(
    flattenSteps(steps)
      .filter(counted)
      .map((s, i) => [s.id, i + 1])
  );
  const keep = (s: RunStep): boolean =>
    counted(s) && (matches(s, filter) || s.children.some(keep));
  const walk = (list: RunStep[], depth: number) => {
    for (const step of list) {
      if (!keep(step)) {
        continue;
      }

      rows.push({ step, depth, index: numbers.get(step.id) ?? 0 });

      if (!collapsed.has(step.id)) {
        walk(step.children, depth + 1);
      }
    }
  };

  walk(steps, 0);
  return rows;
};

const NICE_STEPS_MS = [
  1, 2, 5, 10, 20, 50, 100, 200, 500, 1000, 2000, 5000, 10_000, 15_000, 30_000,
  60_000, 120_000, 300_000, 600_000, 900_000, 1_800_000, 3_600_000, 7_200_000,
];

export const axisTicks = (totalMs: number, max = 5): number[] => {
  const step =
    NICE_STEPS_MS.find((s) => totalMs / s <= max) ??
    NICE_STEPS_MS[NICE_STEPS_MS.length - 1];
  const ticks: number[] = [];

  for (let t = step; t < totalMs * 0.97; t += step) {
    ticks.push(t);
  }

  return ticks;
};

const tickLabel = (ms: number) => (ms < 1000 ? `${ms} ms` : formatDuration(ms));

// With the side panel open the steps keep their labels readable and the time axis gives way.
const gridFor = (compact: boolean) =>
  compact
    ? '24px minmax(0, 1fr) minmax(96px, 24%) 52px 60px'
    : '30px minmax(0, 1fr) minmax(150px, 34%) 64px 64px';

export const StepTimeline: FC<{
  run: RunDetail;
  selectedId: string | null;
  onSelect: (step: RunStep) => void;
}> = ({ run, selectedId, onSelect }) => {
  const theme = useTheme();
  const grid = gridFor(selectedId !== null);
  const [filter, setFilter] = useState<StepFilter>('all');
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [showProtocol, setShowProtocol] = useState(false);
  const protocolSteps = useMemo(
    () => flattenSteps(run.steps).filter(isProtocolStep).length,
    [run.steps]
  );
  const rows = useMemo(
    () => visibleRows(run.steps, collapsed, filter, showProtocol),
    [run.steps, collapsed, filter, showProtocol]
  );
  const groups = useMemo(
    () => flattenSteps(run.steps).filter((s) => s.children.length),
    [run.steps]
  );
  const totalUs = Math.max(1, run.endUs - run.startUs);
  const ticks = axisTicks(totalUs / 1000, selectedId === null ? 5 : 2);
  const total =
    flattenSteps(run.steps).length - (showProtocol ? 0 : protocolSteps);

  const toggle = (id: string) => {
    const next = new Set(collapsed);

    if (next.has(id)) {
      next.delete(id);
    } else {
      next.add(id);
    }

    setCollapsed(next);
  };

  const gridLines = (
    <>
      {ticks.map((t) => (
        <Box
          key={t}
          sx={{
            position: 'absolute',
            top: 0,
            bottom: 0,
            left: `${(t * 1000 * 100) / totalUs}%`,
            borderLeft: `1px dashed ${alpha(theme.palette.text.primary, 0.08)}`,
          }}
        />
      ))}
    </>
  );

  return (
    <Box
      sx={{
        borderRadius: 2,
        border: 1,
        borderColor: 'divider',
        bgcolor: 'background.paper',
        minWidth: 0,
      }}
      data-testid="run-steps"
    >
      <Stack
        direction="row"
        sx={{
          px: 2,
          py: 1.5,
          gap: 1.5,
          alignItems: 'center',
          flexWrap: 'wrap',
          borderBottom: 1,
          borderColor: 'divider',
        }}
      >
        <Typography sx={{ fontWeight: 600 }}>{Messages.run.steps}</Typography>
        <Typography variant="body2" sx={{ color: 'text.secondary' }}>
          {Messages.run.stepCount(total)}
        </Typography>
        <Box sx={{ flex: 1 }} />
        {protocolSteps > 0 && (
          <FormControlLabel
            control={
              <Switch
                size="small"
                checked={showProtocol}
                onChange={(e) => setShowProtocol(e.target.checked)}
                slotProps={{
                  input: { 'data-testid': 'steps-protocol' } as object,
                }}
              />
            }
            label={
              <Typography variant="body2">
                {Messages.run.showProtocol(protocolSteps)}
              </Typography>
            }
            sx={{ mr: 0 }}
          />
        )}
        <ToggleButtonGroup
          size="small"
          exclusive
          value={filter}
          onChange={(_, value: StepFilter | null) => value && setFilter(value)}
          sx={{
            '& .MuiToggleButton-root': {
              textTransform: 'none',
              py: 0.25,
              px: 1.25,
              fontSize: 14,
            },
          }}
        >
          {(Object.keys(Messages.run.filters) as StepFilter[]).map((key) => (
            <ToggleButton
              key={key}
              value={key}
              data-testid={`steps-filter-${key}`}
            >
              {Messages.run.filters[key]}
            </ToggleButton>
          ))}
        </ToggleButtonGroup>
        {groups.length > 0 && (
          <Button
            size="small"
            onClick={() =>
              setCollapsed(
                collapsed.size ? new Set() : new Set(groups.map((g) => g.id))
              )
            }
            sx={{ textTransform: 'none' }}
          >
            {collapsed.size ? Messages.run.expandAll : Messages.run.collapseAll}
          </Button>
        )}
      </Stack>

      <Box
        sx={{
          display: 'grid',
          gridTemplateColumns: grid,
          gap: 1.5,
          px: 2,
          py: 1,
          alignItems: 'end',
          color: 'text.secondary',
          fontSize: 13,
          borderBottom: 1,
          borderColor: 'divider',
        }}
      >
        <span />
        <span>{Messages.run.columns.step}</span>
        <Box sx={{ position: 'relative', height: 16 }}>
          <span>0</span>
          {ticks.map((t) => (
            <Box
              key={t}
              component="span"
              sx={{
                position: 'absolute',
                left: `${(t * 1000 * 100) / totalUs}%`,
                transform: 'translateX(-50%)',
                whiteSpace: 'nowrap',
                fontVariantNumeric: 'tabular-nums',
              }}
            >
              {tickLabel(t)}
            </Box>
          ))}
        </Box>
        <Box sx={{ textAlign: 'right' }}>{Messages.run.columns.tokens}</Box>
        <Box sx={{ textAlign: 'right' }}>{Messages.run.columns.time}</Box>
      </Box>

      {!rows.length && (
        <Typography sx={{ p: 4, textAlign: 'center', color: 'text.secondary' }}>
          {Messages.run.noSteps}
        </Typography>
      )}

      {rows.map(({ step, depth, index }) => (
        <StepRow
          key={step.id}
          step={step}
          depth={depth}
          index={index}
          run={run}
          totalUs={totalUs}
          selected={step.id === selectedId}
          collapsed={collapsed.has(step.id)}
          onToggle={() => toggle(step.id)}
          onSelect={() => onSelect(step)}
          gridLines={gridLines}
          grid={grid}
        />
      ))}
    </Box>
  );
};

const StepRow: FC<{
  step: RunStep;
  depth: number;
  index: number;
  run: RunDetail;
  totalUs: number;
  selected: boolean;
  collapsed: boolean;
  onToggle: () => void;
  onSelect: () => void;
  gridLines: ReactNode;
  grid: string;
}> = ({
  step,
  depth,
  index,
  run,
  totalUs,
  selected,
  collapsed,
  onToggle,
  onSelect,
  gridLines,
  grid,
}) => {
  const theme = useTheme();
  const color = stepColor(theme, step);
  const errorColor = hue(theme, 'error');
  const waitColor = hue(theme, 'wait');
  const durationUs = Math.max(0, step.endUs - step.startUs);
  const left = ((step.startUs - run.startUs) * 100) / totalUs;
  const width = (durationUs * 100) / totalUs;
  const waitShare = durationUs
    ? Math.min(1, (step.waitedMs * 1000) / durationUs)
    : 0;
  const tokens = step.inputTokens + step.outputTokens;
  const group = step.children.length > 0;
  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      onSelect();
    }
  };

  return (
    <Box
      role="button"
      tabIndex={0}
      aria-pressed={selected}
      onClick={onSelect}
      onKeyDown={onKey}
      data-testid={`step-${step.id}`}
      sx={{
        display: 'grid',
        gridTemplateColumns: grid,
        gap: 1.5,
        px: 2,
        alignItems: 'center',
        minHeight: 48,
        cursor: 'pointer',
        borderBottom: 1,
        borderColor: 'divider',
        bgcolor: selected
          ? alpha(theme.palette.primary.main, 0.14)
          : step.error
            ? alpha(errorColor, 0.07)
            : 'transparent',
        boxShadow: selected
          ? `inset 3px 0 0 ${theme.palette.primary.main}`
          : step.error
            ? `inset 3px 0 0 ${errorColor}`
            : 'none',
        '&:last-of-type': { borderBottom: 0 },
        '&:hover': {
          bgcolor: selected
            ? alpha(theme.palette.primary.main, 0.18)
            : 'action.hover',
        },
        '&:focus-visible': {
          outline: `2px solid ${theme.palette.primary.main}`,
          outlineOffset: -2,
        },
      }}
    >
      <Typography
        variant="caption"
        sx={{
          color: 'text.secondary',
          textAlign: 'right',
          fontVariantNumeric: 'tabular-nums',
        }}
      >
        {index}
      </Typography>

      <Stack
        direction="row"
        sx={{
          alignItems: 'center',
          gap: 1,
          minWidth: 0,
          py: 0.75,
          pl: depth * 2.5,
        }}
      >
        {depth > 0 && (
          <Box
            aria-hidden
            sx={{
              alignSelf: 'stretch',
              ml: -1.25,
              mr: 0.25,
              borderLeft: `2px solid ${alpha(hue(theme, 'subagent'), 0.4)}`,
            }}
          />
        )}
        <Box
          sx={{
            width: 20,
            flexShrink: 0,
            display: 'grid',
            placeItems: 'center',
          }}
        >
          {group && (
            <Box
              component="button"
              type="button"
              aria-label={
                collapsed ? Messages.run.expandAll : Messages.run.collapseAll
              }
              aria-expanded={!collapsed}
              data-testid={`step-toggle-${step.id}`}
              onClick={(e) => {
                e.stopPropagation();
                onToggle();
              }}
              sx={{
                all: 'unset',
                cursor: 'pointer',
                display: 'grid',
                placeItems: 'center',
                borderRadius: 1,
                color: 'text.secondary',
                '&:hover': { color: 'text.primary', bgcolor: 'action.hover' },
              }}
            >
              <ChevronRight
                sx={{
                  fontSize: 20,
                  transition: 'transform 120ms',
                  transform: collapsed ? 'none' : 'rotate(90deg)',
                }}
              />
            </Box>
          )}
        </Box>
        <StepIcon step={step} />
        <Box sx={{ minWidth: 0, flex: 1 }}>
          <Stack
            direction="row"
            sx={{
              alignItems: 'center',
              gap: 0.75,
              minWidth: 0,
              flexWrap: 'wrap',
            }}
          >
            <Typography
              variant="body2"
              title={step.label}
              sx={{
                fontWeight:
                  step.kind === 'subagent' || step.kind === 'outcome'
                    ? 600
                    : 500,
                overflow: 'hidden',
                display: '-webkit-box',
                WebkitLineClamp: 2,
                WebkitBoxOrient: 'vertical',
                wordBreak: 'break-word',
                minWidth: 0,
              }}
            >
              {step.label}
            </Typography>
            {step.error && (
              <Pill label={Messages.step.failed} color={errorColor} />
            )}
            {step.flag && step.kind !== 'outcome' && (
              <Pill label={step.flag} color={waitColor} />
            )}
            {step.waitedMs >= 1000 && step.kind !== 'wait' && (
              <Pill
                label={Messages.step.waited(formatDuration(step.waitedMs))}
                color={waitColor}
                outlined
              />
            )}
          </Stack>
          {(step.error || step.detail) && (
            <Typography
              variant="caption"
              title={step.error ?? step.detail}
              sx={{
                display: 'block',
                color: step.error ? errorColor : 'text.secondary',
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                whiteSpace: 'nowrap',
              }}
            >
              {step.error ?? step.detail}
            </Typography>
          )}
        </Box>
      </Stack>

      <Box sx={{ position: 'relative', alignSelf: 'stretch' }}>
        {gridLines}
        {step.kind === 'outcome' ? (
          <Box
            sx={{
              position: 'absolute',
              top: '50%',
              left: `calc(${Math.min(100, left)}% - 6px)`,
              width: 12,
              height: 12,
              transform: 'translateY(-50%) rotate(45deg)',
              bgcolor: color,
              borderRadius: 0.5,
            }}
          />
        ) : (
          <Box
            title={formatDuration(durationUs / 1000)}
            sx={{
              position: 'absolute',
              top: '50%',
              transform: 'translateY(-50%)',
              left: `${left}%`,
              width: `max(3px, ${width}%)`,
              height: group ? 14 : 10,
              borderRadius: 1,
              overflow: 'hidden',
              bgcolor: group ? alpha(color, 0.22) : color,
              border: group ? `1px solid ${alpha(color, 0.7)}` : 'none',
              display: 'flex',
            }}
          >
            {waitShare > 0 && (
              <Box
                sx={{
                  width: `${waitShare * 100}%`,
                  bgcolor: waitColor,
                  opacity: 0.9,
                }}
              />
            )}
          </Box>
        )}
      </Box>

      <Box
        sx={{ textAlign: 'right', minWidth: 0 }}
        title={
          tokens
            ? Messages.run.tokensHint(
                step.inputTokens.toLocaleString('en-US'),
                step.outputTokens.toLocaleString('en-US'),
                step.cacheReadTokens
                  ? step.cacheReadTokens.toLocaleString('en-US')
                  : ''
              )
            : undefined
        }
      >
        <Typography
          variant="body2"
          sx={{
            fontVariantNumeric: 'tabular-nums',
            color: tokens ? 'text.primary' : 'text.secondary',
          }}
        >
          {tokens ? formatTokens(tokens) : '—'}
        </Typography>
        {step.cost !== null && step.cost > 0 && (
          <Typography
            variant="caption"
            sx={{ color: 'text.secondary', display: 'block' }}
          >
            {formatCost(step.cost)}
          </Typography>
        )}
      </Box>

      <Typography
        variant="body2"
        sx={{ textAlign: 'right', fontVariantNumeric: 'tabular-nums' }}
      >
        {step.kind === 'outcome' ? '' : formatDuration(durationUs / 1000)}
      </Typography>
    </Box>
  );
};
