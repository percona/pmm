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

import { useState } from 'react';
import { Alert, Button, Stack, Typography } from '@mui/material';
import { useAuth } from '@pmm-extensions/api';
import { OmError, type OmErrorPlacement } from './OmError';
import { exactTime, pluralize } from '../format';
import {
  useConfirmStorageKeyReplaced,
  useStorageKeys,
} from '../storageKeyHooks';
import type {
  OmMemberStorageKey,
  OmMemberStorageKeyState,
  OmStorageKeyCluster,
  OmStorageKeyNotice,
} from '../types';

const MEMBER_KEY_TEXT: Partial<Record<OmMemberStorageKeyState, string>> = {
  MEMBER_STORAGE_KEY_STATE_IN_PLACE: 'has the storage key',
  MEMBER_STORAGE_KEY_STATE_OTHER_KEY: 'has another storage key',
  MEMBER_STORAGE_KEY_STATE_MISSING: 'has no storage key',
  MEMBER_STORAGE_KEY_STATE_OVERRIDDEN:
    'has the storage key, but pbm-agent does not run with it',
  MEMBER_STORAGE_KEY_STATE_NOT_KNOWN: 'is not known to have the storage key',
};

const hostNames = (cluster: OmStorageKeyCluster) =>
  cluster.hosts
    .map(({ host, not_known_since: since }) =>
      since ? `${host} (not known since ${exactTime(since)})` : host
    )
    .join(', ');

/** Where a key is on one cluster, and what that means for revoking it. */
const clusterText = (cluster: OmStorageKeyCluster, inUse: boolean): string => {
  const hosts = hostNames(cluster);
  const key = inUse ? "PMM's key" : 'the old key';
  if (cluster.managed) {
    return `${inUse ? "PMM's key" : "PMM's old key"} is or may still be in use on ${hosts} of ${cluster.name}.`;
  }
  if (cluster.kept_at) {
    return `The key was kept on ${hosts} when ${cluster.name} was released${
      cluster.kept_by ? ` by ${cluster.kept_by}` : ''
    } on ${exactTime(cluster.kept_at)}. Its backups stop when you revoke the key.`;
  }
  return `${cluster.name} is not managed by PMM and still has ${key} on ${hosts}. Its backups stop when you revoke the key. Give its hosts a key of their own first.`;
};

const keyTitle = (notice: OmStorageKeyNotice): string => {
  const unmanaged = notice.clusters.some((cluster) => !cluster.managed);
  if (notice.answered_by) {
    return 'Marked as replaced at the storage provider';
  }
  switch (notice.status) {
    case 'STORAGE_KEY_STATUS_REVOKE':
      return 'You can now revoke the old key';
    case 'STORAGE_KEY_STATUS_CANNOT_TELL':
      return 'PMM cannot tell whether you can revoke the old key';
    case 'STORAGE_KEY_STATUS_KEPT':
      return 'A storage key stays on released hosts by choice';
    default:
      return unmanaged && notice.in_use
        ? 'The storage key is also on hosts PMM does not manage'
        : `Do not revoke the ${notice.in_use ? 'storage' : 'old'} key yet${
            unmanaged ? ': it is also on hosts PMM does not manage' : ''
          }`;
  }
};

/** Whether nothing goes wrong when a person leaves the key as it is. */
const isCalm = ({ status }: OmStorageKeyNotice) =>
  status === 'STORAGE_KEY_STATUS_REVOKE' ||
  status === 'STORAGE_KEY_STATUS_KEPT';

const keyScope = (notice: OmStorageKeyNotice): string => {
  switch (notice.scope) {
    case 'OM_SETTING_SOURCE_GLOBAL':
      return 'The key was typed for all clusters.';
    case 'OM_SETTING_SOURCE_PROJECT':
      return `The key was typed for the project "${notice.project_name}".`;
    default:
      return '';
  }
};

/** Says that the storage keys could not be read, with a control to read them again. */
const StorageKeysError = ({
  placement,
  message,
  onRetry,
}: {
  placement: OmErrorPlacement;
  message: string;
  onRetry: () => unknown;
}) => (
  <OmError
    placement={placement}
    severity="warning"
    title="Could not read where the storage keys are"
    messages={message}
    action={
      <Button color="inherit" size="small" onClick={() => void onRetry()}>
        Try again
      </Button>
    }
  />
);

