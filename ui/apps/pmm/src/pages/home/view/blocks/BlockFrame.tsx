import { FC, ReactNode, useEffect } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';

interface BlockFrameProps {
  id: string;
  title?: string;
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
      <Typography variant="body2" color="text.secondary">
        {shared
          ? 'No data. You may not have access to this service.'
          : 'No data in this range'}
      </Typography>
    );
  }

  return (
    <Box>
      {title && (
        <Typography variant="subtitle1" sx={{ mb: 1 }}>
          {title}
        </Typography>
      )}
      {body}
    </Box>
  );
};
