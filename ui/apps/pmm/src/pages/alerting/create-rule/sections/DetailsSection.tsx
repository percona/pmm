import { FC } from 'react';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import { SelectInput, TextInput } from '@percona/peak-ui';
import {
  PENDING_PERIOD_OPTIONS,
  SEVERITY_OPTIONS,
} from '../CreateAlertFromTemplate.constants';
import { DurationField } from './DurationField';
import { Messages } from '../CreateAlertFromTemplate.messages';

export const DetailsSection: FC = () => (
  <Stack>
    <TextInput name="name" label={Messages.fields.name} isRequired />
    <SelectInput name="severity" label={Messages.fields.severity} isRequired>
      {SEVERITY_OPTIONS.map((option) => (
        <MenuItem key={option.value} value={option.value}>
          {option.label}
        </MenuItem>
      ))}
    </SelectInput>
    <DurationField
      name="pendingPeriod"
      label={Messages.fields.pendingPeriod}
      options={PENDING_PERIOD_OPTIONS}
      helperText={Messages.pendingHelper}
    />
  </Stack>
);

export default DetailsSection;
