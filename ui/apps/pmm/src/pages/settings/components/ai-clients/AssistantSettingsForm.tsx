import { zodResolver } from '@hookform/resolvers/zod';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import { formControlClasses } from '@mui/material/FormControl';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { SelectInput, SwitchInput, TextInput } from '@percona/peak-ui';
import { SecretField } from 'components/secret-field';
import {
  useChangeAssistantSettings,
  useTestAssistantConnection,
} from 'hooks/api/useAssistant';
import { enqueueSnackbar } from 'notistack';
import { type FC, useEffect } from 'react';
import { FormProvider, useForm } from 'react-hook-form';
import type { AssistantSettings } from 'types/assistant.types';
import { Messages } from './AssistantSettingsForm.messages';
import {
  type AssistantSettingsFormValues,
  assistantSettingsSchema,
  isOtherOrigin,
  REASONING_EFFORTS,
  toFormValues,
  toPayload,
} from './AssistantSettingsForm.utils';

export const AssistantSettingsForm: FC<{ settings: AssistantSettings }> = ({
  settings,
}) => {
  const { mutate: changeSettings, isPending: isChanging } =
    useChangeAssistantSettings();
  const {
    mutate: testConnection,
    data: testResult,
    isPending: isTesting,
    reset: resetTest,
  } = useTestAssistantConnection();
  const methods = useForm<AssistantSettingsFormValues>({
    resolver: zodResolver(assistantSettingsSchema),
    defaultValues: toFormValues(settings),
    mode: 'onChange',
  });
  const {
    handleSubmit,
    reset,
    watch,
    formState: { isDirty, isValid },
  } = methods;

  useEffect(() => {
    // Removing the key keeps what was typed into the other fields.
    reset(toFormValues(settings), { keepDirtyValues: true });
  }, [settings, reset]);

  const onSubmit = (values: AssistantSettingsFormValues) => {
    resetTest();
    changeSettings(toPayload(values), {
      onSuccess: (saved) => {
        reset(toFormValues(saved));
        enqueueSnackbar(Messages.saved, { variant: 'success' });
      },
    });
  };

  const onRemoveKey = () => {
    resetTest();
    changeSettings(
      { apiKey: '' },
      {
        onSuccess: () =>
          enqueueSnackbar(Messages.keyRemoved, { variant: 'success' }),
      }
    );
  };

  const willRemoveKey =
    settings.apiKeySet && isOtherOrigin(settings.baseUrl, watch('baseUrl'));
  const apiKeyHelp = willRemoveKey
    ? Messages.apiKeyWillBeRemoved
    : settings.apiKeySet
      ? Messages.apiKeyStored
      : Messages.apiKeyHelp;

  return (
    <FormProvider {...methods}>
      <Stack
        component="form"
        noValidate
        onSubmit={handleSubmit(onSubmit)}
        gap={2}
        sx={{ [`.${formControlClasses.root}`]: { margin: 0 } }}
        data-testid="assistant-settings-form"
      >
        <SwitchInput name="enabled" label={Messages.enabled} />
        <TextInput
          name="baseUrl"
          label={Messages.baseUrl}
          textFieldProps={{
            helperText: Messages.baseUrlHelp,
          }}
        />
        <Stack gap={1}>
          <SecretField
            name="apiKey"
            label={Messages.apiKey}
            testId="assistant-api-key"
            helperText={apiKeyHelp}
          />
          {settings.apiKeySet && (
            <Button
              size="small"
              color="error"
              onClick={onRemoveKey}
              disabled={isChanging}
              data-testid="assistant-remove-key"
              sx={{ alignSelf: 'flex-start' }}
            >
              {Messages.removeKey}
            </Button>
          )}
        </Stack>
        <TextInput
          name="model"
          label={Messages.model}
          textFieldProps={{
            helperText: Messages.modelHelp,
          }}
        />
        <SelectInput name="reasoningEffort" label={Messages.reasoningEffort}>
          {REASONING_EFFORTS.map((effort) => (
            <MenuItem key={effort} value={effort}>
              {Messages.reasoningEfforts[effort]}
            </MenuItem>
          ))}
        </SelectInput>
        <TextInput
          name="ticketUrlTemplate"
          label={Messages.ticketUrl}
          textFieldProps={{
            helperText: Messages.ticketUrlHelp,
            slotProps: { formHelperText: { sx: { overflowWrap: 'anywhere' } } },
          }}
        />
        <TextInput
          name="dailyTokenLimit"
          label={Messages.dailyTokenLimit}
          textFieldProps={{
            helperText: Messages.dailyTokenLimitHelp,
            // A number field would empty itself on a wrong value, and that turns the limit off.
            slotProps: { htmlInput: { inputMode: 'numeric' } },
          }}
        />
        <SwitchInput
          name="enforceDailyTokenLimit"
          label={Messages.enforceDailyTokenLimit}
          labelCaption={Messages.enforceDailyTokenLimitHelp}
          switchFieldProps={{ disabled: !Number(watch('dailyTokenLimit')) }}
        />

        <Stack direction="row" gap={2} alignItems="center">
          <Button
            type="submit"
            variant="contained"
            disabled={!isDirty || !isValid || isChanging}
            data-testid="assistant-save"
          >
            {Messages.save}
          </Button>
          <Button
            variant="outlined"
            onClick={() => testConnection()}
            disabled={
              isDirty || isTesting || !settings.baseUrl || !settings.model
            }
            data-testid="assistant-test"
          >
            {isTesting ? Messages.testing : Messages.test}
          </Button>
          {isDirty && (
            <Typography variant="body2" color="text.secondary">
              {Messages.testSaveFirst}
            </Typography>
          )}
        </Stack>
        {testResult && !isTesting && (
          <Alert
            severity={testResult.ok ? 'success' : 'error'}
            data-testid="assistant-test-result"
          >
            {testResult.ok ? Messages.testOk : testResult.reason}
          </Alert>
        )}
      </Stack>
    </FormProvider>
  );
};
