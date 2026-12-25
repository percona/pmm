import { z } from 'zod';
import {
  commonOptionsSchema,
  labelsSchema,
  optionalNodeSchema,
  portText,
  requireWhen,
} from '../ServiceForm.schema';

// On a picked node the hostname is not used, so the service name cannot default to it.
export const haproxySchema = z
  .object({
    serviceName: z.string(),
    address: z.string(),
    port: portText,
    username: z.string(),
    password: z.string(),
    ...optionalNodeSchema.shape,
    ...labelsSchema.shape,
    ...commonOptionsSchema.shape,
  })
  .superRefine(requireWhen((values) => !values.nodeId, 'address'))
  .superRefine(requireWhen((values) => !!values.nodeId, 'serviceName'));
