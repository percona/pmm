import { formControlClasses } from '@mui/material/FormControl';
import Stack from '@mui/material/Stack';
import { TextInput } from '@percona/peak-ui';
import { zodResolver } from '@hookform/resolvers/zod';
import { FC, useEffect, useRef, useState } from 'react';
import { FormProvider, useForm } from 'react-hook-form';
import { enqueueSnackbar } from 'notistack';
import { useUpdateOtelSettings } from 'hooks/api/useOtel';
import { MONO_FONT, PMM_DOCS_MASKING_RULES_URL } from 'lib/constants';
import { MaskingRules } from 'types/otel.types';
import { Messages } from '../../Settings.messages';
import { SettingsFieldLabel } from '../settings-field-label';
import { SettingsSubmitButton } from '../settings-submit-button';
import { createMaskingRulesSchema } from './MaskingRulesForm.schema';
import {
  getChangedRules,
  getRuleError,
  isStillRefused,
  MaskingRulesFormValues,
  Refusal,
  showErrorSnackbar,
  toFormValues,
  toRules,
} from './MaskingRulesForm.utils';
import { MaskingTest } from './MaskingTest';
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
  const refusal = useRef<Refusal>(undefined);
  const stored = useRef(toFormValues(settings.otel));
  const [resolver] = useState(() =>
    zodResolver(createMaskingRulesSchema(() => refusal.current))
  );
  const methods = useForm<MaskingRulesFormValues>({
    resolver,
    defaultValues: toFormValues(settings.otel),
    mode: 'onChange',
  });
  const {
    getValues,
    handleSubmit,
    reset,
    setValue,
    trigger,
    formState: { isSubmitting },
  } = methods;

  // settings that are read again must not replace rules that aren't saved yet
  useEffect(() => {
    const values = getValues();
    const changed = getChangedRules(values, stored.current);
    stored.current = toFormValues(settings.otel);
    reset(stored.current);
    FIELDS.filter(({ name }) => changed[name]).forEach(({ name }) =>
      setValue(name, values[name], { shouldDirty: true, shouldValidate: true })
    );
  }, [settings.otel, getValues, reset, setValue]);

  const onError = (
    error: Error,
    sent: MaskingRules,
    rules: Required<MaskingRules>
  ) => {
    const ruleError = getRuleError(error, sent);
    if (!ruleError) {
      showErrorSnackbar(error);
      return;
    }
    refusal.current = { ...ruleError, rules };
    void trigger();
  };

  // a test that ends late must not hide why the rules in the form can't be saved
  const onTestError = (error: Error, rules: Required<MaskingRules>) => {
    const isRefused =
      refusal.current && isStillRefused(refusal.current, getValues());
    if (!isRefused || !getRuleError(error)) {
      onError(error, rules, rules);
    }
  };

  const onSubmit = async (values: MaskingRulesFormValues) => {
    // a list replaces the stored one, so an unchanged list is not sent
    const changed = getChangedRules(values, stored.current);
    if (Object.keys(changed).length === 0) {
      reset(stored.current);
      return;
    }

    try {
      const saved = await updateOtelSettings(changed);
      stored.current = toFormValues(saved.otel);
      reset(stored.current);
      enqueueSnackbar(Messages.service.success, { variant: 'success' });
    } catch (error) {
      onError(error as Error, changed, toRules(values));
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
        <MaskingTest onError={onTestError} />
        <SettingsSubmitButton testId="masking-rules-button" />
      </Stack>
    </FormProvider>
  );
};
