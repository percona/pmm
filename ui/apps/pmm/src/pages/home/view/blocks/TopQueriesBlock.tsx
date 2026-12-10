import { FC, useMemo } from 'react';
import Box from '@mui/material/Box';
import Link from '@mui/material/Link';
import Typography from '@mui/material/Typography';
import OpenInNew from '@mui/icons-material/OpenInNew';
import { Table } from '@percona/peak-ui';
import { type MRT_ColumnDef } from 'material-react-table';
import { useTopQueries } from 'hooks/api/useQan';
import { TopQuery } from 'types/home.types';
import { formatValue, qanQueryUrl, qanServiceUrl } from '../../home.utils';
import { BlockFrame } from './BlockFrame';
import { BlockProps } from './blocks.types';

const numeric = {
  muiTableHeadCellProps: { align: 'right' as const },
  muiTableBodyCellProps: {
    align: 'right' as const,
    sx: { fontVariantNumeric: 'tabular-nums' },
  },
};

export const TopQueriesBlock: FC<BlockProps> = ({
  block,
  window,
  shared,
  onEmptyChange,
}) => {
  const serviceName = block.serviceName ?? '';
  const { data, isLoading, error } = useTopQueries(
    serviceName,
    block.orderBy ?? 'load',
    block.limit || 10,
    window
  );
  const maxLoad = Math.max(0, ...(data ?? []).map((q) => q.load));

  const columns = useMemo<MRT_ColumnDef<TopQuery>[]>(
    () => [
      {
        header: 'Query',
        accessorKey: 'fingerprint',
        Cell: ({ row }) => (
          <Link href={qanQueryUrl(serviceName, row.original.queryid, window)}>
            <Typography
              variant="body2"
              noWrap
              title={row.original.fingerprint}
              sx={(theme) => ({
                maxWidth: { xs: 160, md: 320, lg: 480 },
                fontFamily: theme.typography.code.fontFamily,
              })}
            >
              {row.original.fingerprint}
            </Typography>
          </Link>
        ),
      },
      {
        header: 'Load',
        accessorKey: 'load',
        ...numeric,
        Cell: ({ row }) => {
          const { load } = row.original;
          const width =
            load > 0 ? Math.max(2, Math.round((load / maxLoad) * 40)) : 0;
          return (
            <Box
              sx={{
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'flex-end',
                gap: 1,
              }}
            >
              <Box
                sx={{
                  height: 4,
                  width,
                  bgcolor: 'primary.main',
                  borderRadius: 1,
                }}
              />
              {formatValue(load)}
            </Box>
          );
        },
      },
      {
        header: 'Avg latency',
        accessorKey: 'avgLatency',
        ...numeric,
        Cell: ({ row }) => formatValue(row.original.avgLatency, 's'),
      },
      {
        header: 'Count',
        accessorKey: 'numQueries',
        ...numeric,
        Cell: ({ row }) => formatValue(row.original.numQueries),
      },
    ],
    [serviceName, window, maxLoad]
  );

  return (
    <BlockFrame
      id={block.id}
      title={block.title}
      action={
        <Link
          href={qanServiceUrl(serviceName, window)}
          variant="body2"
          sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.5 }}
        >
          Open in QAN
          <OpenInNew fontSize="inherit" />
        </Link>
      }
      loading={isLoading}
      error={error}
      empty={(data ?? []).length === 0}
      shared={shared}
      onEmptyChange={onEmptyChange}
    >
      <Table
        tableName={`home-top-queries-${block.id}`}
        columns={columns}
        data={data ?? []}
        state={{ isLoading }}
        enablePagination={false}
        enableTopToolbar={false}
        enableBottomToolbar={false}
      />
    </BlockFrame>
  );
};
