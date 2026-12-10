import AddIcon from '@mui/icons-material/Add';
import BlockOutlinedIcon from '@mui/icons-material/BlockOutlined';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import LockOpenOutlinedIcon from '@mui/icons-material/LockOpenOutlined';
import MoreVertIcon from '@mui/icons-material/MoreVert';
import PaidOutlinedIcon from '@mui/icons-material/PaidOutlined';
import Button from '@mui/material/Button';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import Divider from '@mui/material/Divider';
import IconButton from '@mui/material/IconButton';
import Link from '@mui/material/Link';
import ListItemIcon from '@mui/material/ListItemIcon';
import ListItemText from '@mui/material/ListItemText';
import Menu from '@mui/material/Menu';
import MenuItem from '@mui/material/MenuItem';
import Select from '@mui/material/Select';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import {
  Chip,
  Dialog,
  DialogTitle,
  Table,
  Tooltip,
  type MRT_ColumnDef,
} from '@percona/peak-ui';
import {
  type AgentAction,
  useAgentAction,
  useGovernedAgents,
} from 'hooks/api/useAiGovernance';
import { useTableUrlState } from 'hooks/utils/useTableUrlState';
import { aiAgentDashboardUrl } from 'lib/constants';
import { enqueueSnackbar } from 'notistack';
import { type FC, useCallback, useMemo, useState } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import {
  type AgentChangeResult,
  type GovernedAgent,
  PROMPT_VERSIONS,
  type PromptVersion,
} from 'types/aiGovernance.types';
import { Messages } from '../AiAgentsPage.messages';
import {
  formatTime,
  formatUsd,
  governanceErrorMessage,
} from '../aiAgents.utils';
import { AddAgentDialog } from './AddAgentDialog';
import { DiscoveredAgents } from './DiscoveredAgents';
import { GovernanceErrorAlert } from './GovernanceErrorAlert';
import { ObservedAgents } from './ObservedAgents';
import { RemoveAgentDialog } from './RemoveAgentDialog';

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

const BudgetDialog: FC<{
  agent: GovernedAgent;
  onClose: () => void;
  onSubmit: (maxBudget: number) => void;
}> = ({ agent, onClose, onSubmit }) => {
  const [value, setValue] = useState(String(agent.maxBudget));
  const maxBudget = Number(value);
  const isValid = value !== '' && Number.isFinite(maxBudget) && maxBudget >= 0;
  const titleId = `ai-agent-budget-title-${agent.name}`;

  return (
    <Dialog
      open
      onClose={onClose}
      maxWidth="xs"
      fullWidth
      aria-labelledby={titleId}
      data-testid={`ai-agent-budget-dialog-${agent.name}`}
    >
      <DialogTitle id={titleId} onClose={onClose}>
        {Messages.agents.budgetTitle(agent.name)}
      </DialogTitle>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (isValid) {
            onSubmit(maxBudget);
          }
        }}
      >
        <DialogContent>
          <TextField
            autoFocus
            fullWidth
            type="number"
            label={Messages.agents.budget}
            value={value}
            onChange={(e) => setValue(e.target.value)}
            error={!isValid}
            helperText={Messages.agents.budgetHelp}
            slotProps={{
              htmlInput: {
                min: 0,
                step: 0.01,
                'data-testid': `ai-agent-budget-input-${agent.name}`,
              },
            }}
            sx={{ mt: 1 }}
          />
        </DialogContent>
        <DialogActions>
          <Button variant="text" onClick={onClose}>
            {Messages.agents.cancel}
          </Button>
          <Button
            type="submit"
            variant="contained"
            disabled={!isValid}
            data-testid={`ai-agent-budget-submit-${agent.name}`}
          >
            {Messages.agents.setBudget}
          </Button>
        </DialogActions>
      </form>
    </Dialog>
  );
};

