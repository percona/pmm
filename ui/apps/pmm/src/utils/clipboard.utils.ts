import { enqueueSnackbar } from 'notistack';

export const copyToClipboard = async (text: string): Promise<boolean> => {
  if (!navigator.clipboard || !window.isSecureContext) {
    return false;
  }
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
};

export const copyToClipboardWithToast = async (
  text: string,
  success: string,
  error: string
) => {
  const copied = await copyToClipboard(text);
  enqueueSnackbar(copied ? success : error, {
    variant: copied ? 'success' : 'error',
  });
};
