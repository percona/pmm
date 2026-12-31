import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import { type FC, useId } from 'react';
import { EvidencePicker } from './EvidencePicker';
import { Messages } from './investigations.messages';
import type { useEvidence } from './useEvidence';

interface EvidenceFieldProps {
  evidence: ReturnType<typeof useEvidence>;
  help: string;
}

export const EvidenceField: FC<EvidenceFieldProps> = ({
  evidence: { items, selected, select, isLoading, missing },
  help,
}) => {
  const id = useId();

  const renderItems = () => {
    if (isLoading) {
      return (
        <Typography variant="body2" color="text.secondary" role="status">
          {Messages.loadingEvidence}
        </Typography>
      );
    }
    return (
      <>
        <Typography variant="body2" color="text.secondary">
          {items.length > 0 ? help : Messages.noEvidence}
        </Typography>
        {missing > 0 && (
          <Typography variant="body2" color="text.secondary">
            {Messages.missingEvidence(missing)}
          </Typography>
        )}
        <EvidencePicker
          labelledBy={id}
          items={items}
          selected={selected}
          onChange={select}
        />
      </>
    );
  };

  return (
    <Box>
      <Typography id={id} variant="subtitle2" component="h3">
        {Messages.evidence}
      </Typography>
      {renderItems()}
    </Box>
  );
};
