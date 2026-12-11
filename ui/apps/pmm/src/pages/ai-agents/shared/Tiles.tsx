import Box from '@mui/material/Box';
import Skeleton from '@mui/material/Skeleton';
import Table from '@mui/material/Table';
import TableBody from '@mui/material/TableBody';
import TableCell from '@mui/material/TableCell';
import TableHead from '@mui/material/TableHead';
import TableRow from '@mui/material/TableRow';
import Typography from '@mui/material/Typography';
import { useTheme } from '@mui/material/styles';
import type { FC, ReactNode } from 'react';
import { Link as RouterLink } from 'react-router-dom';

export const KpiTile: FC<{
  label: string;
  value: ReactNode;
  sub?: ReactNode;
  tone?: 'error' | 'warning';
  to?: string;
  loading?: boolean;
  testId?: string;
}> = ({ label, value, sub, tone, to, loading, testId }) => {
  const theme = useTheme();
  const link = to ? { component: RouterLink, to } : {};

  return (
    <Box
      {...link}
      data-testid={testId}
      sx={{
        display: 'block',
        minWidth: 0,
        px: 2,
        py: 1.5,
        borderRadius: 2,
        border: 1,
        borderColor: 'divider',
        bgcolor: 'background.paper',
        color: 'inherit',
        textDecoration: 'none',
        boxShadow: tone ? `inset 3px 0 0 ${theme.palette[tone].main}` : 'none',
        ...(to && {
          '&:hover': { bgcolor: 'action.hover' },
          '&:focus-visible': {
            outline: `2px solid ${theme.palette.primary.main}`,
            outlineOffset: -2,
          },
        }),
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
          fontSize: 22,
          fontWeight: 600,
          lineHeight: 1.3,
          fontVariantNumeric: 'tabular-nums',
          whiteSpace: 'nowrap',
          overflow: 'hidden',
          textOverflow: 'ellipsis',
          color: tone
            ? theme.palette[tone][
                theme.palette.mode === 'light' ? 'dark' : 'main'
              ]
            : 'text.primary',
        }}
      >
        {loading ? <Skeleton width="60%" /> : value}
      </Typography>
      <Typography
        variant="caption"
        sx={{
          color: 'text.secondary',
          display: 'block',
          minHeight: 18,
          lineHeight: 1.4,
        }}
      >
        {loading ? '' : sub}
      </Typography>
    </Box>
  );
};

export const KpiGrid: FC<{ children: ReactNode; min?: number }> = ({
  children,
  min = 128,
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

export interface SimpleColumn<T> {
  key: string;
  header: string;
  numeric?: boolean;
  width?: number | string;
  render: (row: T) => ReactNode;
}

/** A compact table for short lists inside a section; long, filterable lists use the PMM Table. */
export const SimpleTable = <T,>({
  columns,
  rows,
  rowKey,
  empty,
  testId,
}: {
  columns: SimpleColumn<T>[];
  rows: T[];
  rowKey: (row: T) => string;
  empty: ReactNode;
  testId?: string;
}) =>
  rows.length ? (
    <Table size="small" data-testid={testId} sx={{ tableLayout: 'fixed' }}>
      <TableHead>
        <TableRow>
          {columns.map((c) => (
            <TableCell
              key={c.key}
              align={c.numeric ? 'right' : 'left'}
              sx={{
                width: c.width,
                color: 'text.secondary',
                fontWeight: 600,
                fontSize: 14,
                whiteSpace: 'nowrap',
              }}
            >
              {c.header}
            </TableCell>
          ))}
        </TableRow>
      </TableHead>
      <TableBody>
        {rows.map((row) => (
          <TableRow
            key={rowKey(row)}
            sx={{ '&:last-of-type td': { borderBottom: 0 } }}
          >
            {columns.map((c) => (
              <TableCell
                key={c.key}
                align={c.numeric ? 'right' : 'left'}
                sx={{
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                  ...(c.numeric && { fontVariantNumeric: 'tabular-nums' }),
                }}
              >
                {c.render(row)}
              </TableCell>
            ))}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  ) : (
    <Box sx={{ px: 2, pb: 2 }}>{empty}</Box>
  );
