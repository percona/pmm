import type {
  AssistantSettings,
  ChangeAssistantSettingsPayload,
} from 'types/assistant.types';
import { z } from 'zod';
import { Messages } from './AssistantSettingsForm.messages';

// A select shows its label over an empty value, so the provider's default has a name in the form.
export const REASONING_EFFORTS = ['default', 'low', 'medium', 'high'] as const;

const parseHttpUrl = (value: string) => {
  try {
    const url = new URL(value);
    return url.protocol === 'https:' || url.protocol === 'http:' ? url : null;
  } catch {
    return null;
  }
};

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
});

export const toPayload = ({
  reasoningEffort,
  apiKey,
  ...values
}: AssistantSettingsFormValues): ChangeAssistantSettingsPayload => ({
  ...values,
  reasoningEffort: reasoningEffort === 'default' ? '' : reasoningEffort,
  // An empty key would remove the stored one.
  ...(apiKey && { apiKey }),
});

// PMM Server applies the same rule: a stored key never goes to another scheme, host or port.
export const isOtherOrigin = (storedUrl: string, draftUrl: string) =>
  parseHttpUrl(storedUrl)?.origin !== parseHttpUrl(draftUrl.trim())?.origin;
