import Link from '@mui/material/Link';
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Page } from 'components/page';
import { useSettings } from 'contexts/settings';
import { useConversations } from 'hooks/api/useAssistant';
import { HOME_PATH } from 'lib/constants';
import { AskBox } from 'pages/home/ask/AskBox';
import type { FC } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import { DeleteAllChats } from 'webmcp/assistant/history/DeleteAllChats';
import { RecentChats } from 'webmcp/assistant/history/RecentChats';
import { RecentInvestigations } from 'webmcp/assistant/investigations/RecentInvestigations';
import { useAssistantAvailable } from 'webmcp/assistant/useAssistantAvailable';
import { FiringAlerts } from './alerts/FiringAlerts';
import { Messages } from './AssistantPage.messages';
import { SavedPages } from './SavedPages';

const MAX_ALERTS = 5;
const MAX_PAGES = 5;
const MAX_INVESTIGATIONS = 5;
const MAX_CHATS = 5;

// PMM Server keeps the chats while the assistant is off, and the panel with the history is gone.
const StoredChats: FC = () => {
  const { data: chats } = useConversations();

  return chats?.length ? (
    <Stack gap={1}>
      <Typography>{Messages.storedChats}</Typography>
      <DeleteAllChats />
    </Stack>
  ) : null;
};

export const AssistantPage: FC = () => {
  const available = useAssistantAvailable();
  const { settings } = useSettings();
  const [beforeHome, afterHome] = Messages.home;

  return (
    <Page title={Messages.title} surface="canvas">
      <Stack gap={3}>
        <div>
          <Typography color="text.secondary">{Messages.description}</Typography>
          {settings?.mcpEnabled && (
            <Typography color="text.secondary">
              {beforeHome}
              <Link component={RouterLink} to={HOME_PATH}>
                {Messages.homeLink}
              </Link>
              {afterHome}
            </Typography>
          )}
        </div>
        <Paper variant="outlined" sx={{ p: 2 }}>
          <AskBox />
        </Paper>
        {available && settings?.alertingEnabled && (
          <Paper variant="outlined" sx={{ p: 2 }}>
            <FiringAlerts max={MAX_ALERTS} />
          </Paper>
        )}
        {/* What is saved stays there while the assistant is off. */}
        <Paper variant="outlined" sx={{ p: 2 }}>
          <SavedPages max={MAX_PAGES} />
        </Paper>
        <Paper variant="outlined" sx={{ p: 2 }}>
          <RecentInvestigations max={MAX_INVESTIGATIONS} />
        </Paper>
        {available && (
          <Paper variant="outlined" sx={{ p: 2 }}>
            <RecentChats max={MAX_CHATS} />
          </Paper>
        )}
        {available === false && <StoredChats />}
      </Stack>
    </Page>
  );
};
