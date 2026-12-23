import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import Link from '@mui/material/Link';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { Dialog, DialogTitle } from '@percona/peak-ui';
import { useControlPlaneSettings } from 'hooks/api/useAiControlPlane';
import { useAddAgent, useHarnessOptions } from 'hooks/api/useAiGovernance';
import { PMM_AI_SETTINGS_PATH } from 'lib/constants';
import { type FC, useState } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import type {
  AgentHarness,
  AgentSetup,
  NewAgent,
} from 'types/aiGovernance.types';
import { Messages } from '../AiAgentsPage.messages';
import { governanceErrorMessage } from '../aiAgents.utils';

const NAME = /^[a-z][a-z0-9-]{1,40}$/;
const DEFAULT_BUDGET = 5;

const CopyBlock: FC<{ label: string; text: string; testId: string }> = ({
  label,
  text,
  testId,
}) => {
  const [copied, setCopied] = useState(false);

  return (
    <Stack sx={{ gap: 0.5 }}>
      <Stack
        direction="row"
        sx={{ alignItems: 'center', justifyContent: 'space-between' }}
      >
        <Typography variant="subtitle2">{label}</Typography>
        <Button
          size="small"
          onClick={() =>
            navigator.clipboard
              ?.writeText(text)
              .then(() => setCopied(true))
              .catch(() => setCopied(false))
          }
          data-testid={`${testId}-copy`}
        >
          {copied ? Messages.add.copied : Messages.add.copy}
        </Button>
      </Stack>
      <Box
        component="pre"
        sx={{
          m: 0,
          p: 1.5,
          maxHeight: 260,
          overflow: 'auto',
          bgcolor: 'action.hover',
          border: 1,
          borderColor: 'divider',
          borderRadius: 1,
          fontSize: 13.5,
          whiteSpace: 'pre-wrap',
          wordBreak: 'break-all',
        }}
        data-testid={testId}
      >
        {text}
      </Box>
    </Stack>
  );
};

const SetupResult: FC<{ setup: AgentSetup }> = ({ setup }) => (
  <Stack sx={{ gap: 2 }} data-testid="ai-add-agent-result">
    <Alert severity="success">{Messages.add.created(setup.agent)}</Alert>
    <Alert severity="warning">{Messages.add.secretsOnce}</Alert>
    <CopyBlock
      label={Messages.add.prompt}
      text={setup.prompt}
      testId="ai-add-agent-prompt"
    />
    <CopyBlock
      label={Messages.add.env}
      text={Object.entries(setup.env)
        .map(([k, v]) => `export ${k}=${v}`)
        .join('\n')}
      testId="ai-add-agent-env"
    />
    <Link href={setup.dashboard} variant="body2">
      {Messages.add.dashboard}
    </Link>
  </Stack>
);

/** Adds an agent to PMM, or takes over one PMM only observed, and shows how to wire it up. */
export const AddAgentDialog: FC<{
  open: boolean;
  onClose: () => void;
  initial?: Partial<NewAgent>;
}> = ({ open, onClose, initial }) => {
  const [form, setForm] = useState<NewAgent>({
    name: initial?.name ?? '',
    harness: initial?.harness ?? 'claude-code',
    description: initial?.description ?? '',
    model: initial?.model ?? '',
    team: initial?.team ?? '',
    repo: initial?.repo ?? '',
    maxBudget: DEFAULT_BUDGET,
  });
  const { data: options } = useHarnessOptions();
  const { mutate, data: setup, error, isPending, reset } = useAddAgent();
  const settings = useControlPlaneSettings();
  const noGateway = settings.data?.gateway.source === 'none';
  const nameOk = NAME.test(form.name);
  const model =
    form.model && options?.models.includes(form.model)
      ? form.model
      : options?.models[0];
  const set = (patch: Partial<NewAgent>) =>
    setForm((f) => ({ ...f, ...patch }));
  const close = () => {
    reset();
    onClose();
  };

  return (
    <Dialog
      open={open}
      onClose={close}
      maxWidth="md"
      fullWidth
      data-testid="ai-add-agent-dialog"
    >
      <DialogTitle onClose={close}>{Messages.add.title}</DialogTitle>
      <DialogContent>
        {setup ? (
          <SetupResult setup={setup} />
        ) : (
          <Stack sx={{ gap: 2, pt: 1 }}>
            <Typography variant="body2" color="text.secondary">
              {Messages.add.help}
            </Typography>
            {noGateway && (
              <Alert severity="warning" data-testid="ai-add-agent-no-gateway">
                {Messages.add.noGateway}{' '}
                <Link
                  component={RouterLink}
                  to={PMM_AI_SETTINGS_PATH}
                  onClick={close}
                >
                  {Messages.add.setUpGateway}
                </Link>
              </Alert>
            )}
            {error && (
              <Alert severity="error">{governanceErrorMessage(error)}</Alert>
            )}
            <TextField
              label={Messages.add.name}
              value={form.name}
              onChange={(e) => set({ name: e.target.value.trim() })}
              error={!!form.name && !nameOk}
              helperText={Messages.add.nameHelp}
              disabled={!!initial?.name}
              slotProps={{ htmlInput: { 'data-testid': 'ai-add-agent-name' } }}
            />
            <TextField
              select
              label={Messages.add.harness}
              value={form.harness}
              onChange={(e) => set({ harness: e.target.value as AgentHarness })}
              slotProps={{
                htmlInput: { 'data-testid': 'ai-add-agent-harness' },
              }}
            >
              {(options?.harnesses ?? []).map((h) => (
                <MenuItem key={h.id} value={h.id}>
                  {h.name}
                </MenuItem>
              ))}
            </TextField>
            <TextField
              label={Messages.add.description}
              value={form.description}
              onChange={(e) => set({ description: e.target.value })}
            />
            <Stack direction="row" sx={{ gap: 2 }}>
              <TextField
                select
                label={Messages.add.model}
                value={model ?? ''}
                onChange={(e) => set({ model: e.target.value })}
                sx={{ flex: 1 }}
              >
                {(options?.models ?? []).map((m) => (
                  <MenuItem key={m} value={m}>
                    {m}
                  </MenuItem>
                ))}
              </TextField>
              <TextField
                type="number"
                label={Messages.add.budget}
                value={form.maxBudget}
                onChange={(e) => set({ maxBudget: Number(e.target.value) })}
                slotProps={{ htmlInput: { min: 0, step: 1 } }}
                sx={{ width: 180 }}
              />
            </Stack>
            <Stack direction="row" sx={{ gap: 2 }}>
              <TextField
                label={Messages.add.team}
                value={form.team}
                onChange={(e) => set({ team: e.target.value.trim() })}
                sx={{ flex: 1 }}
              />
              <TextField
                label={Messages.add.repo}
                value={form.repo}
                onChange={(e) => set({ repo: e.target.value.trim() })}
                sx={{ flex: 1 }}
              />
            </Stack>
          </Stack>
        )}
      </DialogContent>
      <DialogActions>
        {setup ? (
          <Button variant="contained" onClick={close}>
            {Messages.add.done}
          </Button>
        ) : (
          <>
            <Button onClick={close}>{Messages.agents.cancel}</Button>
            <Button
              variant="contained"
              disabled={!nameOk || isPending || noGateway}
              onClick={() =>
                mutate({
                  ...form,
                  model,
                })
              }
              data-testid="ai-add-agent-submit"
            >
              {Messages.add.submit}
            </Button>
          </>
        )}
      </DialogActions>
    </Dialog>
  );
};
