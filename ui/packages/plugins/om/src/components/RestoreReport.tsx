/**
 * Copyright (C) 2026 Percona LLC
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <https://www.gnu.org/licenses/>.
 */

import type { ReactNode } from 'react';
import {
  Accordion,
  AccordionDetails,
  AccordionSummary,
  Alert,
  Button,
  Box,
  Chip,
  LinearProgress,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Typography,
} from '@mui/material';
import ExpandMoreIcon from '@mui/icons-material/ExpandMore';
import { BackupRisks } from './BackupRisksDialog';
import { DbNameList, DbText } from './DbText';
import { OmError } from './OmError';
import { exactTime, formatBytes, pluralize } from '../format';
import { useBackupRisks } from '../restoreHooks';
import {
  clientsRead,
  databaseGaps,
  isRiskFinding,
  otherWarnings,
  stopRisk,
} from '../restores';
import type {
  OmRestoreClient,
  OmRestoreComparison,
  OmRestoreComparisonResult,
  OmRestoreDatabase,
  OmRestoreDifferences,
  OmRestoreFinding,
  OmRestoreReport,
} from '../types';

/** One titled part of a report or a confirmation. */
export const RestorePart = ({
  title,
  testId,
  children,
}: {
  title: string;
  testId?: string;
  children: ReactNode;
}) => (
  <Stack sx={{ gap: 0.5 }} data-testid={testId}>
    <Typography
      variant="body2"
      component="h3"
      sx={{ fontWeight: 'fontWeightBold' }}
    >
      {title}
    </Typography>
    {children}
  </Stack>
);

/** Findings in the server's words, which can hold names from the database. */
export const RestoreFindings = ({
  findings,
  testId,
}: {
  findings: OmRestoreFinding[];
  testId?: string;
}) =>
  findings.length > 0 ? (
    <Alert severity="warning" data-testid={testId}>
      <Box component="ul" sx={{ m: 0, pl: 2.5 }}>
        {findings.map(({ code, text }) => (
          <li key={code}>
            <DbText value={text} />
          </li>
        ))}
      </Box>
    </Alert>
  ) : null;

/** The databases a restore drops, those the backup lacks first. */
export const RestoreDatabases = ({
  databases,
  comparison,
  reading = false,
}: {
  databases: OmRestoreDatabase[];
  /** What the check found; unset when its report is gone. */
  comparison: OmRestoreComparison | null | undefined;
  /** Whether what the check found is still being read. */
  reading?: boolean;
}) => {
  const missing = comparison?.databases_not_in_backup?.items ?? [];
  const lost = new Set(missing.map(({ name }) => name));
  const sorted = [
    ...databases.filter(({ name }) => lost.has(name)),
    ...databases.filter(({ name }) => !lost.has(name)),
  ];
  return (
    <RestorePart title="Databases deleted" testId="om-restore-databases">
      {sorted.length === 0 && (
        <Typography variant="body2">
          The cluster has no database that the restore deletes.
        </Typography>
      )}
      {sorted.length > 0 && lost.size > 0 && (
        <Typography variant="body2">
          Those marked Not in the backup are deleted for good.
        </Typography>
      )}
      <DbNameList
        names={sorted.map(({ name }) => name)}
        detail={(index) => {
          const { name, size_bytes: size } = sorted[index];
          return (
            <>
              {size ? ` ${formatBytes(size)}` : ' size not known'}
              {lost.has(name) && (
                <Chip
                  size="small"
                  color="error"
                  variant="outlined"
                  label="Not in the backup"
                  sx={{ ml: 1 }}
                />
              )}
            </>
          );
        }}
      />
      {!comparison && !reading && sorted.length > 0 && (
        <Alert severity="warning">
          PMM cannot tell which of them the backup lacks. Those are deleted for
          good.
        </Alert>
      )}
      {databaseGaps(comparison).map((text) => (
        <Alert key={text} severity="warning">
          {text}
        </Alert>
      ))}
    </RestorePart>
  );
};

/** The two risk lists of a backup in full, or the findings that name some of them when they cannot be read. */
export const RestoreRisks = ({
  backupId,
  findings,
}: {
  backupId: string;
  findings: OmRestoreFinding[] | null | undefined;
}) => {
  const risks = useBackupRisks(backupId);
  return (
    <RestorePart title="Risks of this backup" testId="om-restore-risks">
      {risks.isPending && (
        <LinearProgress aria-label="Reading the collections at risk" />
      )}
      {risks.data && <BackupRisks risks={risks.data} />}
      {risks.isError && !risks.data && (
        <>
          <OmError
            placement="item"
            severity="warning"
            title="Could not read all collections at risk"
            messages={risks.error.message}
            action={
              <Button
                color="inherit"
                size="small"
                disabled={risks.isFetching}
                onClick={() => void risks.refetch()}
              >
                Try again
              </Button>
            }
          />
          <RestoreFindings findings={(findings ?? []).filter(isRiskFinding)} />
        </>
      )}
    </RestorePart>
  );
};

