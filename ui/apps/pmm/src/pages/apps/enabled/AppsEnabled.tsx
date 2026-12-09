import Button from '@mui/material/Button';
import IconButton from '@mui/material/IconButton';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import PowerSettingsNewOutlined from '@mui/icons-material/PowerSettingsNewOutlined';
import { Table } from '@percona/peak-ui';
import type { MRT_ColumnDef } from 'material-react-table';
import { type FC, useMemo } from 'react';
import { AppsTabsPage } from '../Apps';
import { useAppsCatalog } from '../Apps.context';
import type { CatalogApp } from '../Apps.data';
import { Messages } from '../Apps.messages';
import { AppIcon } from '../components/AppIcon';
import { AppStatusChip } from '../components/AppStatusChip';
import { useAppActions } from '../useAppActions';

export const AppsEnabled: FC = () => {
  const { apps } = useAppsCatalog();
  const { open, disable } = useAppActions();
  const enabled = useMemo(
    () => apps.filter((app) => app.state === 'enabled'),
    [apps]
  );

  const columns = useMemo<MRT_ColumnDef<CatalogApp>[]>(
    () => [
      {
        id: 'name',
        accessorKey: 'name',
        header: Messages.enabled.columns.app,
        size: 320,
        Cell: ({ row }) => (
          <Stack direction="row" gap={1.5} alignItems="center">
            <AppIcon app={row.original} size="small" />
            <div>
              <Typography variant="body2" fontWeight={500}>
                {row.original.name}
              </Typography>
              <Typography variant="caption" color="text.secondary">
                {row.original.category}
              </Typography>
            </div>
          </Stack>
        ),
      },
      {
        id: 'status',
        header: Messages.enabled.columns.status,
        size: 160,
        Cell: ({ row }) => <AppStatusChip app={row.original} />,
      },
      {
        id: 'version',
        accessorKey: 'version',
        header: Messages.enabled.columns.version,
        size: 110,
        Cell: ({ row }) => (
          <Typography
            variant="body2"
            color="text.secondary"
            sx={{ fontFamily: 'monospace' }}
          >
            v{row.original.version}
          </Typography>
        ),
      },
      {
        id: 'activity',
        header: Messages.enabled.columns.activity,
        size: 220,
        Cell: ({ row }) => (
          <Typography variant="body2" color="text.secondary">
            {Messages.enabled.activity(
              row.original.runs ?? 0,
              row.original.enabledAt
            )}
          </Typography>
        ),
      },
      {
        id: 'actions',
        header: '',
        size: 140,
        enableSorting: false,
        muiTableBodyCellProps: { align: 'right' },
        Cell: ({ row }) => (
          <Stack direction="row" gap={0.5} justifyContent="flex-end">
            <Button
              size="small"
              variant="text"
              onClick={(event) => {
                event.stopPropagation();
                open(row.original);
              }}
            >
              {Messages.actions.open}
            </Button>
            <Tooltip title={Messages.actions.disable}>
              <IconButton
                size="small"
                aria-label={`${Messages.actions.disable} ${row.original.name}`}
                onClick={(event) => {
                  event.stopPropagation();
                  disable(row.original);
                }}
              >
                <PowerSettingsNewOutlined fontSize="small" />
              </IconButton>
            </Tooltip>
          </Stack>
        ),
      },
    ],
    [open, disable]
  );

  return (
    <AppsTabsPage>
      <Table
        tableName="apps-enabled"
        columns={columns}
        data={enabled}
        noDataMessage={Messages.enabled.noData}
        enableTopToolbar={false}
        enableBottomToolbar={false}
        enablePagination={false}
        enableColumnActions={false}
        enableRowHoverAction
        rowHoverAction={(row) => open(row.original)}
      />
    </AppsTabsPage>
  );
};
