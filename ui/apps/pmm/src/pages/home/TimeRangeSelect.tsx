import { FC } from 'react';
import ToggleButton from '@mui/material/ToggleButton';
import ToggleButtonGroup from '@mui/material/ToggleButtonGroup';
import { RANGE_PRESETS } from './home.utils';

interface TimeRangeSelectProps {
  value: string;
  onChange: (range: string) => void;
}

export const TimeRangeSelect: FC<TimeRangeSelectProps> = ({
  value,
  onChange,
}) => (
  <ToggleButtonGroup
    size="small"
    exclusive
    value={value}
    aria-label="Time range"
    onChange={(_, next: string | null) => {
      if (next) {
        onChange(next);
      }
    }}
  >
    {RANGE_PRESETS.map((preset) => (
      <ToggleButton key={preset} value={preset}>
        {preset}
      </ToggleButton>
    ))}
  </ToggleButtonGroup>
);
