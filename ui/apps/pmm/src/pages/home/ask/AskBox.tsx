import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import FormControlLabel from '@mui/material/FormControlLabel';
import Link from '@mui/material/Link';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Switch from '@mui/material/Switch';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { Chip } from '@percona/peak-ui';
import { useUser } from 'contexts/user';
import { useAssistantSettings } from 'hooks/api/useAssistant';
import { useReadonlySettings } from 'hooks/api/useSettings';
import { useLocalStorage } from 'hooks/utils/useLocalStorage';
import { ASSISTANT_SETTINGS_PATH } from 'lib/constants';
import { type FC, type SyntheticEvent, useState } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import { useAssistant } from 'webmcp/assistant/assistantContext';
import { LoadError } from 'webmcp/assistant/LoadError';
import { useAssistantAvailable } from 'webmcp/assistant/useAssistantAvailable';
import { Messages } from './ask.messages';

const AS_PAGE_KEY = 'pmm-ui.assistant.answer-as-page';

const Prompt: FC = () => {
  const { askInNewChat } = useAssistant();
  const [prompt, setPrompt] = useState('');
  const [asPage, setAsPage] = useLocalStorage(AS_PAGE_KEY, true);
  const question = prompt.trim();

  const submit = (event: SyntheticEvent) => {
    event.preventDefault();
    if (question) {
      askInNewChat(question, { asPage });
      setPrompt('');
    }
  };

  return (
    <Stack component="form" gap={1} onSubmit={submit}>
      <Stack direction="row" gap={1}>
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
      <Stack
        direction="row"
        flexWrap="wrap"
        alignItems="center"
        justifyContent="space-between"
        columnGap={2}
        rowGap={1}
      >
        <Stack direction="row" flexWrap="wrap" gap={1} sx={{ minWidth: 0 }}>
          {Messages.suggestions.map((suggestion) => (
            <Chip
              key={suggestion}
              size="small"
              variant="outlined"
              label={suggestion}
              onClick={() => askInNewChat(suggestion, { asPage })}
            />
          ))}
        </Stack>
        <FormControlLabel
          label={Messages.asPage}
          control={
            <Switch
              size="small"
              checked={asPage}
              onChange={(_, checked) => setAsPage(checked)}
            />
          }
        />
      </Stack>
    </Stack>
  );
};

// What the user can do to get the assistant.
export const Unavailable: FC = () => {
  const { user } = useUser();
  const [before, after] = Messages.setUp;

  if (!window.isSecureContext) {
    return <Typography>{Messages.needsHttps}</Typography>;
  }
  return user?.isPMMAdmin ? (
    <Typography>
      {before}
      <Link component={RouterLink} to={ASSISTANT_SETTINGS_PATH}>
        {Messages.settings}
      </Link>
      {after}
    </Typography>
  ) : (
    <Typography>{Messages.askAdmin}</Typography>
  );
};

// Asks the assistant in its panel.
export const AskBox: FC = () => {
  const available = useAssistantAvailable();
  // The two requests behind useAssistantAvailable, which doesn't tell a failure from an assistant that is off.
  const failed = [
    useReadonlySettings({ enabled: false }),
    useAssistantSettings({ enabled: false }),
  ].filter(({ isError }) => isError);

  if (available) {
    return <Prompt />;
  }
  if (failed.length > 0) {
    return (
      <LoadError
        message={Messages.failed}
        onRetry={() => failed.forEach(({ refetch }) => void refetch())}
      />
    );
  }
  return available === undefined ? (
    <Box role="status" aria-label={Messages.loading}>
      <Skeleton variant="rounded" height={72} />
    </Box>
  ) : (
    <Unavailable />
  );
};
