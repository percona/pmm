import CheckCircleOutline from '@mui/icons-material/CheckCircleOutline';
import ErrorOutline from '@mui/icons-material/ErrorOutline';
import BlockOutlined from '@mui/icons-material/BlockOutlined';
import HourglassTopOutlined from '@mui/icons-material/HourglassTopOutlined';
import SupportAgentOutlined from '@mui/icons-material/SupportAgentOutlined';
import SyncOutlined from '@mui/icons-material/SyncOutlined';
import { useTheme } from '@mui/material/styles';
import type { FC } from 'react';
import type { RunStatus } from 'types/agentRuns.types';
import { Messages } from '../AgentRuns.messages';
import { Pill, statusColor } from '../runs.styles';

const ICONS = {
  ok: CheckCircleOutline,
  error: ErrorOutline,
  escalated: SupportAgentOutlined,
  blocked: BlockOutlined,
  approval: HourglassTopOutlined,
  running: SyncOutlined,
};

export const RunStatusPill: FC<{ status: RunStatus }> = ({ status }) => {
  const theme = useTheme();

  return (
    <Pill
      label={Messages.status[status]}
      icon={ICONS[status]}
      color={statusColor(theme, status)}
      testId={`run-status-${status}`}
    />
  );
};
