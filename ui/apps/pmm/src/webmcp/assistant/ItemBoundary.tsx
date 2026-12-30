import Typography from '@mui/material/Typography';
import { ErrorBoundary } from 'components/error-boundary';
import type { FC, PropsWithChildren } from 'react';
import { Messages } from './Assistant.messages';

// Around what is drawn from a tool result, a stored chat or an investigation.
export const ItemBoundary: FC<PropsWithChildren> = ({ children }) => (
  <ErrorBoundary
    fallback={
      <Typography variant="caption" component="p" color="text.secondary">
        {Messages.cantShow}
      </Typography>
    }
  >
    {children}
  </ErrorBoundary>
);
