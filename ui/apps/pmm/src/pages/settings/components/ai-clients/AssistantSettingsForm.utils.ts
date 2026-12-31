import type {
  AssistantSettings,
  ChangeAssistantSettingsPayload,
} from 'types/assistant.types';
import {
  isTicketUrlTemplate,
  parseHttpUrl,
} from 'webmcp/assistant/export/ticketUrl';
import { z } from 'zod';
import { Messages } from './AssistantSettingsForm.messages';

// A select shows its label over an empty value, so the provider's default has a name in the form.
export const REASONING_EFFORTS = ['default', 'low', 'medium', 'high'] as const;

// What PMM Server takes.
const MAX_TICKET_URL = 2048;

const isTokenLimit = (value: string) =>
  value === '' || (/^\d+$/.test(value) && Number.isSafeInteger(Number(value)));

export const assistantSettingsSchema = z
  .object({
    enabled: z.boolean(),
    baseUrl: z
      .string()
      .trim()
      .refine((value) => value === '' || parseHttpUrl(value), {
        message: Messages.baseUrlInvalid,
      }),
    model: z.string().trim(),
    reasoningEffort: z.enum(REASONING_EFFORTS),
    apiKey: z.string().trim(),
    ticketUrlTemplate: z
      .string()
      .trim()
      .max(MAX_TICKET_URL, Messages.ticketUrlTooLong(MAX_TICKET_URL))
      .refine((value) => value === '' || isTicketUrlTemplate(value), {
        message: Messages.ticketUrlInvalid,
      }),
    dailyTokenLimit: z
      .string()
      .trim()
      .refine(isTokenLimit, { message: Messages.dailyTokenLimitInvalid }),
    enforceDailyTokenLimit: z.boolean(),
  })
  .superRefine((values, ctx) => {
    for (const name of ['baseUrl', 'model'] as const) {
      if (values.enabled && values[name] === '') {
        ctx.addIssue({
          code: 'custom',
          path: [name],
          message: Messages.requiredWhenOn,
        });
      }
    }
  });

export type AssistantSettingsFormValues = z.infer<
  typeof assistantSettingsSchema
>;

export const toFormValues = (
  settings: AssistantSettings
): AssistantSettingsFormValues => ({
  enabled: settings.enabled,
  baseUrl: settings.baseUrl,
  model: settings.model,
  reasoningEffort: settings.reasoningEffort || 'default',
  apiKey: '',
  ticketUrlTemplate: settings.ticketUrlTemplate,
  dailyTokenLimit: settings.dailyTokenLimit
    ? String(settings.dailyTokenLimit)
    : '',
  enforceDailyTokenLimit: settings.enforceDailyTokenLimit,
});

export const toPayload = ({
  reasoningEffort,
  apiKey,
  dailyTokenLimit,
  ...values
}: AssistantSettingsFormValues): ChangeAssistantSettingsPayload => ({
  ...values,
  reasoningEffort: reasoningEffort === 'default' ? '' : reasoningEffort,
  dailyTokenLimit: Number(dailyTokenLimit),
  // An empty key would remove the stored one.
  ...(apiKey && { apiKey }),
});

// PMM Server applies the same rule: a stored key never goes to another scheme, host or port.
export const isOtherOrigin = (storedUrl: string, draftUrl: string) =>
  parseHttpUrl(storedUrl)?.origin !== parseHttpUrl(draftUrl.trim())?.origin;
