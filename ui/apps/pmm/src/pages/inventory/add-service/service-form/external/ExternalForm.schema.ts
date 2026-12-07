import { z } from 'zod';
import { Messages as FormMessages } from '../ServiceForm.messages';
import {
  commonOptionsSchema,
  labelsSchema,
  optionalNodeSchema,
  requireWhen,
} from '../ServiceForm.schema';
import { isValidPort } from '../ServiceForm.utils';
import { MetricsParameters, Scheme } from './ExternalForm.types';
import { getExternalUrlError } from './ExternalForm.utils';

const isParsed = (values: { metricsParameters: MetricsParameters }) =>
  values.metricsParameters === MetricsParameters.parsed;

// Only the fields of the chosen way of entering the endpoint are shown and checked;
// on a picked node the hostname is not used, so the service name cannot default to it.
export const externalSchema = z
  .object({
    serviceName: z.string(),
    group: z.string(),
    metricsParameters: z.enum(MetricsParameters),
    url: z.string(),
    scheme: z.enum(Scheme),
    address: z.string(),
    metricsPath: z.string(),
    port: z.string(),
    username: z.string(),
    password: z.string(),
    ...optionalNodeSchema.shape,
    ...labelsSchema.shape,
    ...commonOptionsSchema.shape,
  })
  .superRefine(
    requireWhen((values) => isParsed(values), 'url', getExternalUrlError)
  )
  .superRefine(
    requireWhen((values) => !isParsed(values) && !values.nodeId, 'address')
  )
  .superRefine(requireWhen((values) => !!values.nodeId, 'serviceName'))
  .superRefine((values, ctx) => {
    if (!isParsed(values) && !isValidPort(values.port)) {
      ctx.addIssue({
        code: 'custom',
        message: FormMessages.validation.port,
        path: ['port'],
      });
    }
  });
