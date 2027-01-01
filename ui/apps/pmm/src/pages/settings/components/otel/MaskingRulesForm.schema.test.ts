import { maskingRulesSchema } from './MaskingRulesForm.schema';

const errorsFor = (values: { maskNames?: string; maskPatterns?: string }) => {
  const result = maskingRulesSchema.safeParse({
    maskNames: '',
    maskPatterns: '',
    ...values,
  });
  return Object.fromEntries(
    result.error?.issues.map(({ path, message }) => [path[0], message]) ?? []
  );
};

const lines = (count: number) =>
  Array.from({ length: count }, (_, i) => `rule_${i}`).join('\n');

describe('maskingRulesSchema', () => {
  it.each([
    ['no rules', {}],
    [
      'blank lines and blanks around a name',
      { maskNames: '\n  badge.no-1 \n' },
    ],
    ['a pattern with blanks', { maskPatterns: 'EMP [0-9]{6} ' }],
    ['a pattern the server refuses', { maskPatterns: 'EMP-(' }],
    ['500 characters outside the BMP', { maskPatterns: '😀'.repeat(500) }],
    ['50 rules', { maskNames: lines(25), maskPatterns: lines(25) }],
    [
      '50 rules and a repeated one',
      { maskNames: `${lines(50)}\nrule_0`, maskPatterns: '' },
    ],
  ])('accepts %s', (_, values) => {
    expect(errorsFor(values)).toEqual({});
  });

  it.each(['a', 'badge no', 'badge_nö', 'a'.repeat(65)])(
    'refuses the name "%s"',
    (name) => {
      expect(errorsFor({ maskNames: `badge_no\n${name}` })).toEqual({
        maskNames: expect.stringContaining(`"${name.slice(0, 50)}`),
      });
    }
  );

  it('refuses a pattern of more than 500 characters', () => {
    expect(errorsFor({ maskPatterns: 'a'.repeat(501) })).toEqual({
      maskPatterns: 'Enter up to 500 characters per pattern',
    });
  });

  it('refuses more than 50 rules, at both fields', () => {
    const message = 'Enter up to 50 names and patterns together';

    expect(
      errorsFor({ maskNames: lines(25), maskPatterns: lines(26) })
    ).toEqual({ maskNames: message, maskPatterns: message });
  });
});
