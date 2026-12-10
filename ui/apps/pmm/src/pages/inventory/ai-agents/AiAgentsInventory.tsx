import AddIcon from '@mui/icons-material/Add';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import Button from '@mui/material/Button';
import Link from '@mui/material/Link';
import ListItemIcon from '@mui/material/ListItemIcon';
import ListItemText from '@mui/material/ListItemText';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Chip, Table, type MRT_ColumnDef } from '@percona/peak-ui';
import { useGovernedAgents } from 'hooks/api/useAiGovernance';
import { aiAgentDashboardUrl, PMM_AI_AGENTS_PATH } from 'lib/constants';
import { Messages as AiMessages } from 'pages/ai-agents/AiAgentsPage.messages';
import { AddAgentDialog } from 'pages/ai-agents/components/AddAgentDialog';
import { GovernanceErrorAlert } from 'pages/ai-agents/components/GovernanceErrorAlert';
import { ObservedAgents } from 'pages/ai-agents/components/ObservedAgents';
import { RemoveAgentDialog } from 'pages/ai-agents/components/RemoveAgentDialog';
import { type FC, useMemo, useState } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import type { GovernedAgent } from 'types/aiGovernance.types';
import { Messages } from '../Inventory.messages';

/** AI agents next to services and nodes: the ones PMM governs, and the ones it only sees in its telemetry. */
export const AiAgentsInventory: FC = () => {
  const { data, isLoading, error } = useGovernedAgents();
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<string | null>(null);

  const columns = useMemo<MRT_ColumnDef<GovernedAgent>[]>(
    () => [
      {
        accessorKey: 'name',
        header: AiMessages.agents.columns.name,
        Cell: ({ row: { original } }) => (
          <Link
            component={RouterLink}
            to={aiAgentDashboardUrl(
              original.name,
              original.harness === 'claude-code'
            )}
            variant="body2"
            sx={{ fontWeight: 600 }}
          >
            {original.name}
          </Link>
        ),
      },
      {
        id: 'status',
        accessorFn: ({ blocked }) =>
          blocked ? AiMessages.agents.blocked : AiMessages.agents.active,
        header: AiMessages.agents.columns.status,
        Cell: ({ row: { original } }) => (
          <Chip
            size="small"
            color={original.blocked ? 'error' : 'success'}
            label={
              original.blocked
                ? AiMessages.agents.blocked
                : AiMessages.agents.active
            }
          />
        ),
      },
      {
        id: 'identity',
        accessorFn: ({ identity }) =>
          identity ? AiMessages.agents.verified : AiMessages.agents.notVerified,
        header: AiMessages.agents.columns.identity,
      },
      {
        accessorKey: 'promptVersion',
        header: AiMessages.agents.columns.promptVersion,
      },
    ],
    []
  );

  return (
    <Stack sx={{ gap: 3 }} data-testid="inventory-ai-agents">
      {error && <GovernanceErrorAlert error={error} />}
      <Stack
        direction="row"
        sx={{ alignItems: 'center', justifyContent: 'space-between' }}
      >
        <Typography variant="body2" color="text.secondary">
          {Messages.aiAgents.help}{' '}
          <Link component={RouterLink} to={PMM_AI_AGENTS_PATH}>
            {Messages.aiAgents.manage}
          </Link>
        </Typography>
        <Button
          variant="contained"
          startIcon={<AddIcon />}
          onClick={() => setAdding(true)}
          data-testid="inventory-add-ai-agent"
        >
          {Messages.aiAgents.add}
        </Button>
      </Stack>
      <Table
        state={{ isLoading }}
        tableName="inventory-ai-agents"
        columns={columns}
        data={data ?? []}
        getRowId={({ name }) => name}
        noDataMessage={AiMessages.agents.empty}
        enableColumnActions={false}
        enableRowActions
        positionActionsColumn="last"
        renderRowActionMenuItems={({ row: { original }, closeMenu }) => [
          <MenuItem
            key="remove"
            onClick={() => {
              setRemoving(original.name);
              closeMenu();
            }}
            data-testid={`inventory-ai-agent-remove-${original.name}`}
          >
            <ListItemIcon>
              <DeleteOutlineIcon />
            </ListItemIcon>
            <ListItemText>{AiMessages.agents.remove.menu}</ListItemText>
          </MenuItem>,
        ]}
      />
      <ObservedAgents />
      {adding && <AddAgentDialog open onClose={() => setAdding(false)} />}
      {removing && (
        <RemoveAgentDialog name={removing} onClose={() => setRemoving(null)} />
      )}
    </Stack>
  );
};
