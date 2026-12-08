import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Table, Tooltip, type MRT_ColumnDef } from '@percona/peak-ui';
import { useAuditRows } from 'hooks/api/useAiGovernance';
import { useTableUrlState } from 'hooks/utils/useTableUrlState';
import type { FC } from 'react';
import type { AuditRow } from 'types/aiGovernance.types';
import { Messages } from '../AiAgentsPage.messages';
import { formatTime } from '../aiAgents.utils';
import { GovernanceErrorAlert } from './GovernanceErrorAlert';

const AUDIT_LIMIT = 100;

const DETAIL_PREVIEW_LENGTH = 160;

const AUDIT_COLUMNS: MRT_ColumnDef<AuditRow>[] = [
  {
    accessorKey: 'ts',
    header: Messages.audit.columns.ts,
    enableGlobalFilter: false,
    size: 170,
    grow: false,
    Cell: ({ row: { original } }) => formatTime(original.ts),
  },
  {
    accessorKey: 'actor',
    header: Messages.audit.columns.actor,
    size: 130,
    grow: false,
  },
  {
    accessorKey: 'agent',
    header: Messages.audit.columns.agent,
    size: 140,
    grow: false,
  },
  {
    accessorKey: 'action',
    header: Messages.audit.columns.action,
    size: 140,
    grow: false,
  },
  {
    accessorKey: 'tool',
    header: Messages.audit.columns.tool,
    size: 140,
    grow: false,
  },
  {
    accessorKey: 'result',
    header: Messages.audit.columns.result,
    size: 120,
    grow: false,
  },
  {
    accessorKey: 'detail',
    header: Messages.audit.columns.detail,
    size: 300,
    // the only growing column; the others stay at their fixed size
    grow: true,
    Cell: ({ row: { original } }) =>
      original.detail.length > DETAIL_PREVIEW_LENGTH ? (
        <Tooltip title={original.detail}>
          <Typography variant="body2" sx={{ wordBreak: 'break-word' }}>
            {`${original.detail.slice(0, DETAIL_PREVIEW_LENGTH)}…`}
          </Typography>
        </Tooltip>
      ) : (
        <Typography variant="body2" sx={{ wordBreak: 'break-word' }}>
          {original.detail}
        </Typography>
      ),
  },
];

export const AuditTab: FC = () => {
  const { data, isLoading, error } = useAuditRows(AUDIT_LIMIT);
  const { tableProps } = useTableUrlState({ paramPrefix: 'audit' });

  return (
    <Stack sx={{ gap: 2 }}>
      {error && <GovernanceErrorAlert error={error} />}
      <Table
        {...tableProps}
        state={{ ...tableProps.state, isLoading }}
        tableName="ai-agents-audit"
        columns={AUDIT_COLUMNS}
        data={data ?? []}
        noDataMessage={Messages.audit.empty}
        enableColumnActions={false}
      />
    </Stack>
  );
};
