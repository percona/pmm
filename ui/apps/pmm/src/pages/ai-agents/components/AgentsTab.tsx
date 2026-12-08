import Button from '@mui/material/Button';
import MenuItem from '@mui/material/MenuItem';
import Select from '@mui/material/Select';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { Chip, Table, type MRT_ColumnDef } from '@percona/peak-ui';
import {
  type AgentAction,
  useAgentAction,
  useGovernedAgents,
} from 'hooks/api/useAiGovernance';
import { useTableUrlState } from 'hooks/utils/useTableUrlState';
import { enqueueSnackbar } from 'notistack';
import { type FC, useMemo, useState } from 'react';
import {
  type AgentChangeResult,
  type GovernedAgent,
  PROMPT_VERSIONS,
  type PromptVersion,
} from 'types/aiGovernance.types';
import { Messages } from '../AiAgentsPage.messages';
import { formatUsd, governanceErrorMessage } from '../aiAgents.utils';
import { GovernanceErrorAlert } from './GovernanceErrorAlert';

const doneMessage = (action: AgentAction): string => {
  switch (action.type) {
    case 'block':
      return Messages.agents.blockedDone(action.name);
    case 'unblock':
      return Messages.agents.unblockedDone(action.name);
    case 'budget':
      return Messages.agents.budgetDone(action.name, action.maxBudget);
    case 'promptVersion':
      return Messages.agents.promptVersionDone(
        action.name,
        action.promptVersion
      );
  }
};

const BudgetForm: FC<{
  agent: GovernedAgent;
  onSubmit: (maxBudget: number) => void;
}> = ({ agent, onSubmit }) => {
  const [value, setValue] = useState(String(agent.maxBudget));
  const maxBudget = Number(value);
  const isValid = value !== '' && Number.isFinite(maxBudget) && maxBudget >= 0;

  return (
    <Stack
      component="form"
      direction="row"
      sx={{ gap: 1, alignItems: 'center' }}
      onSubmit={(e) => {
        e.preventDefault();
        if (isValid) {
          onSubmit(maxBudget);
        }
      }}
    >
      <TextField
        size="small"
        type="number"
        label={Messages.agents.budget}
        value={value}
        onChange={(e) => setValue(e.target.value)}
        error={!isValid}
        slotProps={{
          htmlInput: {
            min: 0,
            step: 0.01,
            'data-testid': `ai-agent-budget-input-${agent.name}`,
          },
        }}
        sx={{ width: 130 }}
      />
      <Button
        type="submit"
        size="small"
        variant="outlined"
        disabled={!isValid}
        data-testid={`ai-agent-budget-submit-${agent.name}`}
      >
        {Messages.agents.setBudget}
      </Button>
    </Stack>
  );
};

