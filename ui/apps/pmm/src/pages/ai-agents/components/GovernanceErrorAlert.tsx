import Alert from '@mui/material/Alert';
import type { FC } from 'react';
import { governanceErrorMessage } from '../aiAgents.utils';

export const GovernanceErrorAlert: FC<{ error: unknown }> = ({ error }) => (
  <Alert severity="error" data-testid="ai-agents-error">
    {governanceErrorMessage(error)}
  </Alert>
);
