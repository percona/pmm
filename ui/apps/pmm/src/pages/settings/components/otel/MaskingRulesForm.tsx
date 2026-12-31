import { formControlClasses } from '@mui/material/FormControl';
import Stack from '@mui/material/Stack';
import { TextInput } from '@percona/peak-ui';
import { zodResolver } from '@hookform/resolvers/zod';
import { FC, useEffect } from 'react';
import { FormProvider, useForm } from 'react-hook-form';
import { enqueueSnackbar } from 'notistack';
import { useUpdateOtelSettings } from 'hooks/api/useOtel';
import { PMM_DOCS_MASKING_RULES_URL } from 'lib/constants';
import { MaskingRules } from 'types/otel.types';
import { Messages } from '../../Settings.messages';
import { SettingsFieldLabel } from '../settings-field-label';
import { SettingsSubmitButton } from '../settings-submit-button';
import { maskingRulesSchema } from './MaskingRulesForm.schema';
import {
  MaskingRulesFormValues,
  showError,
  toFormValues,
  toRules,
} from './MaskingRulesForm.utils';
import { MaskingTest } from './MaskingTest';
import { MONO_FONT } from './Otel.constants';
import { OtelSettingsProps } from './Otel.types';

const m = Messages.otel;

const FIELDS = [
  {
    name: 'maskNames',
    otherName: 'maskPatterns',
    label: m.namesLabel,
    helperText: m.namesHelper,
    placeholder: 'badge_no',
    testId: 'mask-names-input',
  },
  {
    name: 'maskPatterns',
    otherName: 'maskNames',
    label: m.patternsLabel,
    helperText: m.patternsHelper,
    placeholder: 'EMP-[0-9]{6}',
    testId: 'mask-patterns-input',
  },
] as const;

export const MaskingRulesForm: FC<OtelSettingsProps> = ({ settings }) => {
  const { mutateAsync: updateOtelSettings } = useUpdateOtelSettings();
  const methods = useForm<MaskingRulesFormValues>({
    resolver: zodResolver(maskingRulesSchema),
    defaultValues: toFormValues(settings.otel),
    mode: 'onChange',
  });
  const {
    handleSubmit,
    reset,
    setError,
    formState: { dirtyFields, isSubmitting },
  } = methods;

  useEffect(() => {
    reset(toFormValues(settings.otel), { keepDirtyValues: true });
  }, [settings.otel, reset]);

  const onSubmit = async (values: MaskingRulesFormValues) => {
    // a list replaces the stored one, so an unchanged list is not sent
    const rules = toRules(values);
    const changed: MaskingRules = {
      ...(dirtyFields.maskNames && { maskNames: rules.maskNames }),
      ...(dirtyFields.maskPatterns && { maskPatterns: rules.maskPatterns }),
    };

    try {
      const saved = await updateOtelSettings(changed);
      reset(toFormValues(saved.otel));
      enqueueSnackbar(Messages.service.success, { variant: 'success' });
    } catch (error) {
      showError(error as Error, changed, setError);
    }
  };

  return (
    <FormProvider {...methods}>
      <Stack
        component="form"
        onSubmit={handleSubmit(onSubmit)}
        gap={3}
        sx={{ [`.${formControlClasses.root}`]: { margin: 0 } }}
      >
        <SettingsFieldLabel
          label={m.rulesLabel}
          description={m.rulesDescription}
          readMoreLink={PMM_DOCS_MASKING_RULES_URL}
          data-testid="masking-rules-label"
        />
        <Stack direction={{ xs: 'column', md: 'row' }} gap={3}>
          {FIELDS.map(
            ({ name, otherName, label, helperText, placeholder, testId }) => (
              <TextInput<MaskingRulesFormValues>
                key={name}
                name={name}
                label={label}
                // the limit of rules counts both lists
                controllerProps={{ rules: { deps: otherName } }}
                textFieldProps={{
                  multiline: true,
                  minRows: 6,
                  maxRows: 16,
                  fullWidth: true,
                  disabled: isSubmitting,
                  helperText,
                  placeholder,
                  slotProps: {
                    htmlInput: {
                      'data-testid': testId,
                      spellCheck: false,
                      sx: { fontFamily: MONO_FONT },
                    },
                  },
                }}
              />
            )
          )}
        </Stack>
        <MaskingTest />
        <SettingsSubmitButton testId="masking-rules-button" />
      </Stack>
    </FormProvider>
  );
};
