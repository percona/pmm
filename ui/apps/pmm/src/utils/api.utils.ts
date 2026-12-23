import { AxiosError } from 'axios';

// The server's error message for a failed API call, or the fallback for any other error.
export const getApiErrorMessage = (error: unknown, fallback: string): string =>
  error instanceof AxiosError
    ? (error.response?.data?.message ?? error.message)
    : fallback;
