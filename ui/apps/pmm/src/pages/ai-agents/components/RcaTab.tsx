import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import LinearProgress from '@mui/material/LinearProgress';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { getMarkdownComponents } from 'components/adre/adre-chat-markdown.helpers';
import { useRootCauseAnalysis } from 'hooks/api/useAiGovernance';
import { type FC, useState } from 'react';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { Messages } from '../AiAgentsPage.messages';
import { isValidRcaWindow, RCA_MAX_MINUTES } from '../aiAgents.utils';
import { GovernanceErrorAlert } from './GovernanceErrorAlert';

const DEFAULT_WINDOW_MINUTES = 15;

export const RcaTab: FC = () => {
  const [minutes, setMinutes] = useState(String(DEFAULT_WINDOW_MINUTES));
  const { mutate, data, error, isPending } = useRootCauseAnalysis();
  const isValid = isValidRcaWindow(Number(minutes));

  return (
    <Stack sx={{ gap: 2 }}>
      <Typography variant="body2" color="text.secondary">
        {Messages.rca.description}
      </Typography>
      <Stack
        component="form"
        direction="row"
        sx={{ gap: 2, alignItems: 'flex-start' }}
        onSubmit={(e) => {
          e.preventDefault();
          if (isValid) {
            mutate(Number(minutes));
          }
        }}
      >
        <TextField
          size="small"
          type="number"
          label={Messages.rca.window}
          value={minutes}
          onChange={(e) => setMinutes(e.target.value)}
          error={!isValid}
          helperText={Messages.rca.windowHelper}
          slotProps={{
            htmlInput: {
              min: 1,
              max: RCA_MAX_MINUTES,
              step: 1,
              'data-testid': 'ai-rca-minutes',
            },
          }}
          sx={{ width: 180 }}
        />
        <Button
          type="submit"
          variant="contained"
          disabled={!isValid || isPending}
          data-testid="ai-rca-run"
        >
          {Messages.rca.run}
        </Button>
      </Stack>
      {isPending && <LinearProgress />}
      {error && <GovernanceErrorAlert error={error} />}
      {data && !isPending && (
        <Box data-testid="ai-rca-result">
          <Markdown
            remarkPlugins={[remarkGfm]}
            components={getMarkdownComponents(data.markdown)}
          >
            {data.markdown}
          </Markdown>
        </Box>
      )}
    </Stack>
  );
};
