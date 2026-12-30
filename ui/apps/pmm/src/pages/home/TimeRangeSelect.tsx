import ToggleButton from '@mui/material/ToggleButton';
import ToggleButtonGroup from '@mui/material/ToggleButtonGroup';
import type { FC } from 'react';
import { HOME_RANGES, type HomeRange } from './HomePage.constants';
import { Messages } from './HomePage.messages';

const AS_SAVED = 'saved';

interface TimeRangeSelectProps {
  // Left out, the pins keep their own periods.
  range?: HomeRange;
  onChange: (range?: HomeRange) => void;
}

export const TimeRangeSelect: FC<TimeRangeSelectProps> = ({
  range,
  onChange,
}) => (
  <ToggleButtonGroup
    exclusive
    size="small"
    value={range ?? AS_SAVED}
    aria-label={Messages.range}
    onChange={(_, value: HomeRange | typeof AS_SAVED | null) => {
      if (value) {
        onChange(value === AS_SAVED ? undefined : value);
      }
    }}
    // These still fit on a narrow screen, where the theme stacks them with a media query: only another one overrides it.
    sx={{ flexDirection: { xs: 'row' } }}
  >
    <ToggleButton value={AS_SAVED} title={Messages.asSavedHelp}>
      {Messages.asSaved}
    </ToggleButton>
    {HOME_RANGES.map((value) => (
      <ToggleButton
        key={value}
        value={value}
        aria-label={Messages.ranges[value]}
        title={Messages.ranges[value]}
        sx={{ textTransform: 'none' }}
      >
        {value}
      </ToggleButton>
    ))}
  </ToggleButtonGroup>
);
