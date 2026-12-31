import Add from '@mui/icons-material/Add';
import DeleteOutline from '@mui/icons-material/DeleteOutline';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import IconButton from '@mui/material/IconButton';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import { TextInput } from '@percona/peak-ui';
import { useTimezone } from 'hooks/utils/useTimezone';
import { type FC, useId, useRef, useState } from 'react';
import { useFieldArray, useFormContext } from 'react-hook-form';
import {
  type InvestigationValues,
  MAX_EVENTS,
  toClock,
} from './investigationForm';
import { Messages } from './investigations.messages';

interface TimelineFieldProps {
  drafted: boolean;
  // While a draft is on its way, which replaces the events.
  disabled: boolean;
}

export const TimelineField: FC<TimelineFieldProps> = ({
  drafted,
  disabled,
}) => {
  const id = useId();
  const timezone = useTimezone();
  const addRef = useRef<HTMLButtonElement>(null);
  const [added, setAdded] = useState<number>();
  const { control, getValues } = useFormContext<InvestigationValues>();
  const { fields, append, remove } = useFieldArray({
    control,
    name: 'timeline',
  });

  const addEvent = () => {
    // Close to the time of the new one, and quicker to change than an empty field.
    const time =
      getValues('timeline').at(-1)?.time || toClock(new Date(), timezone);
    setAdded(fields.length);
    append({ time, text: '' }, { shouldFocus: false });
  };
  const removeEvent = (index: number) => {
    setAdded(undefined);
    remove(index);
    addRef.current?.focus();
  };

  return (
    <Box role="group" aria-labelledby={id}>
      <Typography id={id} variant="subtitle2" component="h3">
        {Messages.fields.timeline}
      </Typography>
      <Typography variant="body2" color="text.secondary">
        {Messages.timelineHelp(timezone)}
      </Typography>
      <Box component="ol" sx={{ m: 0, p: 0, listStyle: 'none' }}>
        {fields.map((field, i) => (
          <Box
            component="li"
            key={field.id}
            sx={{
              mt: 2,
              display: 'grid',
              gap: 1,
              alignItems: 'start',
              // On a phone, the text goes under the time.
              gridTemplateAreas: {
                xs: '"time remove" "text text"',
                sm: '"time text remove"',
              },
              gridTemplateColumns: {
                xs: 'minmax(0, 1fr) auto',
                sm: '220px minmax(0, 1fr) auto',
              },
            }}
          >
            <TextInput
              name={`timeline.${i}.time`}
              label={Messages.eventTime}
              textFieldProps={{
                type: 'datetime-local',
                disabled,
                autoFocus: i === added,
                inputProps: {
                  'aria-label': Messages.eventTimeOf(i + 1),
                  // Keeps the year at four digits.
                  max: '9999-12-31T23:59',
                },
                sx: {
                  mt: 0,
                  gridArea: 'time',
                  colorScheme: (theme) => theme.palette.mode,
                },
              }}
            />
            <TextInput
              name={`timeline.${i}.text`}
              label={Messages.event}
              textFieldProps={{
                multiline: true,
                maxRows: 4,
                disabled,
                inputProps: {
                  'aria-label': Messages.eventOf(i + 1),
                  onWheel: undefined,
                },
                sx: { mt: 0, gridArea: 'text' },
              }}
            />
            <Tooltip title={Messages.removeEvent(i + 1)}>
              <span style={{ gridArea: 'remove' }}>
                <IconButton
                  aria-label={Messages.removeEvent(i + 1)}
                  disabled={disabled}
                  onClick={() => removeEvent(i)}
                >
                  <DeleteOutline fontSize="small" />
                </IconButton>
              </span>
            </Tooltip>
          </Box>
        ))}
      </Box>
      <Button
        ref={addRef}
        size="small"
        startIcon={<Add />}
        disabled={disabled || fields.length >= MAX_EVENTS}
        onClick={addEvent}
        sx={{ mt: 1 }}
      >
        {Messages.addEvent}
      </Button>
      {drafted && (
        <Typography variant="caption" component="p" color="text.secondary">
          {Messages.drafted}
        </Typography>
      )}
    </Box>
  );
};
