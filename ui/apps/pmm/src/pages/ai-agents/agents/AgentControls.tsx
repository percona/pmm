import BlockOutlined from '@mui/icons-material/BlockOutlined';
import DeleteOutline from '@mui/icons-material/DeleteOutline';
import LockOpenOutlined from '@mui/icons-material/LockOpenOutlined';
import PaidOutlined from '@mui/icons-material/PaidOutlined';
import VisibilityOutlined from '@mui/icons-material/VisibilityOutlined';
import Alert from '@mui/material/Alert';
import AlertTitle from '@mui/material/AlertTitle';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Checkbox from '@mui/material/Checkbox';
import FormControlLabel from '@mui/material/FormControlLabel';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { alpha, useTheme } from '@mui/material/styles';
import { Chip } from '@percona/peak-ui';
import { useUser } from 'contexts/user';
import { useSetAgentPermissions } from 'hooks/api/useAiControlPlane';
import {
  type AgentAction,
  useAgentAction,
  useGovernedAgents,
} from 'hooks/api/useAiGovernance';
import {
  aiAgentUrl,
  PMM_AI_APPROVALS_PATH,
  PMM_AI_INVENTORY_PATH,
} from 'lib/constants';
import { enqueueSnackbar } from 'notistack';
import { type FC, type ReactNode, useState } from 'react';
import { Link as RouterLink, useNavigate } from 'react-router-dom';
import type { InventoryAgent } from 'types/aiControlPlane.types';
import { Messages as AiMessages } from '../AiAgentsPage.messages';
import { governanceErrorMessage } from '../aiAgents.utils';
import { BudgetDialog } from '../components/BudgetDialog';
import { RemoveAgentDialog } from '../components/RemoveAgentDialog';
import { AdminOnly, DoorChip, Section } from '../shared/components';
import { formatUsd } from '../shared/format';
import { AgentKeys } from './AgentKeys';
import { BlockAgentDialog } from './BlockAgentDialog';
import { Messages } from './agent.messages';

export const MCP_TOOLS = ['top_queries', 'explain', 'create_index', 'run_sql'];

const M = Messages.controls;

const SpendBar: FC<{ used: number }> = ({ used }) => {
  const theme = useTheme();
  const color =
    used >= 1
      ? theme.palette.error.main
      : used >= 0.8
        ? theme.palette.warning.main
        : theme.palette.primary.main;

  return (
    <Box
      role="progressbar"
      aria-valuenow={Math.round(used * 100)}
      aria-valuemin={0}
      aria-valuemax={100}
      data-testid="ai-controls-spend-bar"
      sx={{
        height: 6,
        borderRadius: 3,
        bgcolor: alpha(theme.palette.text.primary, 0.1),
      }}
    >
      <Box
        sx={{
          height: 6,
          borderRadius: 3,
          // A sliver stays visible so a small spend does not read as none.
          width: `${Math.max(used > 0 ? 2 : 0, Math.min(1, used) * 100)}%`,
          bgcolor: color,
        }}
      />
    </Box>
  );
};

const DoorCard: FC<{
  door: 'gateway' | 'database';
  on: boolean;
  title: string;
  text: string;
  children?: ReactNode;
}> = ({ door, on, title, text, children }) => (
  <Section
    testId={`ai-controls-${door}`}
    title={title}
    action={<DoorChip door={door} on={on} />}
  >
    <Typography
      variant="body2"
      sx={{
        color: on ? 'text.primary' : 'text.secondary',
        mb: on && children ? 2 : 0,
      }}
    >
      {text}
    </Typography>
    {on && children}
  </Section>
);

const DatabaseLinks: FC<{ name: string }> = ({ name }) => (
  <Stack direction="row" sx={{ gap: 2 }}>
    <Link component={RouterLink} to={PMM_AI_APPROVALS_PATH} variant="body2">
      {M.approvals}
    </Link>
    <Link
      component={RouterLink}
      to={`${aiAgentUrl(name)}?tab=data`}
      variant="body2"
    >
      {M.role}
    </Link>
  </Stack>
);

