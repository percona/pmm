import { useMemo, type FC } from 'react';
import Autocomplete, { createFilterOptions } from '@mui/material/Autocomplete';
import Chip from '@mui/material/Chip';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { Controller, useFormContext } from 'react-hook-form';
import { type Template, TemplateCategory } from 'types/alert-templates.types';
import { isDynamicTemplate } from 'utils/alert-templates.utils';
import { TEMPLATE_CATEGORY_MAP } from '../../templates/AlertTemplates.constants';
import { Messages } from '../CreateAlertFromTemplate.messages';

interface Props {
  selectedTemplate: Template | null;
  templates: Template[];
}

const categoryOf = (template: Template) =>
  TEMPLATE_CATEGORY_MAP[template.category] ?? template.category;

const labelOf = (template: Template) => template.summary || template.name;

const isUnspecified = (template: Template) =>
  template.category === TemplateCategory.UNSPECIFIED;

// Search matches the summary and the machine name.
const filterOptions = createFilterOptions<Template>({
  stringify: (template) => `${template.summary} ${template.name}`,
});

export const TemplateSelectSection: FC<Props> = ({
  selectedTemplate,
  templates,
}) => {
  const { control } = useFormContext();
  // groupBy needs options ordered by group; Unspecified comes last, as in the templates filter.
  const options = useMemo(
    () =>
      [...templates].sort(
        (a, b) =>
          Number(isUnspecified(a)) - Number(isUnspecified(b)) ||
          categoryOf(a).localeCompare(categoryOf(b)) ||
          labelOf(a).localeCompare(labelOf(b))
      ),
    [templates]
  );

  return (
    <Controller
      name="template"
      control={control}
      render={({ field, fieldState: { error } }) => (
        <Autocomplete
          options={options}
          value={selectedTemplate}
          groupBy={categoryOf}
          filterOptions={filterOptions}
          getOptionLabel={labelOf}
          getOptionKey={(option) => option.name}
          isOptionEqualToValue={(option, value) => option.name === value.name}
          onChange={(_, newValue) => {
            field.onChange(newValue?.name ?? '');
          }}
          renderOption={({ key, ...props }, option) => (
            <li key={key} {...props}>
              <Stack minWidth={0}>
                <Stack
                  direction="row"
                  alignItems="center"
                  justifyContent="space-between"
                  gap={1}
                >
                  <Typography variant="body2">{labelOf(option)}</Typography>
                  {isDynamicTemplate(option) && (
                    <Chip
                      size="small"
                      color="info"
                      label={Messages.dynamic}
                      data-testid={`template-option-dynamic-${option.name}`}
                    />
                  )}
                </Stack>
                <Typography
                  variant="caption"
                  color="text.secondary"
                  fontFamily="Roboto Mono, monospace"
                >
                  {option.name}
                </Typography>
              </Stack>
            </li>
          )}
          renderInput={(params) => (
            <TextField
              {...params}
              inputRef={field.ref}
              label={Messages.fields.template}
              placeholder={Messages.templatePlaceholder}
              size="small"
              variant="outlined"
              required
              error={!!error}
              helperText={
                error?.message ??
                (selectedTemplate ? selectedTemplate.name : undefined)
              }
            />
          )}
        />
      )}
    />
  );
};

export default TemplateSelectSection;