const AgentActionsMenu: FC<{
  agent: GovernedAgent;
  onAction: (action: AgentAction) => void;
}> = ({ agent, onAction }) => {
  const [anchorEl, setAnchorEl] = useState<HTMLElement | null>(null);
  const [budgetOpen, setBudgetOpen] = useState(false);
  const [removeOpen, setRemoveOpen] = useState(false);
  const open = Boolean(anchorEl);
  const menuId = `ai-agent-actions-menu-${agent.name}`;
  const buttonId = `ai-agent-actions-${agent.name}`;
  const close = () => setAnchorEl(null);

  return (
    <>
      <Tooltip title={Messages.agents.moreActions}>
        <IconButton
          id={buttonId}
          aria-label={Messages.agents.actionsFor(agent.name)}
          aria-haspopup="menu"
          aria-controls={open ? menuId : undefined}
          aria-expanded={open || undefined}
          onClick={(e) => setAnchorEl(e.currentTarget)}
          data-testid={buttonId}
        >
          <MoreVertIcon />
        </IconButton>
      </Tooltip>
      <Menu
        id={menuId}
        anchorEl={anchorEl}
        open={open}
        onClose={close}
        anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }}
        transformOrigin={{ vertical: 'top', horizontal: 'right' }}
        slotProps={{ list: { 'aria-labelledby': buttonId, dense: true } }}
      >
        <MenuItem
          onClick={() => {
            close();
            setBudgetOpen(true);
          }}
          data-testid={`ai-agent-budget-open-${agent.name}`}
        >
          <ListItemIcon>
            <PaidOutlinedIcon fontSize="small" />
          </ListItemIcon>
          <ListItemText>{Messages.agents.setBudgetMenu}</ListItemText>
        </MenuItem>
        <Divider />
        {agent.blocked ? (
          <MenuItem
            onClick={() => {
              close();
              onAction({ type: 'unblock', name: agent.name });
            }}
            data-testid={`ai-agent-unblock-${agent.name}`}
          >
            <ListItemIcon>
              <LockOpenOutlinedIcon fontSize="small" />
            </ListItemIcon>
            <ListItemText>{Messages.agents.unblock}</ListItemText>
          </MenuItem>
        ) : (
          <MenuItem
            onClick={() => {
              close();
              onAction({ type: 'block', name: agent.name });
            }}
            sx={{ color: 'error.main' }}
            data-testid={`ai-agent-block-${agent.name}`}
          >
            <ListItemIcon sx={{ color: 'inherit' }}>
              <BlockOutlinedIcon fontSize="small" />
            </ListItemIcon>
            <ListItemText>{Messages.agents.block}</ListItemText>
          </MenuItem>
        )}
        <Divider />
        <MenuItem
          onClick={() => {
            close();
            setRemoveOpen(true);
          }}
          sx={{ color: 'error.main' }}
          data-testid={`ai-agent-remove-${agent.name}`}
        >
          <ListItemIcon sx={{ color: 'inherit' }}>
            <DeleteOutlineIcon fontSize="small" />
          </ListItemIcon>
          <ListItemText>{Messages.agents.remove.menu}</ListItemText>
        </MenuItem>
      </Menu>
      {removeOpen && (
        <RemoveAgentDialog
          name={agent.name}
          onClose={() => setRemoveOpen(false)}
        />
      )}
      {budgetOpen && (
        <BudgetDialog
          agent={agent}
          onClose={() => setBudgetOpen(false)}
          onSubmit={(maxBudget) => {
            setBudgetOpen(false);
            onAction({ type: 'budget', name: agent.name, maxBudget });
          }}
        />
      )}
    </>
  );
};

export const AgentsTab: FC = () => {
  const { data, isLoading, error } = useGovernedAgents();
  const { mutate } = useAgentAction();
  const { tableProps } = useTableUrlState({ paramPrefix: 'agents' });
  const [adding, setAdding] = useState(false);

  const run = useCallback(
    (action: AgentAction) =>
      mutate(action, {
        onSuccess: ({ gateway }: AgentChangeResult) =>
          gateway === 'ok'
            ? enqueueSnackbar(doneMessage(action), { variant: 'success' })
            : enqueueSnackbar(Messages.agents.gatewayFailed(gateway), {
                variant: 'warning',
              }),
        onError: (e) =>
          enqueueSnackbar(governanceErrorMessage(e), { variant: 'error' }),
      }),
    [mutate]
  );

  const columns = useMemo<MRT_ColumnDef<GovernedAgent>[]>(
    () => [
      {
        accessorKey: 'name',
        header: Messages.agents.columns.name,
        Cell: ({ row: { original } }) => (
          <Stack>
            <Link
              component={RouterLink}
              to={aiAgentDashboardUrl(
                original.name,
                original.harness === 'claude-code'
              )}
              variant="body2"
              sx={{ fontWeight: 600 }}
              data-testid={`ai-agent-details-${original.name}`}
            >
              {original.name}
            </Link>
            {!original.hasLlmKey && (
              <Typography variant="caption" color="text.secondary">
                {Messages.agents.noLlmKey}
              </Typography>
            )}
          </Stack>
        ),
      },
      {
        id: 'identity',
        accessorFn: ({ identity }) => identity?.sub ?? '',
        header: Messages.agents.columns.identity,
        Cell: ({ row: { original } }) =>
          original.identity ? (
            <Tooltip
              title={Messages.agents.identityTooltip(
                original.identity.iss,
                original.identity.sub,
                formatTime(original.identity.lastSeen)
              )}
            >
              <Chip
                size="small"
                variant="outlined"
                color="success"
                label={Messages.agents.verified}
                data-testid={`ai-agent-identity-${original.name}`}
              />
            </Tooltip>
          ) : (
            <Typography variant="caption" color="text.secondary">
              {Messages.agents.notVerified}
            </Typography>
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
    ],
    [run]
  );

  return (
    <Stack sx={{ gap: 2 }}>
      {error && <GovernanceErrorAlert error={error} />}
      <Stack direction="row" sx={{ justifyContent: 'flex-end' }}>
        <Button
          variant="contained"
          startIcon={<AddIcon />}
          onClick={() => setAdding(true)}
          data-testid="ai-add-agent"
        >
          {Messages.add.title}
        </Button>
      </Stack>
      <DiscoveredAgents agents={(data ?? []).map(({ name }) => name)} />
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
        enableRowActions
        positionActionsColumn="last"
        renderRowActions={({ row }) => (
          <AgentActionsMenu agent={row.original} onAction={run} />
        )}
      />
      <ObservedAgents />
      {adding && <AddAgentDialog open onClose={() => setAdding(false)} />}
    </Stack>
  );
};
