import Block from '@mui/icons-material/Block';
import Check from '@mui/icons-material/Check';
import ErrorOutline from '@mui/icons-material/ErrorOutline';
import SearchOff from '@mui/icons-material/SearchOff';
import CircularProgress from '@mui/material/CircularProgress';
import type { FC } from 'react';
import { Messages } from './steps.messages';
import type { StepState } from './steps.types';

const ICONS = {
  done: { Icon: Check, color: 'success' },
  empty: { Icon: SearchOff, color: 'action' },
  failed: { Icon: ErrorOutline, color: 'error' },
  stopped: { Icon: Block, color: 'action' },
} as const;

// Each state has its own shape, and a name for screen readers.
export const StepIcon: FC<{ state: StepState }> = ({ state }) => {
  if (state === 'running') {
    return (
      <CircularProgress
        size={14}
        aria-label={Messages.states.running}
        sx={{ flexShrink: 0, m: '3px' }}
      />
    );
  }
  const { Icon, color } = ICONS[state];
  return (
    <Icon
      color={color}
      titleAccess={Messages.states[state]}
      sx={{ flexShrink: 0, fontSize: 20 }}
    />
  );
};