/** One storage key PMM placed: where it still is, whether it can be revoked, and the answer that it is replaced. */
const StorageKeyNotice = ({ notice }: { notice: OmStorageKeyNotice }) => {
  const { canMutate } = useAuth();
  const confirm = useConfirmStorageKeyReplaced();
  const [asking, setAsking] = useState<'replaced' | 'secret'>();
  const answered = Boolean(notice.answered_by);
  const calm = answered || isCalm(notice);
  const scope = keyScope(notice);
  return (
    <Alert
      severity={calm ? 'info' : 'warning'}
      data-testid="om-storage-key-notice"
    >
      <Typography variant="subtitle2">{keyTitle(notice)}</Typography>
      {notice.clusters.map((cluster) => (
        <Typography key={cluster.cluster_id} variant="body2">
          {clusterText(cluster, notice.in_use)}
        </Typography>
      ))}
      {!answered && notice.same_key_in_use && (
        <Typography variant="body2">
          The same key was typed in PMM more than once and is still in use.
          Replace it everywhere before you revoke it.
        </Typography>
      )}
      {!answered && notice.status === 'STORAGE_KEY_STATUS_CANNOT_TELL' && (
        <Typography variant="body2">
          The same key may have been typed in PMM again and still be in use.
          Check that at the storage provider before you revoke it.
        </Typography>
      )}
      {scope && <Typography variant="body2">{scope}</Typography>}
      {answered && notice.answered_at && (
        <Typography variant="body2">
          Said by {notice.answered_by} on {exactTime(notice.answered_at)}. The
          key files may still be on the hosts.
        </Typography>
      )}
      {confirm.isError && (
        <OmError
          placement="item"
          title="Could not record that the key is replaced"
          messages={confirm.error.message}
        />
      )}
      {canMutate && !answered && !notice.in_use && !asking && (
        <>
          <Button
            size="small"
            color="inherit"
            onClick={() => setAsking('replaced')}
          >
            I have replaced this key at the provider
          </Button>
          {notice.secret_can_change && (
            <Button
              size="small"
              color="inherit"
              onClick={() => setAsking('secret')}
            >
              Only its secret was changed there
            </Button>
          )}
        </>
      )}
      {canMutate && !answered && !notice.in_use && asking && (
        <Stack spacing={1} sx={{ mt: 1 }}>
          <Typography variant="body2">
            {asking === 'secret'
              ? 'Did the storage provider change the secret and keep the access key ID, so that the old secret does not work any more?'
              : 'Is the key revoked at the storage provider?'}{' '}
            Once PBM is uninstalled, PMM then lets you uninstall a cluster while
            the key files may still be on its hosts.
          </Typography>
          <Stack direction="row" spacing={1}>
            <Button
              size="small"
              color="inherit"
              variant="outlined"
              disabled={confirm.isPending}
              onClick={() =>
                confirm.mutate({
                  keyRef: notice.key_ref,
                  secretChanged: asking === 'secret',
                })
              }
            >
              {asking === 'secret'
                ? 'Yes, the old secret is dead'
                : 'Yes, the key is revoked'}
            </Button>
            <Button
              size="small"
              color="inherit"
              disabled={confirm.isPending}
              onClick={() => setAsking(undefined)}
            >
              Cancel
            </Button>
          </Stack>
        </Stack>
      )}
    </Alert>
  );
};

const memberText = (member: OmMemberStorageKey): string =>
  [
    `${member.host} ${MEMBER_KEY_TEXT[member.state] ?? 'has no storage key of PMM'}`,
    member.replaced_key_left && 'a replaced key is left there',
  ]
    .filter(Boolean)
    .join('; ') + '.';

