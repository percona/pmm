import Box from '@mui/material/Box';
import Paper from '@mui/material/Paper';
import { useSimilarInvestigations } from 'hooks/api/useAssistant';
import type { FC } from 'react';
import { Section } from '../Section';
import { InvestigationList } from './InvestigationList';
import { Messages } from './investigations.messages';

// Links to investigations of a similar problem. Nothing while there are none, also when they can't be loaded.
export const SimilarInvestigations: FC<{ investigationId: string }> = ({
  investigationId,
}) => {
  const { data = [] } = useSimilarInvestigations(investigationId);

  if (data.length === 0) {
    return null;
  }
  return (
    // Not a part of this investigation, so it stays off the paper.
    <Box sx={{ displayPrint: 'none' }}>
      <Paper variant="outlined" sx={{ p: 2 }}>
        <Section title={Messages.similar}>
          <InvestigationList investigations={data} withRootCause />
        </Section>
      </Paper>
    </Box>
  );
};
