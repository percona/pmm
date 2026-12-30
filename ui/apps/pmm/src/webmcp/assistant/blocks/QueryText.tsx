import Typography from '@mui/material/Typography';
import type { FC, ReactNode } from 'react';

interface QueryTextProps {
  children: ReactNode;
  // Lines to show before the text is cut; all of them when left out.
  maxLines?: number;
}

export const QueryText: FC<QueryTextProps> = ({ children, maxLines }) => (
  <Typography
    variant="body2"
    component="span"
    sx={{
      display: 'block',
      fontFamily: 'monospace',
      whiteSpace: 'pre-wrap',
      overflowWrap: 'anywhere',
      ...(maxLines && {
        display: '-webkit-box',
        WebkitBoxOrient: 'vertical',
        WebkitLineClamp: maxLines,
        overflow: 'hidden',
      }),
    }}
  >
    {children}
  </Typography>
);
