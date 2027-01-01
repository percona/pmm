import {
  MaskingRules,
  TestMaskingRequest,
  TestMaskingResponse,
} from 'types/otel.types';
import { GetSettingsResponse, Settings } from 'types/settings.types';
import { api } from './api';

// Settings > OTEL shows the errors of both calls next to the rules, so the
// global error snackbar is suppressed.
const config = { disableNotifications: true };

export const updateOtelSettings = async (
  otel: MaskingRules
): Promise<Settings> => {
  const res = await api.put<GetSettingsResponse>(
    '/server/settings',
    { otel },
    config
  );
  return res.data.settings;
};

export const testMasking = async (
  payload: TestMaskingRequest
): Promise<TestMaskingResponse> => {
  const res = await api.post<TestMaskingResponse>(
    '/otel:testMasking',
    payload,
    config
  );
  return res.data;
};
