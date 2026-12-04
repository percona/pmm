import { FC, useMemo } from 'react';
import Link from '@mui/material/Link';
import Typography from '@mui/material/Typography';
import { Table } from '@percona/peak-ui';
import { type MRT_ColumnDef } from 'material-react-table';
import { useTopQueries } from 'hooks/api/useQan';
import { TopQuery } from 'types/home.types';
import { formatValue, qanQueryUrl } from '../../home.utils';
import { BlockFrame } from './BlockFrame';
import { BlockProps } from './blocks.types';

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

  const columns = useMemo<MRT_ColumnDef<TopQuery>[]>(
    () => [
      {
        header: 'Query',
        accessorKey: 'fingerprint',
        Cell: ({ row }) => (
          <Link href={qanQueryUrl(serviceName, row.original.queryid, window)}>
            <Typography variant="body2" noWrap sx={{ maxWidth: 480 }}>
              {row.original.fingerprint}
            </Typography>
          </Link>
        ),
      },
      {
        header: 'Load',
        accessorKey: 'load',
        Cell: ({ row }) => formatValue(row.original.load),
      },
      {
        header: 'Avg latency',
        accessorKey: 'avgLatency',
        Cell: ({ row }) => formatValue(row.original.avgLatency, 's'),
      },
      {
        header: 'Count',
        accessorKey: 'numQueries',
        Cell: ({ row }) => formatValue(row.original.numQueries),
      },
    ],
    [serviceName, window]
  );

  return (
    <BlockFrame
      id={block.id}
      title={block.title}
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
