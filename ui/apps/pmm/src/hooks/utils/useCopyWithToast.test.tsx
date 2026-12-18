import { renderHook } from '@testing-library/react';
import { enqueueSnackbar } from 'notistack';
import { describe, expect, it, vi } from 'vitest';
import { COPY_FAILED_MESSAGE, useCopyWithToast } from './useCopyWithToast';

vi.mock('notistack', () => ({ enqueueSnackbar: vi.fn() }));

describe('useCopyWithToast', () => {
  it('toasts success after copying', async () => {
    const { result } = renderHook(() => useCopyWithToast());

    await expect(result.current('text', 'Copied')).resolves.toBe(true);
    expect(navigator.clipboard.writeText).toHaveBeenCalledWith('text');
    expect(enqueueSnackbar).toHaveBeenCalledWith('Copied', {
      variant: 'success',
    });
  });

  it('toasts the default error when the clipboard is unavailable', async () => {
    Object.defineProperty(window, 'isSecureContext', {
      value: false,
      configurable: true,
    });
    const { result } = renderHook(() => useCopyWithToast());

    await expect(result.current('text', 'Copied')).resolves.toBe(false);
    expect(enqueueSnackbar).toHaveBeenCalledWith(COPY_FAILED_MESSAGE, {
      variant: 'error',
    });

    Object.defineProperty(window, 'isSecureContext', {
      value: true,
      configurable: true,
    });
  });
});
