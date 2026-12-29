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

import { Typography } from '@mui/material';
import type { OmReleaseReport, OmReleaseStorageKey } from '../types';

/** What a release does to the hosts when it removes the storage key PMM placed there. */
export const RemovedStorageKeyText = ({ hosts }: { hosts?: string[] }) => (
  <Typography variant="body2">
    PMM removes the {hosts ? `storage key from ${hosts.join(', ')}` : 'key'} and
    restarts pbm-agent on each member, one at a time. The database is not
    restarted. Backups run by hand stop working until you give the hosts a key
    of their own.
  </Typography>
);

/** Who can use a storage key beside the released cluster, or null when only that one can. */
const keyOwner = ({
  scope,
  project_names: projects,
}: OmReleaseStorageKey): string | null => {
  const named = projects.map((name) => `"${name}"`).join(', ');
  const belongs = `This key belongs to the ${projects.length > 1 ? 'projects' : 'project'} ${named}`;
  switch (scope) {
    case 'OM_SETTING_SOURCE_CLUSTER':
      return null;
    case 'OM_SETTING_SOURCE_GLOBAL':
      return 'This key belongs to all clusters and other clusters can use it.';
    case 'OM_SETTING_SOURCE_PROJECT':
      return `${belongs} and other clusters can use it.`;
    default:
      return `${projects.length > 0 ? `${belongs}. ` : ''}PMM does not know whether other clusters use this key.`;
  }
};

/** What it means that the storage key PMM placed stays on the hosts of a released cluster, and who else can use it. */
export const KeptStorageKeyText = ({
  storageKey,
}: {
  storageKey: OmReleaseStorageKey;
}) => {
  const owner = keyOwner(storageKey);
  return (
    <>
      <Typography variant="body2">
        The key stays on {storageKey.hosts.join(', ')}.{' '}
        {storageKey.on_every_member
          ? 'Backups run by hand keep working.'
          : 'PMM does not know that every member has a working key, so backups run by hand may fail.'}{' '}
        PMM can no longer replace or remove it. Replace it at the storage
        provider when you no longer need it.
      </Typography>
      {owner && (
        <Typography variant="body2" sx={{ mt: 1 }}>
          {owner} The released hosts can still read, change and delete the
          backups of clusters that use it. When you replace the key, backups of
          this cluster stop.
        </Typography>
      )}
    </>
  );
};

/** Which hosts a release removed the storage key from, which still have it or may, and where PMM could not clean up. */
export const StorageKeyResultText = ({
  report,
  finished,
  started,
}: {
  report: OmReleaseReport;
  finished: boolean;
  /** Whether the release got past its check, so that it may have changed a host. */
  started: boolean;
}) => {
  const hosts = report.storage_key?.hosts ?? [];
  const left = hosts.filter((host) => !report.removed_hosts.includes(host));
  const lines: string[] = [];
  if (!started && left.length > 0) {
    lines.push(
      `This release changed nothing on the hosts. The storage key is or may still be on ${left.join(', ')}.`
    );
  }
  if (report.unread_hosts?.length) {
    lines.push(`PMM got no answer from ${report.unread_hosts.join(', ')}.`);
  }
  if (report.removed_hosts.length > 0) {
    lines.push(
      `The storage key was removed from ${report.removed_hosts.join(', ')}.`
    );
  }
  if (report.failed_hosts?.length) {
    lines.push(
      started
        ? `PMM could not remove the storage key from ${report.failed_hosts.join(', ')}.`
        : `The check did not pass for ${report.failed_hosts.join(', ')}.`
    );
  }
  if (started && left.length > 0) {
    lines.push(
      report.keep_storage_key && finished
        ? `The storage key stays on ${left.join(', ')}.`
        : `${left.join(', ')} may still hold the storage key.`
    );
  }
  if (report.uncleaned_hosts.length > 0) {
    lines.push(
      `PMM could not clean up on ${report.uncleaned_hosts.join(', ')}.`
    );
  }
  return lines.length > 0 ? (
    <Typography variant="body2" sx={{ mt: 1 }}>
      {lines.join(' ')}
    </Typography>
  ) : null;
};
