import { Chip } from '@percona/peak-ui';
import type { FC } from 'react';
import type { InvestigationStatus } from 'types/assistant.types';
import { Messages } from './investigations.messages';

export const StatusChip: FC<{ status: InvestigationStatus }> = ({ status }) => (
  <Chip
    size="small"
    label={Messages.statuses[status]}
    color={status === 'resolved' ? 'success' : 'warning'}
  />
);
