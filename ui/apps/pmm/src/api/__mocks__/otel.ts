import {
  MaskingRules,
  TestMaskingRequest,
  TestMaskingResponse,
} from 'types/otel.types';
import { Settings } from 'types/settings.types';
import { SETTINGS_MOCK } from './settings';

export const updateOtelSettings = vi.fn<
  (otel: MaskingRules) => Promise<Settings>
>(async () => SETTINGS_MOCK);

export const testMasking = vi.fn<
  (payload: TestMaskingRequest) => Promise<TestMaskingResponse>
>(async ({ text }) => ({ text }));
