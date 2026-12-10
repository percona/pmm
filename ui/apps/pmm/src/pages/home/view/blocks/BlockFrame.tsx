import { FC, ReactNode, useEffect } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Paper from '@mui/material/Paper';
import Typography from '@mui/material/Typography';
import { EmptyState } from '@percona/peak-ui';

interface BlockFrameProps {
  id: string;
  title?: string;
  action?: ReactNode;
  loading?: boolean;
  error?: Error | null;
  empty?: boolean;
  shared?: boolean;
  onEmptyChange?: (blockId: string, empty: boolean) => void;
  children: ReactNode;
}

export const BlockFrame: FC<BlockFrameProps> = ({
  id,
  title,
  action,
  loading,
  error,
  empty,
  shared,
  onEmptyChange,
  children,
}) => {
  const isEmpty = !loading && !error && !!empty;

  useEffect(() => {
    if (!loading && !error) {
      onEmptyChange?.(id, isEmpty);
    }
  }, [id, loading, error, isEmpty, onEmptyChange]);

  let body = children;
  if (error) {
    body = <Alert severity="error">{`Query failed: ${error.message}`}</Alert>;
  } else if (isEmpty) {
    body = (
      <EmptyState
        size="small"
        titleComponent="p"
        title={
          shared
            ? 'No data. You may not have access to this service.'
            : 'No data in this range'
        }
      />
    );
  }

  return (
    <Paper variant="outlined" sx={{ borderRadius: 2, p: 2 }}>
      {(title || action) && (
        <Box
          sx={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 1,
            mb: 1,
          }}
        >
          <Typography variant="subtitle2">{title}</Typography>
          {action}
        </Box>
      )}
      {body}
    </Paper>
  );
};
