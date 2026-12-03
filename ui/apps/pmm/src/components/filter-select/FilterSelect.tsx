import type { FC, ReactNode } from 'react';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';

export interface FilterOption {
  label: string;
  value: string;
  icon?: ReactNode;
  // Rows with this value, shown at the end of the option.
  count?: number;
}

interface Props {
  id: string;
  label: string;
  // Label of the first option, which clears the filter.
  allLabel: string;
  // Rows in total, shown at the end of the first option.
  allCount?: number;
  options: FilterOption[];
  // Empty when no value is chosen.
  value: string;
  onChange: (value: string) => void;
}

const OptionContent: FC<{
  label: string;
  icon?: ReactNode;
  count?: number;
}> = ({ label, icon, count }) => (
  <Stack direction="row" alignItems="center" gap={1} width="100%">
    {icon}
    <span>{label}</span>
    {count !== undefined && (
      <Typography
        variant="body2"
        color="text.secondary"
        ml="auto"
        pl={2}
        sx={{ fontVariantNumeric: 'tabular-nums' }}
      >
        {count}
      </Typography>
    )}
  </Stack>
);

// A toolbar dropdown that filters a table by one value.
export const FilterSelect: FC<Props> = ({
  id,
  label,
  allLabel,
  allCount,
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
    slotProps={{
      // The field shows the chosen label only, without the option's icon and count.
      select: {
        renderValue: (selected) =>
          options.find((option) => option.value === selected)?.label ??
          allLabel,
      },
    }}
    data-testid={`${id}-filter`}
  >
    <MenuItem value={allLabel}>
      <OptionContent label={allLabel} count={allCount} />
    </MenuItem>
    {options.map((option) => (
      <MenuItem key={option.value} value={option.value}>
        <OptionContent
          label={option.label}
          icon={option.icon}
          count={option.count}
        />
      </MenuItem>
    ))}
  </TextField>
);

export default FilterSelect;
