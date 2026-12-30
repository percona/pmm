import AddCommentOutlined from '@mui/icons-material/AddCommentOutlined';
import AutoAwesome from '@mui/icons-material/AutoAwesome';
import Close from '@mui/icons-material/Close';
import Settings from '@mui/icons-material/Settings';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Fab from '@mui/material/Fab';
import IconButton from '@mui/material/IconButton';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import { ChatBox } from '@mui/x-chat';
import { type FC, useMemo, useRef, useState } from 'react';
import { useWebMcpEnabled } from '../WebMcpTools';
import { createChatCompletionsAdapter } from './chatCompletionsAdapter';
import {
  type AssistantConfig,
  isAssistantConfigured,
  loadAssistantConfig,
  saveAssistantConfig,
} from './assistantConfig';
import { Messages } from './Assistant.messages';
import { AssistantSettingsDialog } from './AssistantSettingsDialog';

const PANEL_WIDTH = 440;

const AssistantChat: FC<{ getConfig: () => AssistantConfig }> = ({
  getConfig,
}) => {
  // The adapter reads the config on each send, so changing settings keeps the conversation.
  const adapter = useMemo(
    () => createChatCompletionsAdapter({ getConfig }),
    [getConfig]
  );

  return (
    <ChatBox
      adapter={adapter}
      initialConversations={[{ id: 'pmm-assistant', title: Messages.title }]}
      initialActiveConversationId="pmm-assistant"
      suggestions={Messages.suggestions}
      // Starter prompts only: once the chat has messages they would sit in a scrolling row above the composer.
      slotProps={{
        suggestions: { sx: { '&:not([data-empty])': { display: 'none' } } },
      }}
      // Neither side has a picture, and the avatar column takes a fifth of the panel.
      slots={{ messageAvatar: null }}
      features={{
        attachments: false,
        conversationHeader: false,
        helperText: false,
        streamingIndicator: true,
      }}
      sx={{
        flex: 1,
        minHeight: 0,
        // The bubble and the theme's inline code split words in narrow columns; a wide table scrolls instead.
        '& .MuiChatMessage-bubble table': {
          display: 'block',
          overflowX: 'auto',
          my: 1,
          borderCollapse: 'collapse',
          wordBreak: 'normal',
        },
        '& .MuiChatMessage-bubble :is(th, td)': {
          px: 1,
          py: 0.5,
          border: 1,
          borderColor: 'divider',
          textAlign: 'start',
          verticalAlign: 'top',
        },
        '& .MuiChatMessage-bubble :is(th, td) code': {
          wordBreak: 'normal',
          whiteSpace: 'normal',
        },
        // Query text gets a readable line length instead of one word per line.
        '& .MuiChatMessage-bubble td:has(code)': { minWidth: 180 },
      }}
    />
  );
};

// A chat panel where the configured model answers with the WebMCP tools this tab registers.
export const Assistant: FC = () => {
  const enabled = useWebMcpEnabled();
  const [open, setOpen] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [config, setConfig] = useState(loadAssistantConfig);
  const [chatKey, setChatKey] = useState(0);
  const configRef = useRef(config);
  configRef.current = config;
  const getConfig = useMemo(() => () => configRef.current, []);

  if (!enabled) {
    return null;
  }

  const onSave = (next: AssistantConfig) => {
    saveAssistantConfig(next);
    setConfig(next);
    setSettingsOpen(false);
  };

  return (
    <>
      {open ? (
        <Stack
          component="aside"
          aria-label={Messages.title}
          data-testid="pmm-assistant"
          sx={{
            width: PANEL_WIDTH,
            flexShrink: 0,
            height: '100vh',
            position: 'sticky',
            top: 0,
            borderLeft: 1,
            borderColor: 'divider',
            bgcolor: 'background.paper',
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
              <Typography variant="caption" color="text.secondary">
                {config.model
                  ? `${Messages.subtitle} · ${config.model}`
                  : Messages.subtitle}
              </Typography>
            </Box>
            <Tooltip title={Messages.newChat}>
              <IconButton
                aria-label={Messages.newChat}
                onClick={() => setChatKey((key) => key + 1)}
              >
                <AddCommentOutlined fontSize="small" />
              </IconButton>
            </Tooltip>
            <Tooltip title={Messages.settings}>
              <IconButton
                aria-label={Messages.settings}
                onClick={() => setSettingsOpen(true)}
              >
                <Settings fontSize="small" />
              </IconButton>
            </Tooltip>
            <Tooltip title={Messages.close}>
              <IconButton
                aria-label={Messages.close}
                onClick={() => setOpen(false)}
              >
                <Close fontSize="small" />
              </IconButton>
            </Tooltip>
          </Stack>
          {isAssistantConfigured(config) ? (
            <AssistantChat key={chatKey} getConfig={getConfig} />
          ) : (
            <Stack gap={2} sx={{ p: 3 }}>
              <Typography variant="h6">{Messages.setupTitle}</Typography>
              <Typography color="text.secondary">
                {Messages.setupBody}
              </Typography>
              <Box>
                <Button
                  variant="contained"
                  onClick={() => setSettingsOpen(true)}
                >
                  {Messages.setupAction}
                </Button>
              </Box>
            </Stack>
          )}
        </Stack>
      ) : (
        <Tooltip title={Messages.open} placement="left">
          <Fab
            color="primary"
            aria-label={Messages.open}
            onClick={() => setOpen(true)}
            data-testid="pmm-assistant-open"
            sx={{ position: 'fixed', right: 24, bottom: 24, zIndex: 'tooltip' }}
          >
            <AutoAwesome />
          </Fab>
        </Tooltip>
      )}
      {settingsOpen && (
        <AssistantSettingsDialog
          config={config}
          onClose={() => setSettingsOpen(false)}
          onSave={onSave}
        />
      )}
    </>
  );
};
