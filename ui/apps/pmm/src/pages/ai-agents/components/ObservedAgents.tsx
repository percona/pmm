import Button from '@mui/material/Button';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Chip, Table, type MRT_ColumnDef } from '@percona/peak-ui';
import { useObservedAgents } from 'hooks/api/useAiGovernance';
import { aiAgentDashboardUrl } from 'lib/constants';
import { type FC, useMemo, useState } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import type { AgentHarness, ObservedAgent } from 'types/aiGovernance.types';
import { Messages } from '../AiAgentsPage.messages';
import { formatTime } from '../aiAgents.utils';
import { AddAgentDialog } from './AddAgentDialog';

const harnessOf = (a: ObservedAgent): AgentHarness =>
  a.kinds.includes('Claude Code') ? 'claude-code' : 'openai-sdk';

/** Agents that send telemetry to PMM but are not governed yet: monitored only, until someone manages them in PMM. */
export const ObservedAgents: FC = () => {
  const { data } = useObservedAgents();
  const [manage, setManage] = useState<ObservedAgent | null>(null);

  const columns = useMemo<MRT_ColumnDef<ObservedAgent>[]>(
    () => [
      {
        accessorKey: 'name',
        header: Messages.observed.columns.name,
        Cell: ({ row: { original } }) => (
          <Link
            component={RouterLink}
            to={aiAgentDashboardUrl(
              original.name,
              original.kinds.includes('Claude Code')
            )}
            variant="body2"
            sx={{ fontWeight: 600 }}
          >
            {original.name}
          </Link>
        ),
      },
      {
        id: 'kinds',
        accessorFn: ({ kinds }) => kinds.join(', '),
        header: Messages.observed.columns.kind,
      },
      {
        id: 'sources',
        accessorFn: ({ sources }) => sources.join(', '),
        header: Messages.observed.columns.sources,
        Cell: ({ row: { original } }) => (
          <Stack direction="row" sx={{ gap: 0.5 }}>
            {original.sources.map((s) => (
              <Chip key={s} size="small" variant="outlined" label={s} />
            ))}
          </Stack>
        ),
      },
      {
        accessorKey: 'lastSeen',
        header: Messages.observed.columns.lastSeen,
        enableGlobalFilter: false,
        Cell: ({ row: { original } }) => formatTime(original.lastSeen),
      },
      {
        id: 'manage',
        header: '',
        enableSorting: false,
        Cell: ({ row: { original } }) => (
          <Button
            size="small"
            variant="outlined"
            onClick={() => setManage(original)}
            data-testid={`ai-observed-manage-${original.name}`}
          >
            {Messages.observed.manage}
          </Button>
        ),
      },
    ],
    []
  );

  if (!data?.length) {
    return null;
  }

  return (
    <Stack sx={{ gap: 1 }} data-testid="ai-observed-agents">
      <Typography variant="h6">{Messages.observed.title}</Typography>
      <Typography variant="body2" color="text.secondary">
        {Messages.observed.help}
      </Typography>
      <Table
        tableName="ai-agents-observed"
        columns={columns}
        data={data}
        getRowId={({ name }) => name}
        enableColumnActions={false}
        enableTopToolbar={false}
      />
      {manage && (
        <AddAgentDialog
          open
          onClose={() => setManage(null)}
          initial={{ name: manage.name, harness: harnessOf(manage) }}
        />
      )}
    </Stack>
  );
};
