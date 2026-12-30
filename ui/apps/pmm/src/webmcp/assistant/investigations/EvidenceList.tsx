import Box from '@mui/material/Box';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTimezone } from 'hooks/utils/useTimezone';
import type { FC } from 'react';
import { BlockCard } from '../blocks/BlockCard';
import { BlockGrid } from '../blocks/BlockGrid';
import { formatTime } from '../blocks/blocks.utils';
import { ItemBoundary } from '../ItemBoundary';
import { ToolRow } from '../steps/Sources';
import type { EvidenceBlock, EvidenceItem, EvidenceStep } from './evidence';
import { Messages } from './investigations.messages';

const isBlock = (item: EvidenceItem): item is EvidenceBlock =>
  item.type === 'block';
const isStep = (item: EvidenceItem): item is EvidenceStep =>
  item.type === 'step';

// The blocks with the data of when they were drawn, and the steps that read data. Their links open the data of now.
export const EvidenceList: FC<{ items: EvidenceItem[] }> = ({ items }) => {
  const timezone = useTimezone();
  const blocks = items.filter(isBlock);
  const steps = items.filter(isStep);

  return (
    <Stack gap={2}>
      {blocks.length > 0 && (
        <BlockGrid label={Messages.evidence}>
          {blocks.map(({ snapshot }, i) => (
            <Box component="li" key={i} sx={{ minWidth: 0 }}>
              <ItemBoundary>
                <BlockCard
                  snapshot={snapshot}
                  note={Messages.dataAsOf(
                    formatTime(snapshot.fetchedAt, timezone, new Date())
                  )}
                />
              </ItemBoundary>
            </Box>
          ))}
        </BlockGrid>
      )}
      {steps.length > 0 && (
        <div>
          <Typography variant="subtitle2" component="h4" sx={{ mb: 1 }}>
            {Messages.steps}
          </Typography>
          <Stack component="ol" gap={1.5} sx={{ m: 0, p: 0 }}>
            {steps.map(({ label, ...step }, i) => (
              <ItemBoundary key={i}>
                <ToolRow
                  step={{
                    ...step,
                    type: 'tool',
                    id: String(i),
                    label: [label, label],
                  }}
                />
              </ItemBoundary>
            ))}
          </Stack>
        </div>
      )}
    </Stack>
  );
};
