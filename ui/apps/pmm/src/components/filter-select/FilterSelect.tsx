import type { FC } from 'react';
import MenuItem from '@mui/material/MenuItem';
import TextField from '@mui/material/TextField';

export interface FilterOption {
  label: string;
  value: string;
}

interface Props {
  id: string;
  label: string;
  // Label of the first option, which clears the filter.
  allLabel: string;
  options: FilterOption[];
  // Empty when no value is chosen.
  value: string;
  onChange: (value: string) => void;
}

// A toolbar dropdown that filters a table by one value.
export const FilterSelect: FC<Props> = ({
  id,
  label,
  allLabel,
  options,
  value,
  onChange,
}) => (
  <TextField
    select
    size="small"
    // deterministic id: React's useId default breaks jsdom selector matching
    id={`${id}-filter-select`}
    label={label}
    value={value || allLabel}
    onChange={(e) =>
      onChange(e.target.value === allLabel ? '' : e.target.value)
    }
    sx={{ minWidth: 160 }}
    data-testid={`${id}-filter`}
  >
    <MenuItem value={allLabel}>{allLabel}</MenuItem>
    {options.map((option) => (
      <MenuItem key={option.value} value={option.value}>
        {option.label}
      </MenuItem>
    ))}
  </TextField>
);

export default FilterSelect;
