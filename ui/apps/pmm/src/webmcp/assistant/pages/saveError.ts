import { HttpStatusCode, isAxiosError } from 'axios';
import type { ApiErrorResponse } from 'types/api.types';
import { statusOf } from '../history/createChatSaver';
import { Messages } from './pages.messages';

export const isConflict = (error: unknown) =>
  statusOf(error) === HttpStatusCode.Conflict;

// Why PMM Server refused a page, in its words.
export const saveReason = (error: unknown) =>
  (isAxiosError<ApiErrorResponse>(error) && error.response?.data?.message) ||
  (error instanceof Error ? error.message : String(error));

export const saveError = (error: unknown) =>
  isConflict(error)
    ? Messages.changedMeanwhile
    : Messages.notSaved(saveReason(error));
