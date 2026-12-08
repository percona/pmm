import { z } from 'zod';
import {
  FilterType,
  ParamDefinition,
  ParamType,
  Severity,
  Template,
} from 'types/alert-templates.types';
import { Messages } from './CreateAlertFromTemplate.messages';
import { getIntervalError, isDuration } from './CreateAlertFromTemplate.utils';
import { durationToSeconds } from 'utils/alert-templates.utils';

const { required, invalidDuration, pendingBelowInterval, min, max } =
  Messages.validation;

const pendingPeriod = z.string().refine(
  (value) => {
    const seconds = durationToSeconds(value.trim());
    return isDuration(value) && !Number.isNaN(seconds) && seconds > 0;
  },
  { message: invalidDuration }
);

// Mirrors Grafana's evaluation-interval validation (see getIntervalError).
const evaluationInterval = z.string().superRefine((value, ctx) => {
  const error = getIntervalError(value);
  if (error) {
    ctx.addIssue({ code: z.ZodIssueCode.custom, message: error });
  }
});

export const createRuleSchema = z.object({
  template: z.string().min(1, { message: required }),
  name: z.string().trim().min(1, { message: required }),
  severity: z.nativeEnum(Severity),
  pendingPeriod,
  folderUid: z.string().min(1, { message: required }),
  group: z.string().trim().min(1, { message: required }),
  interval: evaluationInterval,
  filters: z.array(
    z.object({
      type: z.nativeEnum(FilterType),
      label: z.string(),
      regexp: z.string(),
    })
  ),
  params: z.record(z.string(), z.union([z.number(), z.boolean(), z.string()])),
});

// Float inputs bind strings; an empty or non-numeric value counts as missing.
const floatParam = (param: ParamDefinition) =>
  z.union([z.number(), z.string()]).superRefine((raw, ctx) => {
    const value = typeof raw === 'number' ? raw : Number(raw);
    if ((typeof raw === 'string' && raw.trim() === '') || Number.isNaN(value)) {
      ctx.addIssue({ code: 'custom', message: required });
      return;
    }
    if (param.float?.min !== undefined && value < param.float.min) {
      ctx.addIssue({ code: 'custom', message: min(param.float.min) });
    }
    if (param.float?.max !== undefined && value > param.float.max) {
      ctx.addIssue({ code: 'custom', message: max(param.float.max) });
    }
  });

const paramSchema = (param: ParamDefinition) => {
  switch (param.type) {
    case ParamType.FLOAT:
      return floatParam(param);
    case ParamType.BOOL:
      return z.boolean();
    case ParamType.STRING:
      return z.string().trim().min(1, { message: required });
    default:
      return z.union([z.number(), z.boolean(), z.string()]);
  }
};

// The form schema with the chosen template's params (required, floats within their
// range) and a pending period no shorter than the evaluation interval, as Grafana requires.
export const buildCreateRuleSchema = (template: Template | null) =>
  createRuleSchema
    .extend({
      params: z.object(
        Object.fromEntries(
          (template?.params ?? []).map((param) => [
            param.name,
            paramSchema(param),
          ])
        )
      ),
    })
    .superRefine((values, ctx) => {
      const pending = durationToSeconds(values.pendingPeriod);
      const interval = durationToSeconds(values.interval);
      if (pending > 0 && interval > 0 && pending < interval) {
        ctx.addIssue({
          code: 'custom',
          path: ['pendingPeriod'],
          message: pendingBelowInterval(values.interval),
        });
      }
    });
