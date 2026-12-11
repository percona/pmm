import Stack from '@mui/material/Stack';
import type { FC } from 'react';
import { ApprovalsTab } from '../components/ApprovalsTab';
import { AiPage } from '../shared/AiPage';
import { PageIntro } from '../shared/components';
import { Messages } from './governance.messages';

export const ApprovalsPage: FC = () => (
  <AiPage title={Messages.approvals.title}>
    <Stack sx={{ gap: 2.5, minWidth: 0 }} data-testid="ai-approvals-page">
      <PageIntro>{Messages.approvals.intro}</PageIntro>
      <ApprovalsTab />
    </Stack>
  </AiPage>
);
