import Button from '@mui/material/Button';
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { EmptyState } from '@percona/peak-ui';
import { Page } from 'components/page';
import { useConversations } from 'hooks/api/useAssistant';
import { type FC, type SyntheticEvent, useState } from 'react';
import { useAssistant } from 'webmcp/assistant/assistantContext';
import { DeleteAllChats } from 'webmcp/assistant/history/DeleteAllChats';
import { RecentChats } from 'webmcp/assistant/history/RecentChats';
import { RecentInvestigations } from 'webmcp/assistant/investigations/RecentInvestigations';
import { PinnedBlocks } from 'webmcp/assistant/pins/PinnedBlocks';
import { NeedsAttention } from 'webmcp/assistant/problems/NeedsAttention';
import { useAssistantAvailable } from 'webmcp/assistant/useAssistantAvailable';
import { Messages } from './AssistantPage.messages';

const MAX_PROBLEMS = 5;
const MAX_CHATS = 5;
const MAX_INVESTIGATIONS = 5;

const PromptBox: FC = () => {
  const { ask } = useAssistant();
  const [prompt, setPrompt] = useState('');
  const question = prompt.trim();

  const submit = (event: SyntheticEvent) => {
    event.preventDefault();
    if (question) {
      ask(question);
      setPrompt('');
    }
  };

  return (
    <Stack component="form" direction="row" gap={1} onSubmit={submit}>
      <TextField
        size="small"
        fullWidth
        label={Messages.question}
        placeholder={Messages.placeholder}
        value={prompt}
        onChange={(event) => setPrompt(event.target.value)}
        slotProps={{ inputLabel: { shrink: true } }}
      />
      <Button type="submit" variant="contained" disabled={!question}>
        {Messages.ask}
      </Button>
    </Stack>
  );
};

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

  return (
    <Page title={Messages.title} surface="canvas">
      {available === false && (
        <Stack gap={3}>
          <EmptyState
            title={Messages.unavailable}
            description={Messages.unavailableReason}
          />
          <StoredChats />
        </Stack>
      )}
      {available && (
        <Stack gap={3}>
          <Typography color="text.secondary">{Messages.description}</Typography>
          <Paper variant="outlined" sx={{ p: 2 }}>
            <PromptBox />
          </Paper>
          <Paper variant="outlined" sx={{ p: 2 }}>
            <NeedsAttention visible max={MAX_PROBLEMS} />
          </Paper>
          <Paper variant="outlined" sx={{ p: 2 }}>
            <PinnedBlocks />
          </Paper>
          <Paper variant="outlined" sx={{ p: 2 }}>
            <RecentChats max={MAX_CHATS} />
          </Paper>
          <Paper variant="outlined" sx={{ p: 2 }}>
            <RecentInvestigations max={MAX_INVESTIGATIONS} />
          </Paper>
        </Stack>
      )}
    </Page>
  );
};
