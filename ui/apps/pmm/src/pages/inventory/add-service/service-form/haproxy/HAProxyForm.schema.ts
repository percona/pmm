import { z } from 'zod';
import {
  commonOptionsSchema,
  labelsSchema,
  optionalNodeSchema,
  portText,
  requiredText,
} from '../ServiceForm.schema';

export const haproxySchema = z.object({
  serviceName: z.string(),
  address: requiredText,
  port: portText,
  username: z.string(),
  password: z.string(),
  ...optionalNodeSchema.shape,
  ...labelsSchema.shape,
  ...commonOptionsSchema.shape,
});
