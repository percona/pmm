import InfoOutlinedIcon from '@mui/icons-material/InfoOutlined';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import { TextInput, type MRT_ColumnDef } from '@percona/peak-ui';
import type { ThresholdScope } from 'types/alerting.types';
import type { AlertThresholdRow } from './AlertThresholds.types';
import ResetValueCell from './reset-value-cell';
import { Messages } from './AlertThresholds.messages';
import { formatUnit } from './AlertThresholds.utils';

export const getAlertThresholdsColumns = (
  scope: ThresholdScope
): MRT_ColumnDef<AlertThresholdRow>[] => [
  {
    accessorKey: 'ruleTitle',
    header: Messages.table.columns.ruleTitle,
  },
  {
    accessorKey: 'paramName',
    header: Messages.table.columns.parameter,
  },
  {
    accessorKey: 'defaultValue',
    header: Messages.table.columns.default,
    enableColumnActions: false,
    enableColumnFilter: false,
    enableSorting: false,
    muiTableHeadCellProps: {
      sx: {
        '.Mui-TableHeadCell-Content': {
          height: 40,
        },
      },
    },
  },
  {
    accessorKey: 'effectiveValue',
    header: Messages.table.columns.override,
    Header: () => (
      <Stack direction="row" alignItems="center" gap={0.5}>
        {Messages.table.columns.override}
        <Tooltip title={Messages.table.tooltips.override(scope)} arrow>
          <InfoOutlinedIcon fontSize="small" />
        </Tooltip>
      </Stack>
    ),
    enableColumnActions: false,
    enableColumnFilter: false,
    enableSorting: false,
    muiTableHeadCellProps: {
      sx: {
        '.Mui-TableHeadCell-Content': {
          height: 40,
        },
      },
    },
    // Every row returned by the endpoint is overridable; the field is
    // pre-filled with the effective value via react-hook-form defaults.
    Cell: ({ row: { original } }) => (
      <TextInput
        name={original.id}
        textFieldProps={{
          type: 'number',
          sx: { m: 0 },
        }}
      />
    ),
  },
  {
    id: 'unit',
    accessorFn: (row) => formatUnit(row.unit),
    size: 80,
    grow: false,
    header: Messages.table.columns.unit,
    enableColumnActions: false,
    enableColumnFilter: false,
    muiTableHeadCellProps: {
      sx: {
        '.Mui-TableHeadCell-Content': {
          height: 40,
        },
      },
    },
  },
  {
    id: 'reset',
    size: 80,
    header: '',
    enableColumnActions: false,
    Cell: ({ row: { original } }) => <ResetValueCell row={original} />,
  },
];
