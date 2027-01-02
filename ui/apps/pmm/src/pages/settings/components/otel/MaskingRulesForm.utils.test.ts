import { AxiosError, AxiosHeaders, HttpStatusCode } from 'axios';
import {
  getChangedRules,
  getRuleError,
  toFormValues,
  toRules,
} from './MaskingRulesForm.utils';

const refusal = (message: string, status = HttpStatusCode.BadRequest) => {
  const config = { headers: new AxiosHeaders() };
  return new AxiosError('failed', undefined, config, undefined, {
    data: { message },
    status,
    statusText: '',
    headers: {},
    config,
  });
};

describe('toFormValues', () => {
  it('shows one rule per line', () => {
    expect(
      toFormValues({ maskNames: ['a1', 'b1'], maskPatterns: ['EMP', 'X Y '] })
    ).toEqual({ maskNames: 'a1\nb1', maskPatterns: 'EMP\nX Y ' });
  });

  it('shows no rules for settings without them', () => {
    expect(toFormValues(undefined)).toEqual({
      maskNames: '',
      maskPatterns: '',
    });
  });

  it('keeps a pattern with a line break on one line', () => {
    expect(toFormValues({ maskPatterns: ['a\r\nb'] }).maskPatterns).toBe(
      String.raw`a\r\nb`
    );
  });

  it.each([
    ['inside a quoted text', '\\Qa.\nb\\E+', String.raw`\Qa.\E\n\Qb\E+`],
    ['in a quoted text without an end', '\\Qa\n', String.raw`\Qa\E\n\Q`],
    ['behind a quoted text', '\\Qa\\E\nb', String.raw`\Qa\E\nb`],
    ['behind a backslash', 'a\\\nb', String.raw`a\nb`],
    ['behind a literal backslash and Q', '\\\\Qa\nb', String.raw`\\Qa\nb`],
  ])('keeps the meaning of a line break %s', (_, pattern, shown) => {
    expect(toFormValues({ maskPatterns: [pattern] }).maskPatterns).toBe(shown);
  });
});

describe('toRules', () => {
  it('drops empty lines and repeated rules, and cuts blanks around names', () => {
    expect(
      toRules({ maskNames: ' badge_no \n\n\t\nbadge_no', maskPatterns: '' })
    ).toEqual({
      maskNames: { values: ['badge_no'] },
      maskPatterns: { values: [] },
    });
  });

  it('keeps a pattern as it is typed', () => {
    expect(
      toRules({ maskNames: '', maskPatterns: ' EMP [0-9]+ \n \nX' })
        .maskPatterns
    ).toEqual({ values: [' EMP [0-9]+ ', 'X'] });
  });
});

describe('getChangedRules', () => {
  const stored = { maskNames: 'a1\nb1', maskPatterns: 'EMP' };

  it('finds no change in empty lines and blanks around names', () => {
    expect(
      getChangedRules(
        { maskNames: ' a1\n\nb1\n', maskPatterns: '\nEMP\n' },
        stored
      )
    ).toEqual({});
  });

  it('returns only the changed list', () => {
    expect(getChangedRules({ ...stored, maskNames: '' }, stored)).toEqual({
      maskNames: { values: [] },
    });
    expect(
      getChangedRules({ ...stored, maskPatterns: 'EMP ' }, stored)
    ).toEqual({ maskPatterns: { values: ['EMP '] } });
  });
});

describe('getRuleError', () => {
  it.each([
    ['maskNames', "name 'a': should be 2 to 64 letters"],
    ['maskPatterns', "pattern 'EMP-(': missing closing )"],
    ['maskPatterns', 'patterns together: expression too large'],
    ['maskPatterns', "pattern 'name 'x': y': missing closing )"],
  ])('finds the field %s of: %s', (field, reason) => {
    expect(
      getRuleError(refusal(`Invalid argument: otel mask rules: ${reason}.`))
    ).toEqual({ field, message: reason, lists: [field] });
  });

  it('shows a reason for both lists at the changed one', () => {
    const error = refusal(
      'Invalid argument: otel mask rules: should be at most 50 names and patterns together.'
    );

    expect(getRuleError(error, { maskNames: { values: [] } })?.field).toBe(
      'maskNames'
    );
    expect(getRuleError(error, { maskPatterns: { values: [] } })?.field).toBe(
      'maskPatterns'
    );
  });

  it.each([
    refusal('Internal server error.', HttpStatusCode.InternalServerError),
    refusal('Invalid argument: something else.'),
    new Error('Network Error'),
  ])('finds no field for another error', (error) => {
    expect(getRuleError(error)).toBeUndefined();
  });
});
