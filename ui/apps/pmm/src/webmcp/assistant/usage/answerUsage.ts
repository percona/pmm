import { z } from 'zod';

// What the requests of one answer took, as the provider counted it.
export interface AnswerUsage {
  // With the cached ones.
  inputTokens: number;
  cachedTokens: number;
  outputTokens: number;
  // In USD; missing unless the provider sent one for every request.
  cost?: number;
}

const amount = z.number().finite().nonnegative();
const sentAmount = amount.optional().catch(undefined);

const responseUsageSchema = z.object({
  prompt_tokens: sentAmount,
  completion_tokens: sentAmount,
  prompt_tokens_details: z
    .object({ cached_tokens: sentAmount })
    .optional()
    .catch(undefined),
  cost: sentAmount,
});

// The usage that a provider sent with one response; undefined without any tokens that make sense.
export const parseResponseUsage = (usage: unknown): AnswerUsage | undefined => {
  const { data } = responseUsageSchema.safeParse(usage);
  if (
    data?.prompt_tokens === undefined &&
    data?.completion_tokens === undefined
  ) {
    return undefined;
  }
  const inputTokens = data.prompt_tokens ?? 0;
  return {
    inputTokens,
    cachedTokens: Math.min(
      data.prompt_tokens_details?.cached_tokens ?? 0,
      inputTokens
    ),
    outputTokens: data.completion_tokens ?? 0,
    cost: data.cost,
  };
};

const sum = (values: number[]) =>
  values.reduce((total, value) => total + value, 0);

// Adds up the responses of an answer; undefined stands for one without usage.
export const sumUsage = (
  responses: (AnswerUsage | undefined)[]
): AnswerUsage | undefined => {
  const known = responses.filter((response) => response !== undefined);
  if (known.length === 0) {
    return undefined;
  }
  const costs = known.flatMap(({ cost }) => (cost === undefined ? [] : [cost]));
  return {
    inputTokens: sum(known.map(({ inputTokens }) => inputTokens)),
    cachedTokens: sum(known.map(({ cachedTokens }) => cachedTokens)),
    outputTokens: sum(known.map(({ outputTokens }) => outputTokens)),
    cost: costs.length === responses.length ? sum(costs) : undefined,
  };
};

// As it is saved with a chat.
export const answerUsageSchema: z.ZodType<AnswerUsage> = z.object({
  inputTokens: amount,
  cachedTokens: amount,
  outputTokens: amount,
  cost: amount.optional(),
});