/** The storage keys on a managed cluster's members, for an admin, with the clean-up of what an earlier change left. */
export const ClusterStorageKeys = ({
  clusterId,
  onConfigure,
  onCleanUp,
}: {
  clusterId: string;
  /** Opens a configure that applies the settings again; none when it cannot start now. */
  onConfigure?: () => void;
  /** Opens the clean-up; none when it cannot start now. */
  onCleanUp?: () => void;
}) => {
  const { isAdmin } = useAuth();
  const { data, error, refetch } = useStorageKeys({
    clusterId,
    enabled: isAdmin,
  });
  if (error) {
    return (
      <StorageKeysError
        placement="item"
        message={error.message}
        onRetry={refetch}
      />
    );
  }
  const notices = data?.notices ?? [];
  const members = data?.members ?? [];
  const keysInConfig = Boolean(data?.keys_in_pbm_config);
  if (notices.length === 0 && members.length === 0 && !keysInConfig) {
    return null;
  }
  const ownFileHosts = members
    .filter((member) => member.host_key_file_ignored)
    .map(({ host }) => host);
  return (
    <Stack spacing={1}>
      {keysInConfig && (
        <Alert
          severity="warning"
          data-testid="om-keys-in-pbm-config"
          action={
            onConfigure && (
              <Button color="inherit" size="small" onClick={onConfigure}>
                Configure
              </Button>
            )
          }
        >
          PBM's configuration in the cluster's database holds a storage key.
          Apply the backup settings again, then replace that key at the storage
          provider.
        </Alert>
      )}
      {ownFileHosts.length > 0 && (
        <Alert severity="info" data-testid="om-host-key-file-ignored">
          There is also a /etc/pbm-agent/storage.env on{' '}
          {ownFileHosts.join(', ')}. PMM's key is used, and AWS keys in that
          file are ignored.
        </Alert>
      )}
      {notices.map((notice) => (
        <StorageKeyNotice key={notice.key_ref} notice={notice} />
      ))}
      {members.length > 0 && (
        <Stack data-testid="om-member-storage-keys">
          {members.map((member) => (
            <Typography
              key={member.member_id}
              variant="caption"
              color="text.secondary"
            >
              {memberText(member)}
            </Typography>
          ))}
        </Stack>
      )}
      {data?.can_clean_up && onCleanUp && (
        <Button
          size="small"
          sx={{ alignSelf: 'flex-start' }}
          onClick={onCleanUp}
        >
          Clean up replaced keys
        </Button>
      )}
    </Stack>
  );
};

/** For an admin, the storage keys PMM placed for clusters it does not manage, which no cluster's settings can show. */
export const UnmanagedStorageKeys = () => {
  const { isAdmin } = useAuth();
  const { data, error, refetch } = useStorageKeys({
    onlyUnmanaged: true,
    enabled: isAdmin,
  });
  const [open, setOpen] = useState(false);
  if (error) {
    return (
      <StorageKeysError
        placement="load"
        message={error.message}
        onRetry={refetch}
      />
    );
  }
  const notices = (data?.notices ?? []).filter((notice) => !notice.answered_by);
  if (notices.length === 0) {
    return null;
  }
  const calm = notices.every(isCalm);
  const onHosts = notices.filter(({ clusters }) =>
    clusters.some(({ managed }) => !managed)
  ).length;
  const gone = notices.length - onHosts;
  return (
    <Stack spacing={1}>
      <Alert
        severity={calm ? 'info' : 'warning'}
        action={
          <Button color="inherit" size="small" onClick={() => setOpen(!open)}>
            {open ? 'Hide' : 'Show'}
          </Button>
        }
      >
        {[
          onHosts > 0 &&
            `${onHosts} backup storage ${pluralize(onHosts, 'key')} PMM placed may still be on hosts it does not manage.`,
          gone > 0 &&
            `PMM no longer has ${gone} backup storage ${pluralize(gone, 'key')} of clusters it does not manage. See whether to revoke ${gone === 1 ? 'it' : 'them'}.`,
        ]
          .filter(Boolean)
          .join(' ')}
      </Alert>
      {open &&
        notices.map((notice) => (
          <StorageKeyNotice key={notice.key_ref} notice={notice} />
        ))}
    </Stack>
  );
};

/** For an admin, the hosts on which an uninstall of the cluster leaves a storage key PMM placed. */
export const UninstallStorageKeys = ({ clusterId }: { clusterId: string }) => {
  const { isAdmin } = useAuth();
  const { data, error, refetch } = useStorageKeys({
    clusterId,
    enabled: isAdmin,
  });
  if (error) {
    return (
      <StorageKeysError
        placement="item"
        message={error.message}
        onRetry={refetch}
      />
    );
  }
  const hosts = (data?.notices ?? []).flatMap((notice) =>
    notice.clusters
      .filter((cluster) => cluster.cluster_id === clusterId)
      .flatMap((cluster) => cluster.hosts.map(({ host }) => host))
  );
  return hosts.length > 0 ? (
    <Alert severity="warning" data-testid="om-uninstall-storage-keys">
      A backup storage key PMM placed is or may still be on{' '}
      {[...new Set(hosts)].sort().join(', ')}, and this uninstall does not
      remove it. Replace the key at the storage provider.
    </Alert>
  ) : null;
};
