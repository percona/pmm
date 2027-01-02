import { HttpStatusCode, isAxiosError } from 'axios';
import { enqueueSnackbar } from 'notistack';
import type { ApiErrorResponse } from 'types/api.types';
import type { MaskingRules } from 'types/otel.types';
import type { OtelSettings } from 'types/settings.types';

export interface MaskingRulesFormValues {
  maskNames: string;
  maskPatterns: string;
}

const escapeLineBreak = (c: string) => (c === '\r' ? '\\r' : '\\n');

const RULE_ERROR_PREFIX = 'Invalid argument: otel mask rules: ';

/** The pattern on one line: each line break becomes its escape sequence, which means itself between \Q and \E. */
const toOneLine = (pattern: string) =>
  pattern.replace(
    /\\Q([^]*?)(\\E|$)|\\?([\r\n])|\\[^]/g,
    (match, quoted?: string, end?: string, lineBreak?: string) => {
      if (lineBreak) {
        return escapeLineBreak(lineBreak);
      }
      return quoted === undefined
        ? match
        : `\\Q${quoted.replace(/[\r\n]/g, (c) => `\\E${escapeLineBreak(c)}\\Q`)}${end}`;
    }
  );

export const toFormValues = (
  otel?: Partial<Pick<OtelSettings, 'maskNames' | 'maskPatterns'>>
): MaskingRulesFormValues => ({
  maskNames: (otel?.maskNames ?? []).join('\n'),
  maskPatterns: (otel?.maskPatterns ?? []).map(toOneLine).join('\n'),
});

const toList = (lines: string[]) => ({
  values: [...new Set(lines.filter((line) => line.trim()))],
});

export const toRules = ({
  maskNames,
  maskPatterns,
}: MaskingRulesFormValues): Required<MaskingRules> => ({
  maskNames: toList(maskNames.split('\n').map((name) => name.trim())),
  // blanks are part of a pattern
  maskPatterns: toList(maskPatterns.split('\n')),
});

type Field = keyof MaskingRulesFormValues;

const isSameList = (field: Field, a: MaskingRules, b: MaskingRules) =>
  JSON.stringify(a[field]) === JSON.stringify(b[field]);

/** The lists whose rules differ from the stored ones. An empty line more is no change. */
export const getChangedRules = (
  values: MaskingRulesFormValues,
  stored: MaskingRulesFormValues
): MaskingRules => {
  const rules = toRules(values);
  const storedRules = toRules(stored);

  return {
    ...(!isSameList('maskNames', rules, storedRules) && {
      maskNames: rules.maskNames,
    }),
    ...(!isSameList('maskPatterns', rules, storedRules) && {
      maskPatterns: rules.maskPatterns,
    }),
  };
};

export interface RuleError {
  field: Field;
  message: string;
  /** The lists that the reason is about. */
  lists: Field[];
}

/** The field and the reason of a refused rule, undefined for any other error. */
export const getRuleError = (
  error: Error,
  sent: MaskingRules = {}
): RuleError | undefined => {
  if (
    !isAxiosError<ApiErrorResponse>(error) ||
    error.response?.status !== HttpStatusCode.BadRequest ||
    !error.response.data?.message?.startsWith(RULE_ERROR_PREFIX)
  ) {
    return undefined;
  }

  const message = error.response.data.message
    .slice(RULE_ERROR_PREFIX.length)
    .replace(/\.$/, '');

  if (message.startsWith("name '")) {
    return { field: 'maskNames', message, lists: ['maskNames'] };
  }
  if (message.startsWith('pattern')) {
    return { field: 'maskPatterns', message, lists: ['maskPatterns'] };
  }
  return {
    field: sent.maskPatterns ? 'maskPatterns' : 'maskNames',
    message,
    lists: ['maskNames', 'maskPatterns'],
  };
};

/** A refusal of the server and the rules that it is about. */
export interface Refusal extends RuleError {
  rules: Required<MaskingRules>;
}

/** True while the refused lists are still the ones in the form. */
export const isStillRefused = (
  { lists, rules }: Refusal,
  values: MaskingRulesFormValues
) => lists.every((field) => isSameList(field, rules, toRules(values)));

export const showErrorSnackbar = (error: Error) => {
  const serverMessage = isAxiosError<ApiErrorResponse>(error)
    ? error.response?.data?.message
    : undefined;
  enqueueSnackbar(serverMessage || error.message, { variant: 'error' });
};
