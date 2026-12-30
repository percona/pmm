import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Chip } from '@percona/peak-ui';
import { ASSISTANT_PATH } from 'lib/constants';
import type { FC } from 'react';
import { Messages } from './Assistant.messages';
import { useAssistant } from './assistantContext';
import { GUIDE_TOPICS } from './guides/guides';
import { Messages as GuideMessages } from './guides/guides.messages';
import { usePageContext } from './pageContext';
import { NeedsAttention } from './problems/NeedsAttention';
import { Section } from './Section';

const MAX_PROBLEMS = 3;

// What a new chat offers to ask, by what is wrong now and by the page that is open.
export const EmptyChat: FC = () => {
  const { ask, open, showHistory } = useAssistant();
  const { starters, serviceName } = usePageContext();

  return (
    // The chat centers this without a scrollbar, so it takes the whole space and scrolls itself.
    <Box sx={{ position: 'absolute', inset: 0, overflowY: 'auto', p: 2 }}>
      <Stack gap={3}>
        <NeedsAttention
          visible={open && !showHistory}
          max={MAX_PROBLEMS}
          allPath={ASSISTANT_PATH}
        />
        <Section title={Messages.startersTitle}>
          <Stack alignItems="flex-start">
            {starters.map((starter) => (
              <Button
                key={starter}
                size="small"
                onClick={() => ask(starter)}
                sx={{ textAlign: 'start' }}
              >
                {starter}
              </Button>
            ))}
          </Stack>
        </Section>
        <Section title={GuideMessages.title}>
          <Stack direction="row" flexWrap="wrap" gap={1} sx={{ mt: 1 }}>
            {GUIDE_TOPICS.map((topic) => (
              <Chip
                key={topic}
                size="small"
                variant="outlined"
                label={GuideMessages.topics[topic]}
                onClick={() => ask(GuideMessages.ask(topic, serviceName))}
              />
            ))}
          </Stack>
        </Section>
        <Typography variant="caption" color="text.secondary">
          {Messages.dataNotice}
        </Typography>
      </Stack>
    </Box>
  );
};
