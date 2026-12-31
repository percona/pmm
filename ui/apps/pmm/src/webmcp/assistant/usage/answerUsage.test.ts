import { describe, expect, it } from 'vitest';
import { parseResponseUsage, sumUsage } from './answerUsage';

describe('parseResponseUsage', () => {
  it('reads the numbers of a provider', () => {
    expect(
      parseResponseUsage({
        prompt_tokens: 1000,
        completion_tokens: 50,
        total_tokens: 1050,
        prompt_tokens_details: { cached_tokens: 800, audio_tokens: 0 },
        cost: 0.0012,
      })
    ).toEqual({
      inputTokens: 1000,
      cachedTokens: 800,
      outputTokens: 50,
      cost: 0.0012,
    });
  });

  it.each([
    [
      'without details and cost',
      { prompt_tokens: 10, completion_tokens: 5 },
      { inputTokens: 10, cachedTokens: 0, outputTokens: 5, cost: undefined },
    ],
    [
      'with details and a cost that make no sense',
      {
        prompt_tokens: 10,
        completion_tokens: 5,
        prompt_tokens_details: { cached_tokens: -1 },
        cost: '0.01',
      },
      { inputTokens: 10, cachedTokens: 0, outputTokens: 5, cost: undefined },
    ],
    [
      'with more cached tokens than input',
      {
        prompt_tokens: 10,
        completion_tokens: 5,
        prompt_tokens_details: { cached_tokens: 11 },
        cost: -1,
      },
      { inputTokens: 10, cachedTokens: 10, outputTokens: 5, cost: undefined },
    ],
    [
      'with only one count',
      {
        prompt_tokens: Infinity,
        completion_tokens: 5,
        prompt_tokens_details: null,
        cost: 0,
      },
      { inputTokens: 0, cachedTokens: 0, outputTokens: 5, cost: 0 },
    ],
  ])('takes usage %s', (_name, sent, usage) => {
    expect(parseResponseUsage(sent)).toEqual(usage);
  });

  it.each([
    undefined,
    null,
    'many',
    [],
    {},
    { prompt_tokens: -1, completion_tokens: NaN },
    { prompt_tokens: '10', cost: 1 },
  ])('ignores %j', (sent) => {
    expect(parseResponseUsage(sent)).toBeUndefined();
  });
});

describe('sumUsage', () => {
  const one = { inputTokens: 10, cachedTokens: 4, outputTokens: 2, cost: 0.5 };
  const { cost: _, ...withoutCost } = one;

  it('adds up the responses', () => {
    expect(sumUsage([one, { ...one, cost: 0 }])).toEqual({
      inputTokens: 20,
      cachedTokens: 8,
      outputTokens: 4,
      cost: 0.5,
    });
  });

  it.each([
    ['a response without a cost', withoutCost, 20],
    ['a response without usage', undefined, 10],
  ])('knows no cost with %s', (_name, other, inputTokens) => {
    expect(sumUsage([one, other])).toEqual(
      expect.objectContaining({ inputTokens, cost: undefined })
    );
  });

  it('is unknown when no response has any', () => {
    expect(sumUsage([])).toBeUndefined();
    expect(sumUsage([undefined, undefined])).toBeUndefined();
  });
});
