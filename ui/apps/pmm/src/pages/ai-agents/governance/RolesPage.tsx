import Stack from '@mui/material/Stack';
import type { FC } from 'react';
import { DbRolesTab } from '../data/DbRolesTab';
import { AiPage } from '../shared/AiPage';
import { PageIntro } from '../shared/components';
import { Messages } from './governance.messages';

export const RolesPage: FC = () => (
  <AiPage title={Messages.roles.title}>
    <Stack sx={{ gap: 2.5, minWidth: 0 }} data-testid="ai-roles-page">
      <PageIntro>{Messages.roles.intro}</PageIntro>
      <DbRolesTab />
    </Stack>
  </AiPage>
);
