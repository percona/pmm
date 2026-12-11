import InsightsOutlined from '@mui/icons-material/InsightsOutlined';
import LockOutlined from '@mui/icons-material/LockOutlined';
import Box from '@mui/material/Box';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Tab from '@mui/material/Tab';
import Tabs from '@mui/material/Tabs';
import ToggleButton from '@mui/material/ToggleButton';
import ToggleButtonGroup from '@mui/material/ToggleButtonGroup';
import Typography from '@mui/material/Typography';
import { Chip, Tooltip } from '@percona/peak-ui';
import type { MRT_ColumnDef, MRT_RowData } from 'material-react-table';
import type { FC, ReactNode } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import type {
  AgentDoors,
  AgentKind,
  FindingSeverity,
  InventoryStatus,
} from 'types/aiControlPlane.types';
import { Shared } from './shared.messages';

/** A bordered block on a page, like the run pages use. */
export const Section: FC<{
  title?: ReactNode;
  subtitle?: ReactNode;
  action?: ReactNode;
  children?: ReactNode;
  /** No inner padding, for tables and lists that run to the edges. */
  flush?: boolean;
  testId?: string;
}> = ({ title, subtitle, action, children, flush, testId }) => (
  <Box
    data-testid={testId}
    sx={{
      minWidth: 0,
      borderRadius: 2,
      border: 1,
      borderColor: 'divider',
      bgcolor: 'background.paper',
      overflow: 'hidden',
    }}
  >
    {(title || action) && (
      <Stack
        direction="row"
        sx={{
          px: 2,
          pt: 1.75,
          pb: flush || !children ? 1.75 : 0,
          gap: 2,
          alignItems: 'flex-start',
          justifyContent: 'space-between',
        }}
      >
        <Box sx={{ minWidth: 0 }}>
          {title && (
            <Typography
              variant="subtitle1"
              component="h2"
              sx={{ fontWeight: 600 }}
            >
              {title}
            </Typography>
          )}
          {subtitle && (
            <Typography variant="body2" sx={{ color: 'text.secondary' }}>
              {subtitle}
            </Typography>
          )}
        </Box>
        {action && <Box sx={{ flexShrink: 0 }}>{action}</Box>}
      </Stack>
    )}
    {children != null && (
      <Box sx={flush ? undefined : { p: 2 }}>{children}</Box>
    )}
  </Box>
);

export const PageIntro: FC<{ children: ReactNode; links?: ReactNode }> = ({
  children,
  links,
}) => {
  const intro = (
    <Typography
      sx={{
        color: 'text.secondary',
        maxWidth: 900,
        ...(links && { flex: '1 1 480px' }),
      }}
    >
      {children}
    </Typography>
  );
  return links ? (
    <Stack
      direction="row"
      sx={{
        gap: 2,
        alignItems: 'baseline',
        justifyContent: 'space-between',
        flexWrap: 'wrap',
      }}
    >
      {intro}
      <Stack direction="row" sx={{ gap: 2, flexShrink: 0 }}>
        {links}
      </Stack>
    </Stack>
  ) : (
    intro
  );
};

/** A small link to the Grafana dashboard that analyses what this page acts on. */
export const DashboardLink: FC<{
  to: string;
  children: ReactNode;
  testId?: string;
}> = ({ to, children, testId }) => (
  <Link
    component={RouterLink}
    to={to}
    variant="body2"
    underline="hover"
    data-testid={testId}
    sx={{
      display: 'inline-flex',
      alignItems: 'center',
      gap: 0.5,
      fontWeight: 500,
      whiteSpace: 'nowrap',
    }}
  >
    <InsightsOutlined sx={{ fontSize: 18 }} />
    {children}
  </Link>
);

export const KindChip: FC<{
  kind: AgentKind;
  testId?: string;
  dense?: boolean;
}> = ({ kind, testId, dense }) => (
  <Tooltip title={Shared.kindHelp[kind]}>
    <Chip
      size="small"
      color={kind === 'governed' ? 'info' : 'default'}
      variant={kind === 'governed' ? 'filled' : 'outlined'}
      label={Shared.kind[kind]}
      data-testid={testId}
      sx={
        dense
          ? {
              height: 22,
              flexShrink: 0,
              '& .MuiChip-label': { px: 0.75 },
            }
          : undefined
      }
    />
  </Tooltip>
);

export const DoorChip: FC<{
  door: keyof AgentDoors;
  on: boolean;
  testId?: string;
  /** Smaller, for table rows. */
  dense?: boolean;
}> = ({ door, on, testId, dense }) => (
  <Tooltip title={Shared.doorHelp[door](on)}>
    <Chip
      size="small"
      variant="outlined"
      color={on ? 'success' : 'default'}
      label={`${Shared.door[door]}: ${on ? Shared.yes : Shared.no}`}
      sx={{
        ...(on ? {} : { color: 'text.secondary', borderStyle: 'dashed' }),
        ...(dense && {
          height: 22,
          '& .MuiChip-label': { px: 0.75 },
        }),
      }}
      data-testid={testId}
    />
  </Tooltip>
);

