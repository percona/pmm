import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Checkbox from '@mui/material/Checkbox';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import FormControlLabel from '@mui/material/FormControlLabel';
import Link from '@mui/material/Link';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import {
  Chip,
  CodeCopyBlock,
  Dialog,
  DialogTitle,
  EmptyState,
} from '@percona/peak-ui';
import { useUser } from 'contexts/user';
import { useApplyDbRoleFix, useDbRoles } from 'hooks/api/useAiControlPlane';
import { aiAgentUrl } from 'lib/constants';
import { enqueueSnackbar } from 'notistack';
import { type FC, useState } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import type { DbRole } from 'types/aiControlPlane.types';
import { governanceErrorMessage } from '../aiAgents.utils';
import { GovernanceErrorAlert } from '../components/GovernanceErrorAlert';
import { Section, SeverityChip } from '../shared/components';
import { formatAgo } from '../shared/format';
import { SimpleTable } from '../shared/Tiles';
import { Messages } from './data.messages';

const SEVERITY_ORDER = { critical: 0, warning: 1, info: 2 };

const FixDialog: FC<{ role: DbRole; onClose: () => void }> = ({
  role,
  onClose,
}) => {
  const { user } = useUser();
  const isAdmin = !!user?.isPMMAdmin;
  const statements = role.findings.map((f) => f.fixSql).filter(Boolean);
  const [picked, setPicked] = useState<string[]>(statements);
  const { mutate, isPending } = useApplyDbRoleFix();
  const titleId = `ai-role-fix-${role.agent}`;

  return (
    <Dialog
      open
      onClose={onClose}
      maxWidth="md"
      fullWidth
      aria-labelledby={titleId}
      data-testid="ai-role-fix-dialog"
    >
      <DialogTitle id={titleId} onClose={onClose}>
        {Messages.roles.fixTitle(role.role)}
      </DialogTitle>
      <DialogContent>
        <Stack sx={{ gap: 2 }}>
          <Typography variant="body2" sx={{ color: 'text.secondary' }}>
            {Messages.roles.fixIntro}
          </Typography>
          {isAdmin ? (
            <Stack sx={{ gap: 0.5 }}>
              {statements.map((sql) => (
                <FormControlLabel
                  key={sql}
                  control={
                    <Checkbox
                      checked={picked.includes(sql)}
                      onChange={(e) =>
                        setPicked(
                          e.target.checked
                            ? [...picked, sql]
                            : picked.filter((s) => s !== sql)
                        )
                      }
                    />
                  }
                  label={
                    <Box
                      component="code"
                      sx={{
                        fontFamily: 'Roboto Mono, monospace',
                        fontSize: 14,
                        color: 'text.primary',
                      }}
                    >
                      {sql}
                    </Box>
                  }
                />
              ))}
            </Stack>
          ) : (
            <>
              <Alert severity="info">{Messages.roles.viewerFix}</Alert>
              <CodeCopyBlock message={statements.join('\n')} />
            </>
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button variant="text" onClick={onClose}>
          {Messages.roles.cancel}
        </Button>
        {isAdmin && (
          <Button
            variant="contained"
            color="error"
            disabled={!picked.length || isPending}
            data-testid="ai-role-fix-apply"
            onClick={() =>
              mutate(
                { agent: role.agent, statements: picked },
                {
                  onSuccess: (applied) => {
                    enqueueSnackbar(
                      Messages.roles.applied(applied.length, role.role),
                      { variant: 'success' }
                    );
                    onClose();
                  },
                  onError: (e) =>
                    enqueueSnackbar(governanceErrorMessage(e), {
                      variant: 'error',
                    }),
                }
              )
            }
          >
            {Messages.roles.apply}
          </Button>
        )}
      </DialogActions>
    </Dialog>
  );
};

interface GrantRow {
  object: string;
  privileges: string[];
  commands: string[];
}

const ROWS_SHOWN = 10;

export const RoleCard: FC<{ role: DbRole }> = ({ role }) => {
  const [fixing, setFixing] = useState(false);
  const [allRows, setAllRows] = useState(false);
  const usedBy = new Map(role.used.map((u) => [u.object, u.commands]));
  const rows: GrantRow[] = [
    ...role.grants.map((g) => ({
      object: g.object,
      privileges: g.privileges,
      commands: usedBy.get(g.object) ?? [],
    })),
    ...role.used
      .filter((u) => !role.grants.some((g) => g.object === u.object))
      .map((u) => ({ object: u.object, privileges: [], commands: u.commands })),
  ];
  const findings = [...role.findings].sort(
    (a, b) => SEVERITY_ORDER[a.severity] - SEVERITY_ORDER[b.severity]
  );
  const fixable = findings.some((f) => f.fixSql);

  return (
    <Section
      testId={`ai-role-${role.agent}`}
      title={
        <Stack
          direction="row"
          sx={{ gap: 1, alignItems: 'center', flexWrap: 'wrap' }}
        >
          <Box component="span" sx={{ fontFamily: 'Roboto Mono, monospace' }}>
            {role.role}
          </Box>
          <Typography
            component="span"
            variant="body2"
            sx={{ color: 'text.secondary' }}
          >
            <Link component={RouterLink} to={aiAgentUrl(role.agent)}>
              {role.agent}
            </Link>
            {' · '}
            {[role.database, role.serviceName].filter(Boolean).join(' on ')}
          </Typography>
        </Stack>
      }
      subtitle={
        role.checkedAt
          ? Messages.roles.checked(formatAgo(role.checkedAt))
          : undefined
      }
      action={
        fixable && (
          <Button
            variant="outlined"
            size="small"
            onClick={() => setFixing(true)}
            data-testid={`ai-role-review-${role.agent}`}
          >
            {Messages.roles.reviewFix}
          </Button>
        )
      }
    >
      {role.error && (
        <Alert
          severity="warning"
          sx={{ mb: 2 }}
          data-testid={`ai-role-error-${role.agent}`}
        >
          {Messages.roles.cannotInspect(role.error)}
        </Alert>
      )}
      <Stack direction="row" sx={{ gap: 0.75, flexWrap: 'wrap', mb: 2 }}>
        <Chip
          size="small"
          variant="outlined"
          label={role.canLogin ? Messages.roles.login : Messages.roles.noLogin}
        />
        {role.superuser && (
          <Chip size="small" color="error" label={Messages.roles.superuser} />
        )}
        {role.bypassRls && (
          <Chip size="small" color="error" label={Messages.roles.bypassRls} />
        )}
      </Stack>
      <Box
        sx={{
          display: 'grid',
          gap: 2.5,
          gridTemplateColumns: {
            xs: '1fr',
            lg: 'minmax(0, 3fr) minmax(0, 2fr)',
          },
        }}
      >
        <Box
          sx={{
            border: 1,
            borderColor: 'divider',
            borderRadius: 1.5,
            overflow: 'hidden',
          }}
        >
          <SimpleTable<GrantRow>
            rows={allRows ? rows : rows.slice(0, ROWS_SHOWN)}
            rowKey={(r) => r.object}
            empty={null}
            columns={[
              {
                key: 'object',
                header: Messages.roles.object,
                width: '28%',
                render: (r) => (
                  <Box
                    component="span"
                    title={r.object}
                    sx={{
                      fontFamily: 'Roboto Mono, monospace',
                      fontSize: 14,
                      whiteSpace: 'nowrap',
                    }}
                  >
                    {r.object}
                  </Box>
                ),
              },
              {
                key: 'grants',
                header: Messages.roles.grants,
                width: '42%',
                render: (r) => (
                  <Stack
                    direction="row"
                    sx={{ gap: 0.5, flexWrap: 'wrap', py: 0.25 }}
                  >
                    {r.privileges.map((p) => {
                      const used =
                        p === 'ALL'
                          ? r.commands.length > 0
                          : r.commands.some(
                              (c) => c === p || c.startsWith(`${p} `)
                            );
                      return (
                        <Chip
                          key={p}
                          size="small"
                          variant="outlined"
                          color={used ? 'default' : 'warning'}
                          label={p}
                          title={used ? undefined : Messages.roles.neverUsed}
                        />
                      );
                    })}
                  </Stack>
                ),
              },
              {
                key: 'used',
                header: Messages.roles.used,
                render: (r) =>
                  r.commands.length ? (
                    <Stack direction="row" sx={{ gap: 0.5, flexWrap: 'wrap' }}>
                      {r.commands.map((c) => (
                        <Chip
                          key={c}
                          size="small"
                          color="success"
                          variant="outlined"
                          label={c}
                        />
                      ))}
                    </Stack>
                  ) : (
                    <Typography
                      variant="body2"
                      sx={{ color: 'text.secondary' }}
                    >
                      {Messages.roles.neverUsed}
                    </Typography>
                  ),
              },
            ]}
          />
          {rows.length > ROWS_SHOWN && (
            <Box sx={{ borderTop: 1, borderColor: 'divider', px: 1, py: 0.5 }}>
              <Button
                size="small"
                onClick={() => setAllRows(!allRows)}
                data-testid={`ai-role-rows-${role.agent}`}
              >
                {allRows
                  ? Messages.roles.fewerRows
                  : Messages.roles.allRows(rows.length)}
              </Button>
            </Box>
          )}
        </Box>
        <Stack sx={{ gap: 1.25 }}>
          <Typography variant="subtitle2">
            {role.error && !findings.length
              ? Messages.roles.findingsUnknown
              : Messages.roles.findings(findings.length)}
          </Typography>
          {findings.length ? (
            findings.map((f) => (
              <Stack
                key={f.text}
                direction="row"
                sx={{ gap: 1, alignItems: 'flex-start' }}
              >
                <Box sx={{ width: 76, flexShrink: 0 }}>
                  <SeverityChip severity={f.severity} />
                </Box>
                <Typography variant="body2">{f.text}</Typography>
              </Stack>
            ))
          ) : (
            <Typography variant="body2" sx={{ color: 'text.secondary' }}>
              {role.error
                ? Messages.roles.findingsNeedAccess
                : Messages.roles.noFindings}
            </Typography>
          )}
        </Stack>
      </Box>
      {fixing && <FixDialog role={role} onClose={() => setFixing(false)} />}
    </Section>
  );
};

export const DbRolesTab: FC<{ agent?: string }> = ({ agent }) => {
  const { data, isLoading, error } = useDbRoles();
  const roles = (data ?? []).filter((r) => !agent || r.agent === agent);

  return (
    <Stack sx={{ gap: 2 }} data-testid="ai-db-roles">
      {!agent && (
        <Typography variant="body2" sx={{ color: 'text.secondary' }}>
          {Messages.roles.intro}
        </Typography>
      )}
      {error && <GovernanceErrorAlert error={error} />}
      {isLoading && <Skeleton variant="rounded" height={180} />}
      {!isLoading && !error && !roles.length && (
        <Section>
          <EmptyState
            size="small"
            illustration="nothing-found"
            title={Messages.roles.empty}
            description={Messages.roles.emptyHint}
          />
        </Section>
      )}
      {roles.map((r) => (
        <RoleCard key={`${r.agent}-${r.role}-${r.database}`} role={r} />
      ))}
    </Stack>
  );
};
