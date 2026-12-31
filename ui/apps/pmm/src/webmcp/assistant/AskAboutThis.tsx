import AutoAwesome from '@mui/icons-material/AutoAwesome';
import ChatBubbleOutline from '@mui/icons-material/ChatBubbleOutline';
import Box from '@mui/material/Box';
import Fab from '@mui/material/Fab';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import { Chip } from '@percona/peak-ui';
import type { FC } from 'react';
import { Messages } from './Assistant.messages';
import { useAssistant } from './assistantContext';
import { usePageContext } from './pageContext';

// Opens the panel; on the page of one query or alert, a second button also asks about it.
export const AssistantButton: FC = () => {
  const { setOpen, askInNewChat } = useAssistant();
  const { subject } = usePageContext();

  return (
    <Stack
      direction="row"
      alignItems="center"
      gap={1}
      sx={{ position: 'fixed', right: 24, bottom: 24, zIndex: 'fab' }}
    >
      {subject && (
        <Fab
          variant="extended"
          color="primary"
          onClick={() => askInNewChat(subject.prompt, subject)}
          data-testid="pmm-assistant-ask-about"
        >
          <AutoAwesome sx={{ mr: 1 }} />
          {subject.label}
        </Fab>
      )}
      <Tooltip title={Messages.open} placement={subject ? 'top' : 'left'}>
        <Fab
          size={subject ? 'small' : 'large'}
          color={subject ? 'default' : 'primary'}
          aria-label={Messages.open}
          onClick={() => setOpen(true)}
          data-testid="pmm-assistant-open"
        >
          {subject ? <ChatBubbleOutline /> : <AutoAwesome />}
        </Fab>
      </Tooltip>
    </Stack>
  );
};

// The same question above the composer of the open panel. The chat's own suggestions would replace the draft in it.
export const AskAboutThis: FC = () => {
  const { askInNewChat } = useAssistant();
  const { subject } = usePageContext();

  return (
    subject && (
      <Box sx={{ px: 2, pt: 1 }}>
        <Chip
          size="small"
          variant="outlined"
          label={subject.label}
          onClick={() => askInNewChat(subject.prompt, subject)}
        />
      </Box>
    )
  );
};