export const DoorChips: FC<{ doors: AgentDoors; name: string }> = ({
  doors,
  name,
}) => (
  <Stack direction="row" sx={{ gap: 0.5, flexWrap: 'wrap' }}>
    <DoorChip
      door="gateway"
      on={doors.gateway}
      testId={`ai-door-gateway-${name}`}
    />
    <DoorChip
      door="database"
      on={doors.database}
      testId={`ai-door-database-${name}`}
    />
  </Stack>
);

const STATUS_COLOR = {
  active: 'success',
  blocked: 'error',
  idle: 'default',
} as const;

export const StatusChip: FC<{ status: InventoryStatus; testId?: string }> = ({
  status,
  testId,
}) => (
  <Chip
    size="small"
    color={STATUS_COLOR[status]}
    label={Shared.status[status]}
    data-testid={testId}
  />
);

export const SEVERITY_COLOR = {
  critical: 'error',
  warning: 'warning',
  info: 'info',
} as const;

export const SeverityChip: FC<{ severity: FindingSeverity }> = ({
  severity,
}) => (
  <Chip
    size="small"
    color={SEVERITY_COLOR[severity]}
    label={Shared.severity[severity]}
  />
);

export const RANGES = { '24h': 24, '7d': 168, '30d': 720 } as const;

export type RangeKey = keyof typeof RANGES;

export const isRange = (v: string | null): v is RangeKey => !!v && v in RANGES;

export const RangeToggle: FC<{
  value: RangeKey;
  onChange: (value: RangeKey) => void;
}> = ({ value, onChange }) => (
  <ToggleButtonGroup
    size="small"
    exclusive
    value={value}
    onChange={(_, v: RangeKey | null) => v && onChange(v)}
    aria-label={Shared.range}
    data-testid="ai-range"
  >
    {(Object.keys(RANGES) as RangeKey[]).map((key) => (
      <ToggleButton
        key={key}
        value={key}
        sx={{ px: 1.75 }}
        data-testid={`ai-range-${key}`}
      >
        {Shared.ranges[key]}
      </ToggleButton>
    ))}
  </ToggleButtonGroup>
);

/** Shown in place of a control a viewer cannot use. */
export const AdminOnly: FC<{ children?: ReactNode }> = ({ children }) => (
  <Stack
    direction="row"
    sx={{ gap: 0.75, alignItems: 'center', color: 'text.secondary' }}
    data-testid="ai-admin-only"
  >
    <LockOutlined sx={{ fontSize: 18 }} />
    <Typography variant="body2">{children ?? Shared.adminOnly}</Typography>
  </Stack>
);

export interface TabDef<K extends string> {
  value: K;
  label: string;
}

export const PageTabs = <K extends string>({
  tabs,
  value,
  onChange,
  testId,
}: {
  tabs: TabDef<K>[];
  value: K;
  onChange: (value: K) => void;
  testId: string;
}) => (
  <Tabs
    value={value}
    onChange={(_, v: K) => onChange(v)}
    variant="scrollable"
    sx={{ borderBottom: 1, borderColor: 'divider' }}
    data-testid={testId}
  >
    {tabs.map((t) => (
      <Tab
        key={t.value}
        value={t.value}
        label={t.label}
        data-testid={`${testId}-${t.value}`}
      />
    ))}
  </Tabs>
);

/** An email that may break after its @ rather than be cut off. */
export const breakableEmail = (text: string): ReactNode => {
  const at = text.indexOf('@');
  return at < 0 ? (
    text
  ) : (
    <>
      {text.slice(0, at + 1)}
      <wbr />
      {text.slice(at + 1)}
    </>
  );
};

/** Right-aligned, tabular numbers, so a column of amounts lines up. */
export const numberColumn = <T extends MRT_RowData>(
  column: MRT_ColumnDef<T>
): MRT_ColumnDef<T> => ({
  enableGlobalFilter: false,
  muiTableHeadCellProps: { align: 'right', sx: { px: 1 } },
  muiTableBodyCellProps: {
    align: 'right',
    sx: { fontVariantNumeric: 'tabular-nums', whiteSpace: 'nowrap', px: 1 },
  },
  grow: false,
  ...column,
});

export const Muted: FC<{ children: ReactNode }> = ({ children }) => (
  <Typography variant="body2" component="span" sx={{ color: 'text.secondary' }}>
    {children}
  </Typography>
);

export const Mono: FC<{ children: ReactNode; wrap?: boolean }> = ({
  children,
  wrap,
}) => (
  <Box
    component="code"
    sx={{
      fontFamily: 'Roboto Mono, monospace',
      fontSize: 14,
      color: 'text.primary',
      ...(wrap
        ? { wordBreak: 'break-word', whiteSpace: 'pre-wrap' }
        : {
            whiteSpace: 'nowrap',
            overflow: 'hidden',
            textOverflow: 'ellipsis',
            display: 'block',
          }),
    }}
  >
    {children}
  </Box>
);
