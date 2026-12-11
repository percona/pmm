import DeleteOutline from '@mui/icons-material/DeleteOutline';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import IconButton from '@mui/material/IconButton';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { useDbAccess, useSetDbAccess } from 'hooks/api/useAiControlPlane';
import { enqueueSnackbar } from 'notistack';
import { type FC, useState } from 'react';
import { governanceErrorMessage } from '../aiAgents.utils';
import { GovernanceErrorAlert } from '../components/GovernanceErrorAlert';
import { Section } from '../shared/components';
import { Messages } from './settings.messages';

const D = Messages.database;
const ALL_SERVICES = '*';

export const DbAccessSettings: FC<{ isAdmin: boolean }> = ({ isAdmin }) => {
  const { data, isLoading, error } = useDbAccess();
  const { mutate, isPending } = useSetDbAccess();
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [role, setRole] = useState('');
  const [rolePassword, setRolePassword] = useState('');
  const notify = (after: () => void) => ({
    onSuccess: () => {
      after();
      enqueueSnackbar(Messages.saved, { variant: 'success' });
    },
    onError: (err: unknown) =>
      enqueueSnackbar(governanceErrorMessage(err), { variant: 'error' }),
  });
  const admins = Object.entries(data?.admin ?? {});

  return (
    <Stack sx={{ gap: 2.5 }} data-testid="ai-settings-database">
      <Typography
        variant="body2"
        sx={{ color: 'text.secondary', maxWidth: 900 }}
      >
        {D.intro}
      </Typography>
      {error && <GovernanceErrorAlert error={error} />}
      {isLoading && <Skeleton variant="rounded" height={160} />}
      {data && (
        <Box
          sx={{
            display: 'grid',
            gap: 2.5,
            gridTemplateColumns: { xs: '1fr', lg: '1fr 1fr' },
            alignItems: 'start',
          }}
        >
          <Section title={D.admin} subtitle={D.adminHelp}>
            <Stack sx={{ gap: 2 }}>
              <Stack sx={{ gap: 0.5 }}>
                {admins.length ? (
                  admins.map(([svc, user]) => (
                    <Typography
                      key={svc}
                      variant="body2"
                      data-testid="ai-db-admin"
                    >
                      {D.perService(svc)}: <b>{user}</b>
                    </Typography>
                  ))
                ) : (
                  <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                    {D.adminNone}
                  </Typography>
                )}
              </Stack>
              {isAdmin && (
                <form
                  onSubmit={(e) => {
                    e.preventDefault();
                    mutate(
                      {
                        admin: {
                          [ALL_SERVICES]: {
                            username: username.trim(),
                            password,
                          },
                        },
                      },
                      notify(() => {
                        setUsername('');
                        setPassword('');
                      })
                    );
                  }}
                >
                  <Stack sx={{ gap: 2 }}>
                    <Box
                      sx={{
                        display: 'grid',
                        gap: 2,
                        gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr' },
                      }}
                    >
                      <TextField
                        size="small"
                        label={D.username}
                        value={username}
                        onChange={(e) => setUsername(e.target.value)}
                        slotProps={{
                          htmlInput: { 'data-testid': 'ai-db-admin-user' },
                        }}
                      />
                      <TextField
                        size="small"
                        type="password"
                        autoComplete="new-password"
                        label={D.password}
                        value={password}
                        onChange={(e) => setPassword(e.target.value)}
                        helperText={D.passwordHelp}
                        slotProps={{
                          htmlInput: { 'data-testid': 'ai-db-admin-password' },
                        }}
                      />
                    </Box>
                    <Box>
                      <Button
                        type="submit"
                        variant="contained"
                        size="small"
                        disabled={!username.trim() || !password || isPending}
                        data-testid="ai-db-admin-save"
                      >
                        {D.saveAdmin}
                      </Button>
                    </Box>
                  </Stack>
                </form>
              )}
            </Stack>
          </Section>
          <Section title={D.roles} subtitle={D.rolesHelp}>
            <Stack sx={{ gap: 2 }}>
              <Stack>
                {data.agentRoles.length ? (
                  data.agentRoles.map((r) => (
                    <Stack
                      key={r}
                      direction="row"
                      sx={{
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        py: 0.5,
                        borderBottom: 1,
                        borderColor: 'divider',
                      }}
                    >
                      <Box
                        component="code"
                        sx={{
                          fontFamily: 'Roboto Mono, monospace',
                          fontSize: 14,
                          color: 'text.primary',
                        }}
                      >
                        {r}
                      </Box>
                      {isAdmin && (
                        <IconButton
                          size="small"
                          aria-label={D.removeRole(r)}
                          disabled={isPending}
                          onClick={() =>
                            mutate(
                              { agentPasswords: { [r]: '' } },
                              notify(() => undefined)
                            )
                          }
                        >
                          <DeleteOutline fontSize="small" />
                        </IconButton>
                      )}
                    </Stack>
                  ))
                ) : (
                  <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                    {D.noRoles}
                  </Typography>
                )}
              </Stack>
              {isAdmin && (
                <form
                  onSubmit={(e) => {
                    e.preventDefault();
                    mutate(
                      { agentPasswords: { [role.trim()]: rolePassword } },
                      notify(() => {
                        setRole('');
                        setRolePassword('');
                      })
                    );
                  }}
                >
                  <Stack sx={{ gap: 2 }}>
                    <Box
                      sx={{
                        display: 'grid',
                        gap: 2,
                        gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr' },
                      }}
                    >
                      <TextField
                        size="small"
                        label={D.role}
                        value={role}
                        onChange={(e) => setRole(e.target.value)}
                        slotProps={{
                          htmlInput: { 'data-testid': 'ai-db-role' },
                        }}
                      />
                      <TextField
                        size="small"
                        type="password"
                        autoComplete="new-password"
                        label={D.password}
                        value={rolePassword}
                        onChange={(e) => setRolePassword(e.target.value)}
                        helperText={D.passwordHelp}
                      />
                    </Box>
                    <Box>
                      <Button
                        type="submit"
                        variant="outlined"
                        size="small"
                        disabled={!role.trim() || !rolePassword || isPending}
                      >
                        {D.addRole}
                      </Button>
                    </Box>
                  </Stack>
                </form>
              )}
            </Stack>
          </Section>
        </Box>
      )}
    </Stack>
  );
};
