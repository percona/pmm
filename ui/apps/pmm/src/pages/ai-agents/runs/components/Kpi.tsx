import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import type { FC, ReactNode } from 'react';

export const Kpi: FC<{
  label: string;
  value: ReactNode;
  hint?: string;
  color?: string;
  testId?: string;
}> = ({ label, value, hint, color, testId }) => (
  <Box
    data-testid={testId}
    title={hint}
    sx={{
      minWidth: 0,
      px: 2,
      py: 1.25,
      borderRadius: 2,
      bgcolor: 'background.paper',
      border: 1,
      borderColor: 'divider',
    }}
  >
    <Typography
      variant="caption"
      sx={{
        color: 'text.secondary',
        display: 'block',
        whiteSpace: 'nowrap',
        overflow: 'hidden',
        textOverflow: 'ellipsis',
      }}
    >
      {label}
    </Typography>
    <Typography
      sx={{
        fontSize: 20,
        fontWeight: 600,
        lineHeight: 1.3,
        fontVariantNumeric: 'tabular-nums',
        color: color ?? 'text.primary',
        whiteSpace: 'nowrap',
        overflow: 'hidden',
        textOverflow: 'ellipsis',
      }}
    >
      {value}
    </Typography>
  </Box>
);

export const KpiRow: FC<{ children: ReactNode; min?: number }> = ({
  children,
  min = 140,
}) => (
  <Box
    sx={{
      display: 'grid',
      gap: 1.5,
      gridTemplateColumns: `repeat(auto-fit, minmax(${min}px, 1fr))`,
    }}
  >
    {children}
  </Box>
);