const ToolGrants: FC<{ name: string; granted: string[]; isAdmin: boolean }> = ({
  name,
  granted,
  isAdmin,
}) => {
  const [picked, setPicked] = useState(granted);
  const { mutate, isPending } = useSetAgentPermissions();
  const dirty = [...picked].sort().join() !== [...granted].sort().join();

  return (
    <Stack sx={{ gap: 1 }}>
      <Typography variant="subtitle2">{M.tools}</Typography>
      <Box
        sx={{
          display: 'grid',
          gridTemplateColumns: 'repeat(auto-fill, minmax(220px, 1fr))',
        }}
      >
        {MCP_TOOLS.map((tool) => (
          <FormControlLabel
            key={tool}
            disabled={!isAdmin}
            control={
              <Checkbox
                size="small"
                checked={picked.includes(tool)}
                onChange={(e) =>
                  setPicked(
                    e.target.checked
                      ? [...picked, tool]
                      : picked.filter((t) => t !== tool)
                  )
                }
                slotProps={{
                  input: { 'data-testid': `ai-tool-${tool}` } as object,
                }}
              />
            }
            label={
              <Typography variant="body2">
                {M.toolNames[tool] ?? tool}
              </Typography>
            }
          />
        ))}
      </Box>
      <Typography variant="caption" sx={{ color: 'text.secondary' }}>
        {M.toolsHelp}
      </Typography>
      {isAdmin && (
        <Box>
          <Button
            size="small"
            variant="outlined"
            disabled={!dirty || isPending}
            data-testid="ai-tools-save"
            onClick={() =>
              mutate(
                { name, permissions: picked },
                {
                  onSuccess: () =>
                    enqueueSnackbar(M.toolsSaved(name), { variant: 'success' }),
                  onError: (e) =>
                    enqueueSnackbar(governanceErrorMessage(e), {
                      variant: 'error',
                    }),
                }
              )
            }
          >
            {M.saveTools}
          </Button>
        </Box>
      )}
    </Stack>
  );
};

const doneMessage = (action: AgentAction): string => {
  switch (action.type) {
    case 'block':
      return AiMessages.agents.blockedDone(action.name);
    case 'unblock':
      return AiMessages.agents.unblockedDone(action.name);
    case 'budget':
      return AiMessages.agents.budgetDone(action.name, action.maxBudget);
    default:
      return '';
  }
};

const RemoveSection: FC<{ name: string }> = ({ name }) => {
  const [open, setOpen] = useState(false);
  const navigate = useNavigate();

  return (
    <>
      <Section
        title={M.removeTitle}
        subtitle={M.removeHelp}
        action={
          <Button
            size="small"
            variant="outlined"
            color="error"
            startIcon={<DeleteOutline />}
            onClick={() => setOpen(true)}
            data-testid="ai-controls-remove"
          >
            {M.remove}
          </Button>
        }
      />
      {open && (
        <RemoveAgentDialog
          name={name}
          onClose={() => setOpen(false)}
          onRemoved={() => navigate(PMM_AI_INVENTORY_PATH)}
        />
      )}
    </>
  );
};

export const ObservedCard: FC<{ agent: InventoryAgent }> = ({ agent }) => {
  const { user } = useUser();
  const isAdmin = !!user?.isPMMAdmin;

  return (
    <Stack sx={{ gap: 2.5 }}>
      {agent.registered ? (
        <Alert severity="info" data-testid="ai-added-unused">
          <AlertTitle>{M.addedTitle}</AlertTitle>
          <Typography variant="body2">{M.addedText}</Typography>
        </Alert>
      ) : (
        <Alert
          severity="info"
          icon={<VisibilityOutlined />}
          data-testid="ai-observed-only"
        >
          <AlertTitle>{M.observedTitle}</AlertTitle>
          <Typography variant="body2" sx={{ mb: 1 }}>
            {agent.doors.database ? M.observedDoor : M.observedWhy}
          </Typography>
          {!agent.doors.database && (
            <Typography variant="body2">{M.observedHow}</Typography>
          )}
        </Alert>
      )}
      {agent.doors.database && (
        <DoorCard
          door="database"
          on
          title={M.databaseTitle}
          text={M.databaseOn}
        >
          <DatabaseLinks name={agent.name} />
        </DoorCard>
      )}
      {isAdmin && (agent.doors.gateway || agent.registered) && (
        <AgentKeys name={agent.name} agentBlocked={false} />
      )}
      {isAdmin && agent.registered && <RemoveSection name={agent.name} />}
    </Stack>
  );
};

