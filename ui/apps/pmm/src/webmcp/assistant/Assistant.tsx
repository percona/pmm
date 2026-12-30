import AddCommentOutlined from '@mui/icons-material/AddCommentOutlined';
import AutoAwesome from '@mui/icons-material/AutoAwesome';
import Close from '@mui/icons-material/Close';
import History from '@mui/icons-material/History';
import Settings from '@mui/icons-material/Settings';
import Box from '@mui/material/Box';
import IconButton from '@mui/material/IconButton';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import { useUser } from 'contexts/user';
import { useAssistantSettings } from 'hooks/api/useAssistant';
import { type FC, useEffect, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { AssistantButton } from './AskAboutThis';
import { Messages } from './Assistant.messages';
import { useAssistant } from './assistantContext';
import { ChatHistory } from './history/ChatHistory';
import { ChatLoader } from './history/ChatLoader';
import { useAssistantAvailable } from './useAssistantAvailable';

const PANEL_WIDTH = 440;
const ASSISTANT_SETTINGS_PATH = '/settings/ai-clients#pmm-assistant';

// A chat panel where the model set up by an administrator answers with the WebMCP tools this tab registers.
export const Assistant: FC = () => {
  const available = useAssistantAvailable();
  const { user } = useUser();
  const { data: settings } = useAssistantSettings({ enabled: !!available });
  const { open, setOpen, showHistory, setShowHistory, chat, openChat } =
    useAssistant();
  // A closed panel stays, hidden, so that its answer goes on.
  const [opened, setOpened] = useState(open);
  if (open && !opened) {
    setOpened(true);
  }
  const panelRef = useRef<HTMLElement>(null);

  useEffect(() => {
    // The button that opened the panel, or the chat from the history, is gone.
    if (open && document.activeElement === document.body) {
      panelRef.current?.focus();
    }
  }, [open, showHistory]);

  if (!available || !settings) {
    return null;
  }

  return (
    <>
      {!open && <AssistantButton />}
      {opened && (
        <Stack
          component="aside"
          ref={panelRef}
          tabIndex={-1}
          aria-label={Messages.title}
          data-testid="pmm-assistant"
          sx={{
            display: open ? 'flex' : 'none',
            width: PANEL_WIDTH,
            flexShrink: 0,
            height: '100vh',
            position: 'sticky',
            top: 0,
            borderLeft: 1,
            borderColor: 'divider',
            bgcolor: 'background.paper',
            outline: 'none',
            // Native scrollbars follow the theme.
            colorScheme: (theme) => theme.palette.mode,
          }}
        >
          <Stack
            direction="row"
            alignItems="center"
            gap={1}
            sx={{ px: 2, py: 1, borderBottom: 1, borderColor: 'divider' }}
          >
            <AutoAwesome color="primary" fontSize="small" />
            <Box sx={{ flex: 1, minWidth: 0 }}>
              <Typography variant="subtitle1">{Messages.title}</Typography>
              <Typography
                variant="caption"
                component="p"
                color="text.secondary"
                noWrap
                title={settings.model}
              >
                {`${Messages.subtitle} · ${settings.model}`}
              </Typography>
            </Box>
            <Tooltip title={Messages.newChat}>
              <IconButton
                aria-label={Messages.newChat}
                onClick={() => openChat()}
              >
                <AddCommentOutlined fontSize="small" />
              </IconButton>
            </Tooltip>
            <Tooltip title={Messages.history}>
              <IconButton
                aria-label={Messages.history}
                aria-pressed={showHistory}
                color={showHistory ? 'primary' : 'default'}
                onClick={() => setShowHistory(!showHistory)}
              >
                <History fontSize="small" />
              </IconButton>
            </Tooltip>
            {user?.isPMMAdmin && (
              <Tooltip title={Messages.settings}>
                <IconButton
                  aria-label={Messages.settings}
                  component={Link}
                  to={ASSISTANT_SETTINGS_PATH}
                >
                  <Settings fontSize="small" />
                </IconButton>
              </Tooltip>
            )}
            <Tooltip title={Messages.close}>
              <IconButton
                aria-label={Messages.close}
                onClick={() => setOpen(false)}
              >
                <Close fontSize="small" />
              </IconButton>
            </Tooltip>
          </Stack>
          {showHistory && <ChatHistory />}
          <Box
            sx={{
              flex: 1,
              minHeight: 0,
              display: showHistory ? 'none' : 'flex',
              flexDirection: 'column',
            }}
          >
            <ChatLoader key={chat.key} />
          </Box>
        </Stack>
      )}
    </>
  );
};
