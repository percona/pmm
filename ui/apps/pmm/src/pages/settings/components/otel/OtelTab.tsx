import Alert from '@mui/material/Alert';
import Stack from '@mui/material/Stack';
import { FC } from 'react';
import { Messages } from '../../Settings.messages';
import { MaskingRulesForm } from './MaskingRulesForm';
import { OtelSettingsProps } from './Otel.types';

export const OtelTab: FC<OtelSettingsProps> = ({ settings }) => (
  <Stack gap={3}>
    {settings.otel?.collectorEnabled === false && (
      <Alert severity="info" data-testid="otel-storage-off">
        {Messages.otel.storageOff}
      </Alert>
    )}
    <MaskingRulesForm settings={settings} />
  </Stack>
);