export const AgentsTab: FC = () => {
  const { data, isLoading, error } = useGovernedAgents();
  const { mutate } = useAgentAction();
  const { tableProps } = useTableUrlState({ paramPrefix: 'agents' });

  const columns = useMemo<MRT_ColumnDef<GovernedAgent>[]>(() => {
    const run = (action: AgentAction) =>
      mutate(action, {
        onSuccess: ({ gateway }: AgentChangeResult) =>
          gateway === 'ok'
            ? enqueueSnackbar(doneMessage(action), { variant: 'success' })
            : enqueueSnackbar(Messages.agents.gatewayFailed(gateway), {
                variant: 'warning',
              }),
        onError: (e) =>
          enqueueSnackbar(governanceErrorMessage(e), { variant: 'error' }),
      });

    return [
      {
        accessorKey: 'name',
        header: Messages.agents.columns.name,
        Cell: ({ row: { original } }) => (
          <Stack>
            <Typography variant="body2" sx={{ fontWeight: 600 }}>
              {original.name}
            </Typography>
            {!original.hasLlmKey && (
              <Typography variant="caption" color="text.secondary">
                {Messages.agents.noLlmKey}
              </Typography>
            )}
          </Stack>
        ),
      },
      {
        id: 'spend',
        accessorFn: ({ spend }) => spend ?? -1,
        header: Messages.agents.columns.spend,
        enableGlobalFilter: false,
        Cell: ({ row: { original } }) => (
          <Typography
            variant="body2"
            color={
              original.spend != null && original.spend >= original.maxBudget
                ? 'error'
                : undefined
            }
            data-testid={`ai-agent-spend-${original.name}`}
          >
            {formatUsd(original.spend, 4)} / {formatUsd(original.maxBudget, 2)}
          </Typography>
        ),
      },
      {
        id: 'status',
        accessorFn: ({ blocked }) =>
          blocked ? Messages.agents.blocked : Messages.agents.active,
        header: Messages.agents.columns.status,
        filterVariant: 'select',
        filterSelectOptions: [Messages.agents.active, Messages.agents.blocked],
        filterFn: 'equals',
        enableGlobalFilter: false,
        Cell: ({ row: { original } }) => (
          <Chip
            size="small"
            color={original.blocked ? 'error' : 'success'}
            label={
              original.blocked
                ? Messages.agents.blocked
                : Messages.agents.active
            }
            data-testid={`ai-agent-status-${original.name}`}
          />
        ),
      },
      {
        accessorKey: 'promptVersion',
        header: Messages.agents.columns.promptVersion,
        enableGlobalFilter: false,
        Cell: ({ row: { original } }) => (
          <Select
            size="small"
            value={original.promptVersion}
            onChange={(e) =>
              run({
                type: 'promptVersion',
                name: original.name,
                promptVersion: e.target.value as PromptVersion,
              })
            }
            inputProps={{
              'aria-label': `${Messages.agents.columns.promptVersion} ${original.name}`,
            }}
            data-testid={`ai-agent-prompt-${original.name}`}
          >
            {PROMPT_VERSIONS.map((version) => (
              <MenuItem key={version} value={version}>
                {version}
              </MenuItem>
            ))}
          </Select>
        ),
      },
      {
        id: 'permissions',
        accessorFn: ({ permissions }) => permissions.join(', '),
        header: Messages.agents.columns.permissions,
        Cell: ({ row: { original } }) =>
          original.permissions.length ? (
            <Stack direction="row" sx={{ gap: 0.5, flexWrap: 'wrap' }}>
              {original.permissions.map((permission) => (
                <Chip
                  key={permission}
                  size="small"
                  variant="outlined"
                  label={permission}
                />
              ))}
            </Stack>
          ) : (
            Messages.agents.noPermissions
          ),
      },
      {
        accessorKey: 'pendingApprovals',
        header: Messages.agents.columns.pendingApprovals,
        enableGlobalFilter: false,
      },
      {
        id: 'actions',
        header: Messages.agents.columns.actions,
        enableSorting: false,
        enableColumnFilter: false,
        enableGlobalFilter: false,
        size: 320,
        Cell: ({ row: { original } }) => (
          <Stack direction="row" sx={{ gap: 2, alignItems: 'center' }}>
            {original.blocked ? (
              <Button
                size="small"
                variant="outlined"
                onClick={() => run({ type: 'unblock', name: original.name })}
                data-testid={`ai-agent-unblock-${original.name}`}
              >
                {Messages.agents.unblock}
              </Button>
            ) : (
              <Button
                size="small"
                variant="outlined"
                color="error"
                onClick={() => run({ type: 'block', name: original.name })}
                data-testid={`ai-agent-block-${original.name}`}
              >
                {Messages.agents.block}
              </Button>
            )}
            <BudgetForm
              agent={original}
              onSubmit={(maxBudget) =>
                run({ type: 'budget', name: original.name, maxBudget })
              }
            />
          </Stack>
        ),
      },
    ];
  }, [mutate]);

  return (
    <Stack sx={{ gap: 2 }}>
      {error && <GovernanceErrorAlert error={error} />}
      <Table
        {...tableProps}
        state={{ ...tableProps.state, isLoading }}
        tableName="ai-agents-agents"
        columns={columns}
        data={data ?? []}
        getRowId={({ name }) => name}
        noDataMessage={Messages.agents.empty}
        enableColumnActions={false}
        enableKeyboardShortcuts={false}
      />
    </Stack>
  );
};
