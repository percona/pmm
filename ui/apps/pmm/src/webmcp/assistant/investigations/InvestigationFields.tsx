import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import { SelectInput, TextInput } from '@percona/peak-ui';
import type { FC, ReactNode } from 'react';
import { useFormContext, useWatch } from 'react-hook-form';
import type { Investigation } from 'types/assistant.types';
import { Compared } from './Compared';
import {
  CONFIDENCES,
  type InvestigationValues,
  isSame,
} from './investigationForm';
import { Messages } from './investigations.messages';
import { TimelineField } from './TimelineField';
import { TimelineList } from './TimelineList';

type FieldName = keyof InvestigationValues;

interface InvestigationFieldsProps {
  draft?: InvestigationValues;
  isDrafting?: boolean;
  // The investigation that the form updates: a field with something else shows what is saved.
  saved?: { investigation: Investigation; values: InvestigationValues };
}

// What an investigation says, in a form. A field says so while it still holds what the model drafted.
export const InvestigationFields: FC<InvestigationFieldsProps> = ({
  draft,
  isDrafting = false,
  saved,
}) => {
  const { control, getValues, setValue } =
    useFormContext<InvestigationValues>();
  useWatch({ control });
  const values = getValues();

  const isDrafted = (name: FieldName) =>
    !!draft &&
    draft[name].length > 0 &&
    draft[name] !== 'none' &&
    isSame(values[name], draft[name]) &&
    !(saved && isSame(draft[name], saved.values[name]));

  const compare = (name: FieldName, field: ReactNode, before?: ReactNode) => (
    <Compared
      label={Messages.fields[name]}
      saved={
        saved && !isSame(values[name], saved.values[name])
          ? (before ?? String(saved.values[name]))
          : undefined
      }
      isWide={name === 'timeline'}
      onKeep={() =>
        saved && setValue(name, saved.values[name], { shouldDirty: true })
      }
    >
      {field}
    </Compared>
  );

  const renderText = (
    name: 'summary' | 'rootCause' | 'fix' | 'confidenceReason',
    help?: string
  ) =>
    compare(
      name,
      <TextInput
        name={name}
        label={Messages.fields[name]}
        textFieldProps={{
          fullWidth: true,
          multiline: true,
          minRows: 2,
          maxRows: 10,
          helperText: isDrafted(name) ? Messages.drafted : help,
          // TextInput drops the focus on a scroll, which a long text needs.
          inputProps: { onWheel: undefined },
          sx: { mt: 0 },
        }}
      />
    );

  return (
    <Stack gap={2}>
      {compare(
        'title',
        <TextInput
          name="title"
          label={Messages.fields.title}
          isRequired
          textFieldProps={{
            fullWidth: true,
            helperText: isDrafted('title') && Messages.drafted,
            sx: { mt: 0 },
          }}
        />
      )}
      {renderText('summary', Messages.markdown)}
      {compare(
        'timeline',
        <TimelineField drafted={isDrafted('timeline')} disabled={isDrafting} />,
        saved && saved.investigation.timeline.length > 0 && (
          <TimelineList events={saved.investigation.timeline} />
        )
      )}
      {renderText('rootCause', Messages.markdown)}
      {compare(
        'confidence',
        <SelectInput
          name="confidence"
          label={Messages.fields.confidence}
          helperText={isDrafted('confidence') && Messages.drafted}
          formControlProps={{ fullWidth: true, sx: { mt: 0 } }}
        >
          {CONFIDENCES.map((confidence) => (
            <MenuItem key={confidence} value={confidence}>
              {Messages.confidences[confidence]}
            </MenuItem>
          ))}
        </SelectInput>,
        saved && Messages.confidences[saved.values.confidence]
      )}
      {values.confidence !== 'none' && renderText('confidenceReason')}
      {renderText('fix', Messages.markdown)}
    </Stack>
  );
};