export const AgentControls: FC<{ agent: InventoryAgent }> = ({ agent }) => {
  const { user } = useUser();
  const isAdmin = !!user?.isPMMAdmin;
  const governed = useGovernedAgents();
  const record = governed.data?.find((a) => a.name === agent.name);
  const { mutate, isPending } = useAgentAction();
  const [budgetOpen, setBudgetOpen] = useState(false);
  const [blockOpen, setBlockOpen] = useState(false);

  if (agent.kind === 'observed') {
    return <ObservedCard agent={agent} />;
  }

  const run = (action: AgentAction) =>
    mutate(action, {
      onSuccess: ({ gateway, keys }) => {
        if (gateway !== 'ok') {
          enqueueSnackbar(AiMessages.agents.gatewayFailed(gateway), {
            variant: 'warning',
          });
        } else if (keys?.startsWith('gateway error')) {
          enqueueSnackbar(M.keysFailed(keys), { variant: 'warning' });
        } else {
          enqueueSnackbar(doneMessage(action), { variant: 'success' });
        }
      },
      onError: (e) =>
        enqueueSnackbar(governanceErrorMessage(e), { variant: 'error' }),
    });

  const budget = record?.maxBudget ?? agent.budgetUsd;
  const spend = record ? record.spend : agent.spendUsd;
  const blocked = record ? record.blocked : agent.status === 'blocked';
  const used = budget && spend != null ? Math.min(1, spend / budget) : null;

  return (
    <Stack sx={{ gap: 2.5 }} data-testid="ai-controls">
      {!isAdmin && <AdminOnly />}
      {!governed.isLoading && !record && (
        <Alert severity="warning">{M.notInGovernance}</Alert>
      )}
      <Box
        sx={{
          display: 'grid',
          gap: 2.5,
          gridTemplateColumns: { xs: '1fr', lg: '1fr 1fr' },
          alignItems: 'start',
        }}
      >
        <DoorCard
          door="gateway"
          on={agent.doors.gateway}
          title={M.gatewayTitle}
          text={agent.doors.gateway ? M.gatewayOn : M.gatewayOff}
        >
          <Stack sx={{ gap: 2 }}>
            <Box>
              <Stack
                direction="row"
                sx={{ justifyContent: 'space-between', mb: 0.75 }}
              >
                <Typography variant="body2">{M.spend}</Typography>
                <Typography
                  variant="body2"
                  sx={{ fontVariantNumeric: 'tabular-nums', fontWeight: 600 }}
                  data-testid="ai-controls-spend"
                >
                  {budget != null && spend != null
                    ? M.spendOf(formatUsd(spend), formatUsd(budget))
                    : formatUsd(spend)}
                </Typography>
              </Stack>
              {used !== null ? (
                <SpendBar used={used} />
              ) : (
                <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                  {M.spendUnknown}
                </Typography>
              )}
            </Box>
            {agent.allowedModels.length > 0 && (
              <Box data-testid="ai-controls-allowed-models">
                <Typography variant="body2" sx={{ mb: 0.75 }}>
                  {M.allowedModels}
                </Typography>
                <Stack
                  direction="row"
                  sx={{ gap: 0.75, flexWrap: 'wrap', mb: 0.5 }}
                >
                  {agent.allowedModels.map((m) => (
                    <Chip key={m} size="small" variant="outlined" label={m} />
                  ))}
                </Stack>
                <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                  {M.allowedModelsHelp}
                </Typography>
              </Box>
            )}
            {blocked && (
              <Alert severity="error" sx={{ py: 0 }}>
                {M.blocked}
              </Alert>
            )}
            {isAdmin && record && (
              <Stack direction="row" sx={{ gap: 1, flexWrap: 'wrap' }}>
                <Button
                  size="small"
                  variant="outlined"
                  startIcon={<PaidOutlined />}
                  onClick={() => setBudgetOpen(true)}
                  data-testid="ai-controls-budget"
                >
                  {M.setBudget}
                </Button>
                {blocked ? (
                  <Button
                    size="small"
                    variant="outlined"
                    startIcon={<LockOpenOutlined />}
                    disabled={isPending}
                    onClick={() => run({ type: 'unblock', name: agent.name })}
                    data-testid="ai-controls-unblock"
                  >
                    {M.unblock}
                  </Button>
                ) : (
                  <Button
                    size="small"
                    variant="outlined"
                    color="error"
                    startIcon={<BlockOutlined />}
                    disabled={isPending}
                    onClick={() => setBlockOpen(true)}
                    data-testid="ai-controls-block"
                  >
                    {M.block}
                  </Button>
                )}
              </Stack>
            )}
          </Stack>
        </DoorCard>
        <DoorCard
          door="database"
          on={agent.doors.database}
          title={M.databaseTitle}
          text={agent.doors.database ? M.databaseOn : M.databaseOff}
        >
          <Stack sx={{ gap: 2 }}>
            {record && (
              <ToolGrants
                key={record.permissions.join()}
                name={agent.name}
                granted={record.permissions}
                isAdmin={isAdmin}
              />
            )}
            <DatabaseLinks name={agent.name} />
          </Stack>
        </DoorCard>
      </Box>
      {isAdmin && (record || agent.doors.gateway) && (
        <AgentKeys
          name={agent.name}
          agentBlocked={blocked}
          busy={isPending}
          onBlockRest={
            record ? () => run({ type: 'block', name: agent.name }) : undefined
          }
        />
      )}
      {isAdmin && record && <RemoveSection name={agent.name} />}
      {budgetOpen && record && (
        <BudgetDialog
          agent={record}
          onClose={() => setBudgetOpen(false)}
          onSubmit={(maxBudget) => {
            setBudgetOpen(false);
            run({ type: 'budget', name: agent.name, maxBudget });
          }}
        />
      )}
      {blockOpen && (
        <BlockAgentDialog
          name={agent.name}
          busy={isPending}
          onClose={() => setBlockOpen(false)}
          onConfirm={() => {
            setBlockOpen(false);
            run({ type: 'block', name: agent.name });
          }}
        />
      )}
    </Stack>
  );
};
