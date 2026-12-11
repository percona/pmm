import AutoAwesomeOutlined from '@mui/icons-material/AutoAwesomeOutlined';
import BlockOutlined from '@mui/icons-material/BlockOutlined';
import BuildOutlined from '@mui/icons-material/BuildOutlined';
import CircleOutlined from '@mui/icons-material/CircleOutlined';
import CodeOutlined from '@mui/icons-material/CodeOutlined';
import DescriptionOutlined from '@mui/icons-material/DescriptionOutlined';
import EditOutlined from '@mui/icons-material/EditOutlined';
import ExtensionOutlined from '@mui/icons-material/ExtensionOutlined';
import HourglassTopOutlined from '@mui/icons-material/HourglassTopOutlined';
import HubOutlined from '@mui/icons-material/HubOutlined';
import MenuBookOutlined from '@mui/icons-material/MenuBookOutlined';
import SearchOutlined from '@mui/icons-material/SearchOutlined';
import SmartToyOutlined from '@mui/icons-material/SmartToyOutlined';
import StorageOutlined from '@mui/icons-material/StorageOutlined';
import SupportAgentOutlined from '@mui/icons-material/SupportAgentOutlined';
import TerminalOutlined from '@mui/icons-material/TerminalOutlined';
import Box from '@mui/material/Box';
import { alpha, type Theme } from '@mui/material/styles';
import type { FC } from 'react';
import type { RunStatus, RunStep, StepKind } from 'types/agentRuns.types';

type SvgIconComponent = typeof AutoAwesomeOutlined;

type Hue =
  | 'model'
  | 'tool'
  | 'mcp'
  | 'subagent'
  | 'wait'
  | 'error'
  | 'ok'
  | 'neutral';

// Few hues on purpose: model, tool, MCP and subagent work, plus the states a person must notice.
const HUES: Record<Hue, { dark: string; light: string }> = {
  model: { dark: '#A99BFF', light: '#5B45D6' },
  tool: { dark: '#4FD1C1', light: '#0B7F73' },
  mcp: { dark: '#6CB8FF', light: '#1565C0' },
  subagent: { dark: '#FFA26B', light: '#C2510F' },
  wait: { dark: '#FCD34D', light: '#A16207' },
  error: { dark: '#FF8A8A', light: '#C62828' },
  ok: { dark: '#86EFAC', light: '#2E7D32' },
  neutral: { dark: '#A9A7B0', light: '#616161' },
};

export const hue = (theme: Theme, name: Hue) =>
  HUES[name][theme.palette.mode === 'dark' ? 'dark' : 'light'];

const KIND_HUE: Record<StepKind, Hue> = {
  llm: 'model',
  embedding: 'model',
  tool: 'tool',
  bash: 'tool',
  file: 'tool',
  sql: 'tool',
  skill: 'tool',
  mcp: 'mcp',
  subagent: 'subagent',
  wait: 'wait',
  outcome: 'wait',
  span: 'neutral',
};

export const stepColor = (
  theme: Theme,
  step: Pick<RunStep, 'kind' | 'error' | 'label'>
) =>
  step.error
    ? hue(theme, 'error')
    : step.kind === 'outcome' && step.label.startsWith('Blocked')
      ? hue(theme, 'error')
      : hue(theme, KIND_HUE[step.kind]);

const FILE_ICONS: Record<string, SvgIconComponent> = {
  Read: DescriptionOutlined,
  NotebookRead: DescriptionOutlined,
  Glob: SearchOutlined,
  Grep: SearchOutlined,
  LS: SearchOutlined,
};

const KIND_ICONS: Record<StepKind, SvgIconComponent> = {
  llm: AutoAwesomeOutlined,
  embedding: HubOutlined,
  tool: BuildOutlined,
  bash: TerminalOutlined,
  file: EditOutlined,
  sql: StorageOutlined,
  skill: MenuBookOutlined,
  mcp: ExtensionOutlined,
  subagent: SmartToyOutlined,
  wait: HourglassTopOutlined,
  outcome: SupportAgentOutlined,
  span: CircleOutlined,
};

export const stepIcon = (
  step: Pick<RunStep, 'kind' | 'label'>
): SvgIconComponent => {
  if (step.kind === 'file') {
    return FILE_ICONS[step.label.split(' ')[0]] ?? EditOutlined;
  }

  if (step.kind === 'outcome' && step.label.startsWith('Blocked')) {
    return BlockOutlined;
  }

  return KIND_ICONS[step.kind];
};

export const StepIcon: FC<{
  step: Pick<RunStep, 'kind' | 'label' | 'error'>;
  size?: number;
}> = ({ step, size = 26 }) => {
  const Icon = stepIcon(step);

  return (
    <Box
      aria-hidden
      sx={(theme) => {
        const color = stepColor(theme, step);
        return {
          width: size,
          height: size,
          flexShrink: 0,
          borderRadius: 1.5,
          display: 'grid',
          placeItems: 'center',
          color,
          bgcolor: alpha(color, theme.palette.mode === 'dark' ? 0.16 : 0.12),
          border: `1px solid ${alpha(color, 0.35)}`,
        };
      }}
    >
      <Icon sx={{ fontSize: size * 0.62 }} />
    </Box>
  );
};

export const AgentAvatar: FC<{
  kind: 'claude-code' | 'agent';
  size?: number;
}> = ({ kind, size = 32 }) => {
  const Icon = kind === 'claude-code' ? CodeOutlined : SmartToyOutlined;

  return (
    <Box
      aria-hidden
      sx={(theme) => ({
        width: size,
        height: size,
        flexShrink: 0,
        borderRadius: 2,
        display: 'grid',
        placeItems: 'center',
        color: theme.palette.primary.main,
        bgcolor: alpha(theme.palette.primary.main, 0.14),
      })}
    >
      <Icon sx={{ fontSize: size * 0.6 }} />
    </Box>
  );
};

const STATUS_HUE: Record<RunStatus, Hue> = {
  ok: 'ok',
  error: 'error',
  escalated: 'wait',
  blocked: 'error',
  approval: 'wait',
  running: 'mcp',
};

export const statusColor = (theme: Theme, status: RunStatus) =>
  hue(theme, STATUS_HUE[status]);

/** A small tinted pill; MUI chips are too tall for dense rows. */
export const Pill: FC<{
  label: string;
  color: string;
  icon?: SvgIconComponent;
  title?: string;
  outlined?: boolean;
  testId?: string;
}> = ({ label, color, icon: Icon, title, outlined, testId }) => (
  <Box
    component="span"
    title={title}
    data-testid={testId}
    sx={(theme) => ({
      display: 'inline-flex',
      alignItems: 'center',
      gap: 0.5,
      height: 24,
      px: 1,
      borderRadius: 999,
      fontSize: 13,
      fontWeight: 500,
      lineHeight: 1,
      whiteSpace: 'nowrap',
      color,
      bgcolor: outlined
        ? 'transparent'
        : alpha(color, theme.palette.mode === 'dark' ? 0.14 : 0.1),
      border: `1px solid ${alpha(color, outlined ? 0.5 : 0.28)}`,
      maxWidth: '100%',
      overflow: 'hidden',
      textOverflow: 'ellipsis',
    })}
  >
    {Icon && <Icon sx={{ fontSize: 15, flexShrink: 0 }} />}
    <Box component="span" sx={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>
      {label}
    </Box>
  </Box>
);

export const MONO =
  '"Roboto Mono", ui-monospace, SFMono-Regular, Menlo, monospace';