export const ClientsTable = ({ clients }: { clients: OmRestoreClient[] }) => (
  <TableContainer>
    <Table size="small" aria-label="Connected applications">
      <TableHead>
        <TableRow>
          <TableCell>Application (as it calls itself)</TableCell>
          <TableCell>User</TableCell>
          <TableCell align="right">Connections</TableCell>
          <TableCell align="right">Active</TableCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {clients.map((client, index) => (
          <TableRow key={index}>
            <TableCell>
              {client.application ? (
                <DbText value={client.application} name />
              ) : (
                'No name'
              )}
            </TableCell>
            <TableCell>
              {client.user ? (
                <DbText value={client.user} name />
              ) : (
                'Not logged in'
              )}
            </TableCell>
            <TableCell align="right">{client.connections}</TableCell>
            <TableCell align="right">{client.active}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  </TableContainer>
);

/** The applications that were connected when the check read the cluster. */
export const RestoreClients = ({ report }: { report: OmRestoreReport }) => {
  const at = exactTime(report.captured_at);
  const count = report.client_connections;
  const read = clientsRead(report);
  return (
    <RestorePart title="Connected applications" testId="om-restore-clients">
      {!read && (
        <Alert severity="warning">
          PMM could not read which applications are connected.
        </Alert>
      )}
      {read && count === 0 && (
        <Typography variant="body2">
          No application was connected at {at}.
        </Typography>
      )}
      {read && count > 0 && (
        <>
          <Typography variant="body2">
            {count} {pluralize(count, 'connection')}, read at {at}.
            {report.clients_truncated && ' Not all are listed.'}
          </Typography>
          <ClientsTable clients={report.clients ?? []} />
        </>
      )}
    </RestorePart>
  );
};

type DifferenceKind = Exclude<
  keyof OmRestoreComparison,
  'result' | 'databases_dropped' | 'not_compared'
>;

/** What each kind of difference means before a restore. */
const DIFFERENCES: Partial<Record<DifferenceKind, string>> = {
  namespaces_extra: 'Collections that are deleted for good',
  namespaces_missing: 'Collections that come back',
  namespaces_kept: 'Collections of the admin database that stay',
  options_differ: 'Collections whose type or options differ',
  indexes_extra: 'Indexes that are deleted',
  indexes_missing: 'Indexes that come back',
  indexes_differ: 'Indexes that differ',
  users_removed: 'Users that are removed',
  users_returning: 'Users that come back',
  roles_removed: 'Roles that are removed',
  roles_returning: 'Roles that come back',
};

/** The same kinds in the words for a cluster that was restored. */
const DIFFERENCES_AFTER: Partial<Record<DifferenceKind, string>> = {
  namespaces_extra: 'Collections that the backup does not have',
  namespaces_missing: 'Collections that are missing',
  namespaces_kept: 'Collections of the admin database that stayed',
  options_differ: 'Collections whose type or options differ',
  indexes_extra: 'Indexes that the backup does not have',
  indexes_missing: 'Indexes that are missing',
  indexes_differ: 'Indexes that differ',
  users_removed: 'Users that the backup does not have',
  users_returning: 'Users that are missing',
  roles_removed: 'Roles that the backup does not have',
  roles_returning: 'Roles that are missing',
};

const RESULT_TEXT: Record<OmRestoreComparisonResult, string> = {
  RESTORE_COMPARISON_RESULT_UNSPECIFIED:
    'PMM could not compare the cluster with the backup.',
  RESTORE_COMPARISON_RESULT_DIFFERS: 'The cluster differs from the backup.',
  RESTORE_COMPARISON_RESULT_INCOMPLETE:
    'PMM found no difference, but could not compare everything.',
  RESTORE_COMPARISON_RESULT_MATCHES_COMPARED:
    'Collections, indexes and the names of users match. PMM does not compare documents.',
};

const DifferenceList = ({ found }: { found: OmRestoreDifferences }) => {
  const items = found.items ?? [];
  return (
    <DbNameList
      names={items.map(({ name }) => name)}
      total={found.total}
      detail={(index) => {
        const { index: indexName, fields } = items[index];
        return (
          <>
            {indexName && (
              <>
                {', index '}
                <DbText value={indexName} name />
              </>
            )}
            {!!fields?.length && (
              <>
                {': '}
                <DbText value={fields.join(', ')} />
              </>
            )}
          </>
        );
      }}
    />
  );
};

/** How the cluster and the backup differ, by kind and with counts, and what was not compared, both closed at first. */
export const RestoreDifferencesView = ({
  comparison,
  after = false,
}: {
  comparison: OmRestoreComparison;
  /** Whether it was compared after the restore. */
  after?: boolean;
}) => {
  const titles = after ? DIFFERENCES_AFTER : DIFFERENCES;
  const kinds = (Object.keys(DIFFERENCES) as DifferenceKind[]).filter(
    (kind) => comparison[kind]?.total
  );
  const open = comparison.not_compared ?? [];
  const notCompared = [
    ...open.filter((item) => item.unknown),
    ...open.filter((item) => !item.unknown),
  ];
  return (
    <RestorePart
      title="Compared with the backup"
      testId="om-restore-comparison"
    >
      <Typography variant="body2">
        {RESULT_TEXT[comparison.result] ??
          RESULT_TEXT.RESTORE_COMPARISON_RESULT_UNSPECIFIED}
      </Typography>
      {kinds.length > 0 && (
        <Accordion disableGutters variant="outlined">
          <AccordionSummary expandIcon={<ExpandMoreIcon />}>
            Differences
          </AccordionSummary>
          <AccordionDetails>
            <Stack sx={{ gap: 1.5 }}>
              {kinds.map((kind) => {
                const found = comparison[kind] as OmRestoreDifferences;
                return (
                  <RestorePart
                    key={kind}
                    title={`${titles[kind]} (${found.total})`}
                  >
                    <DifferenceList found={found} />
                  </RestorePart>
                );
              })}
            </Stack>
          </AccordionDetails>
        </Accordion>
      )}
      {notCompared.length > 0 && (
        <Accordion disableGutters variant="outlined">
          <AccordionSummary expandIcon={<ExpandMoreIcon />}>
            Not compared ({notCompared.length})
          </AccordionSummary>
          <AccordionDetails>
            <Stack sx={{ gap: 1 }}>
              {notCompared.map(({ code, text, items }) => (
                <Box key={code}>
                  <DbText value={text} />
                  {!!items?.total && <DifferenceList found={items} />}
                </Box>
              ))}
            </Stack>
          </AccordionDetails>
        </Accordion>
      )}
    </RestorePart>
  );
};

const VERDICT = {
  found:
    'A restore of this backup can stop after the current data is deleted. Choose another backup if you can. The restore replaces all data of the cluster.',
  unknown:
    'This backup can be restored, but PMM cannot tell whether it can stop after the current data is deleted. The restore replaces all data of the cluster.',
  none: 'This backup can be restored. The restore replaces all data of the cluster.',
};

/** What a restore of a backup would change, in the order in which it matters. */
export const RestoreReport = ({ report }: { report: OmRestoreReport }) => {
  const { comparison } = report;
  const at = exactTime(report.restore_to);
  const lastWrite = exactTime(report.last_write);
  const risk = stopRisk(useBackupRisks(report.backup_id).data, report.findings);
  return (
    <Stack sx={{ gap: 2 }}>
      {report.restorable ? (
        <Alert
          severity={risk === 'none' ? 'info' : 'warning'}
          data-testid="om-restore-verdict"
        >
          {VERDICT[risk]}
        </Alert>
      ) : (
        <Box data-testid="om-restore-verdict">
          <OmError
            placement="load"
            title="This backup cannot be restored now. Solve these first:"
            messages={(report.findings ?? [])
              .filter((finding) => finding.blocking)
              .map(({ code, text }) => (
                <DbText key={code} value={text} />
              ))}
          />
        </Box>
      )}
      <RestorePart title="What you lose" testId="om-restore-loss">
        <Typography variant="body2">
          The cluster goes back to {at || 'the time of the backup'}. Everything
          written since then is lost.
        </Typography>
        <Typography variant="body2">
          {lastWrite
            ? `Last write: ${lastWrite}.`
            : 'PMM could not read when the cluster was last written.'}
        </Typography>
      </RestorePart>
      {comparison && (
        <RestoreDatabases
          databases={comparison.databases_dropped ?? []}
          comparison={comparison}
        />
      )}
      <RestoreRisks backupId={report.backup_id} findings={report.findings} />
      <RestoreClients report={report} />
      <RestoreFindings
        findings={otherWarnings(report)}
        testId="om-restore-warnings"
      />
      {comparison && <RestoreDifferencesView comparison={comparison} />}
    </Stack>
  );
};
