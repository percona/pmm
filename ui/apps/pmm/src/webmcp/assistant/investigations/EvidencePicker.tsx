import Checkbox from '@mui/material/Checkbox';
import FormControlLabel from '@mui/material/FormControlLabel';
import FormGroup from '@mui/material/FormGroup';
import Typography from '@mui/material/Typography';
import { useTimezone } from 'hooks/utils/useTimezone';
import type { FC } from 'react';
import { formatPeriod, formatTime } from '../blocks/blocks.utils';
import type { EvidenceItem } from './evidence';

interface EvidencePickerProps {
  labelledBy: string;
  items: EvidenceItem[];
  selected: Set<EvidenceItem>;
  onChange: (selected: Set<EvidenceItem>) => void;
}

// The blocks and steps of a chat, to choose which ones to keep.
export const EvidencePicker: FC<EvidencePickerProps> = ({
  labelledBy,
  items,
  selected,
  onChange,
}) => {
  const timezone = useTimezone();

  const describe = (item: EvidenceItem) => {
    const now = new Date();
    if (item.type === 'block') {
      return {
        label: item.snapshot.title,
        details: formatPeriod(item.snapshot, timezone, now),
      };
    }
    return {
      label: item.label,
      details: [item.at && formatTime(item.at, timezone, now), item.code]
        .filter(Boolean)
        .join(' · '),
    };
  };

  const toggle = (item: EvidenceItem) => {
    const next = new Set(selected);
    if (!next.delete(item)) {
      next.add(item);
    }
    onChange(next);
  };

  return (
    <FormGroup
      role="group"
      aria-labelledby={labelledBy}
      sx={{ flexWrap: 'nowrap', maxHeight: 240, overflowY: 'auto' }}
    >
      {items.map((item, i) => {
        const { label, details } = describe(item);
        return (
          <FormControlLabel
            key={i}
            control={
              <Checkbox
                size="small"
                checked={selected.has(item)}
                onChange={() => toggle(item)}
              />
            }
            label={
              <>
                <Typography variant="body2" component="span" display="block">
                  {label}
                </Typography>
                <Typography
                  variant="caption"
                  color="text.secondary"
                  component="span"
                  display="block"
                  noWrap
                  title={details}
                >
                  {details}
                </Typography>
              </>
            }
            sx={{ mr: 0 }}
            slotProps={{ typography: { component: 'div', minWidth: 0 } }}
          />
        );
      })}
    </FormGroup>
  );
};
