import { useCallback } from 'react';
import { useCopyToClipboard } from '@pmm-extensions/framework';
import { enqueueSnackbar } from 'notistack';

export const COPY_FAILED_MESSAGE = 'Failed to copy to clipboard';

/** Copy text and report the outcome in a toast. */
export const useCopyWithToast = () => {
  const { copy } = useCopyToClipboard();

  return useCallback(
    async (
      text: string,
      success: string,
      error: string = COPY_FAILED_MESSAGE
    ) => {
      const ok = await copy(text);
      enqueueSnackbar(ok ? success : error, {
        variant: ok ? 'success' : 'error',
      });
      return ok;
    },
    [copy]
  );
};
