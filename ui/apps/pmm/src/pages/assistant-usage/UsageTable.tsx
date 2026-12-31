import { type MRT_ColumnDef, Table } from '@percona/peak-ui';
import { useTableUrlState } from 'hooks/utils/useTableUrlState';
import { DEFAULT_TABLE_OPTIONS } from 'lib/table.constants';
import type { FC } from 'react';
import type { UsageRow } from './AssistantUsagePage.constants';

interface UsageTableProps {
  // Also the prefix of its parameters in the address.
  name: 'users' | 'models';
  columns: MRT_ColumnDef<UsageRow>[];
  rows: UsageRow[];
  isLoading: boolean;
}

export const UsageTable: FC<UsageTableProps> = ({
  name,
  columns,
  rows,
  isLoading,
}) => {
  const { tableProps } = useTableUrlState({
    paramPrefix: name,
    defaults: { sorting: [{ id: 'tokens', desc: true }] },
  });

  return (
    <Table
      {...DEFAULT_TABLE_OPTIONS}
      {...tableProps}
      state={{ ...tableProps.state, isLoading }}
      tableName={`assistant-usage-${name}`}
      columns={columns}
      data={rows}
      getRowId={({ id }) => id}
      enableColumnFilters={false}
      enableSortingRemoval={false}
    />
  );
};
