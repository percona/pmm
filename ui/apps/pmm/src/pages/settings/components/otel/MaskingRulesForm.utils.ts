import { HttpStatusCode, isAxiosError } from 'axios';
import { enqueueSnackbar } from 'notistack';
import type { UseFormSetError } from 'react-hook-form';
import type { ApiErrorResponse } from 'types/api.types';
import type { MaskingRules } from 'types/otel.types';
import type { OtelSettings } from 'types/settings.types';

export interface MaskingRulesFormValues {
  maskNames: string;
  maskPatterns: string;
}

const RULE_ERROR_PREFIX = 'Invalid argument: otel mask rules: ';

export const toFormValues = (
  otel?: Partial<Pick<OtelSettings, 'maskNames' | 'maskPatterns'>>
): MaskingRulesFormValues => ({
  maskNames: (otel?.maskNames ?? []).join('\n'),
  // a line break inside a pattern means the same as its escape sequence
  maskPatterns: (otel?.maskPatterns ?? [])
    .map((p) => p.replace(/\r/g, '\\r').replace(/\n/g, '\\n'))
    .join('\n'),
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

/** The field and the reason of a refused rule, undefined for any other error. */
export const getRuleError = (
  error: Error,
  sent: MaskingRules = {}
): { field: keyof MaskingRulesFormValues; message: string } | undefined => {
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
  const isAboutNames =
    message.startsWith("name '") ||
    (!message.startsWith('pattern') && !sent.maskPatterns);

  return { field: isAboutNames ? 'maskNames' : 'maskPatterns', message };
};

/** Shows a refused rule at its field, and any other error in a snackbar. */
export const showError = (
  error: Error,
  sent: MaskingRules,
  setError: UseFormSetError<MaskingRulesFormValues>
) => {
  const ruleError = getRuleError(error, sent);

  if (ruleError) {
    setError(ruleError.field, { type: 'server', message: ruleError.message });
    return;
  }

  const serverMessage = isAxiosError<ApiErrorResponse>(error)
    ? error.response?.data?.message
    : undefined;
  enqueueSnackbar(serverMessage || error.message, { variant: 'error' });
};
