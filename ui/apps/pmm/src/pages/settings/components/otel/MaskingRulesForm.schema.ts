import { z } from 'zod';
import { Messages } from '../../Settings.messages';
import { MAX_PATTERN_LENGTH, MAX_RULES, NAME_REGEX } from './Otel.constants';
import { isStillRefused, Refusal, toRules } from './MaskingRulesForm.utils';

const { validation } = Messages.otel;

export const maskingRulesSchema = z
  .object({ maskNames: z.string(), maskPatterns: z.string() })
  .superRefine((values, ctx) => {
    const { maskNames, maskPatterns } = toRules(values);
    const addIssue = (field: keyof typeof values, message: string) =>
      ctx.addIssue({ code: 'custom', path: [field], message });

    const badName = maskNames.values.find((name) => !NAME_REGEX.test(name));
    if (badName !== undefined) {
      addIssue('maskNames', validation.name(badName));
    }

    // the server counts characters, `length` counts UTF-16 units
    if (maskPatterns.values.some((p) => [...p].length > MAX_PATTERN_LENGTH)) {
      addIssue('maskPatterns', validation.patternLength(MAX_PATTERN_LENGTH));
    }

    if (maskNames.values.length + maskPatterns.values.length > MAX_RULES) {
      addIssue('maskNames', validation.maxRules(MAX_RULES));
      addIssue('maskPatterns', validation.maxRules(MAX_RULES));
    }
  });

/** Adds the last refusal of the server, for as long as it is about the rules in the form. */
export const createMaskingRulesSchema = (
  getRefusal: () => Refusal | undefined
) =>
  maskingRulesSchema.superRefine((values, ctx) => {
    const refusal = getRefusal();
    if (refusal && isStillRefused(refusal, values)) {
      ctx.addIssue({
        code: 'custom',
        path: [refusal.field],
        message: refusal.message,
      });
    }
  });
