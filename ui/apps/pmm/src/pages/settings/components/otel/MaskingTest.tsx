import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { FC, useState } from 'react';
import { useFormContext } from 'react-hook-form';
import { useTestMasking } from 'hooks/api/useOtel';
import { MaskingRules } from 'types/otel.types';
import { Messages } from '../../Settings.messages';
import { SettingsFieldLabel } from '../settings-field-label';
import { MaskingRulesFormValues, toRules } from './MaskingRulesForm.utils';
import { MONO_FONT } from './Otel.constants';

const m = Messages.otel;

interface Props {
  onError: (
    error: Error,
    sent: MaskingRules,
    rules: Required<MaskingRules>
  ) => void;
}

export const MaskingTest: FC<Props> = ({ onError }) => {
  const [text, setText] = useState('');
  const { mutate: testMasking, data, variables, isPending } = useTestMasking();
  const {
    watch,
    formState: { isValid },
  } = useFormContext<MaskingRulesFormValues>();

  const rules = toRules(watch());
  const request = { text, ...rules };
  // an answer belongs to the sample and the rules it was asked for
  const isCurrent = JSON.stringify(variables) === JSON.stringify(request);

  const onTest = () =>
    testMasking(request, {
      onError: (error) => onError(error, rules, rules),
    });

  return (
    <Stack gap={2} alignItems="flex-start" data-testid="masking-test">
      <SettingsFieldLabel
        label={m.testLabel}
        description={m.testDescription}
        data-testid="masking-test-label"
      />
      <TextField
        label={m.sampleLabel}
        value={text}
        onChange={(event) => setText(event.target.value)}
        helperText={m.sampleHelper}
        placeholder="checked in EMP-123456"
        multiline
        minRows={3}
        maxRows={12}
        fullWidth
        size="small"
        slotProps={{
          inputLabel: { shrink: true },
          htmlInput: {
            'data-testid': 'masking-test-input',
            spellCheck: false,
            sx: { fontFamily: MONO_FONT },
          },
        }}
      />
      <Button
        variant="outlined"
        onClick={onTest}
        disabled={!text.trim() || !isValid || isPending}
        data-testid="masking-test-button"
      >
        {isPending ? m.testPending : m.test}
      </Button>
      <Box role="status" sx={{ width: '100%' }}>
        {data && isCurrent && (
          <Stack gap={0.5} data-testid="masking-test-result">
            <Typography variant="body2" color="text.secondary">
              {data.text === text ? m.nothingMasked : m.storedAs}
            </Typography>
            <Typography
              variant="body2"
              sx={{
                fontFamily: MONO_FONT,
                whiteSpace: 'pre-wrap',
                overflowWrap: 'anywhere',
              }}
            >
              {data.text}
            </Typography>
          </Stack>
        )}
      </Box>
    </Stack>
  );
};
