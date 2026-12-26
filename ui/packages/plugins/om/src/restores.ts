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

import { exactTime } from './format';
import type {
  OmBackup,
  OmRestoreComparison,
  OmRestoreFinding,
  OmRestoreReport,
} from './types';

/** How long the server takes a check as a base for a restore (ms). */
const CHECK_MAX_AGE_MS = 60 * 60 * 1000;

/** Whether a check is too old to start a restore from. */
export const isCheckTooOld = (report: OmRestoreReport, now: number): boolean =>
  now - Date.parse(report.captured_at) > CHECK_MAX_AGE_MS;

/** The findings that name a few of the collections at risk, which the backup's own lists name all. */
const RISK_FINDINGS = [
  'namespaces_at_risk',
  'restore_may_stop',
  'renames_unknown',
  'restore_may_stop_unknown',
];

export const isRiskFinding = ({ code }: OmRestoreFinding): boolean =>
  RISK_FINDINGS.includes(code);

const CLIENTS_UNREAD = 'clients_unknown';
const CLIENT_FINDINGS = ['clients_connected', CLIENTS_UNREAD];

/** Whether a check read which applications are connected; one that never read the cluster says nothing of it. */
export const clientsRead = (report: OmRestoreReport): boolean =>
  !!report.comparison &&
  !report.findings?.some(({ code }) => code === CLIENTS_UNREAD);

/** What is left of a report's findings once those with a part of their own are gone. */
export const otherWarnings = (report: OmRestoreReport): OmRestoreFinding[] =>
  (report.findings ?? []).filter(
    (finding) =>
      !finding.blocking &&
      !isRiskFinding(finding) &&
      !CLIENT_FINDINGS.includes(finding.code)
  );

/** What the comparison leaves open that makes its list of databases incomplete. */
const DATABASES_CUT = 'cluster_databases_cut';
const BACKUP_UNKNOWN = [
  'backup_contents_unknown',
  'backup_not_read',
  'backup_namespaces_cut',
];

const leavesOpen = (
  comparison: OmRestoreComparison | null | undefined,
  codes: string[]
): boolean =>
  !!comparison?.not_compared?.some(({ code }) => codes.includes(code));

/** What a list of the databases a restore drops cannot tell, in words. */
export const databaseGaps = (
  comparison: OmRestoreComparison | null | undefined
): string[] => [
  ...(leavesOpen(comparison, [DATABASES_CUT])
    ? [
        'The cluster has more databases than PMM reads. The restore drops those too.',
      ]
    : []),
  ...(leavesOpen(comparison, BACKUP_UNKNOWN)
    ? [
        'PMM does not know all that the backup holds, so it may lack more of these databases.',
      ]
    : []),
];

/** When a backup brings the data back to, or its name where that is not known. */
export const restorePoint = (
  backup: Pick<OmBackup, 'restore_to' | 'name'> | null | undefined,
  name = ''
): string => exactTime(backup?.restore_to) || backup?.name || name;
