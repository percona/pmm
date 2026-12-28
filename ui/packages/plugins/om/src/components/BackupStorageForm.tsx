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
import {
  Alert,
  Button,
  FormControl,
  FormControlLabel,
  FormHelperText,
  FormLabel,
  MenuItem,
  Radio,
  RadioGroup,
  Stack,
  TextField,
  Typography,
} from '@mui/material';
import {
  DEFAULT_PATH_TEMPLATE,
  PATH_TEMPLATE_VARIABLES,
  isHttpEndpoint,
  templateUsesNames,
  type BackupFieldErrors,
  type BackupStorageForm as StorageForm,
} from '../backupSettings';
import type { OmBackupCredentialSource, OmBackupStorageType } from '../types';

/** Typed storage keys, held apart from the storage form and never prefilled. */
export interface TypedKeys {
  accessKeyId: string;
  secretAccessKey: string;
}

export const NO_KEYS: TypedKeys = { accessKeyId: '', secretAccessKey: '' };

const TYPE_LABELS: Record<OmBackupStorageType, string> = {
  s3: 'S3',
  s3_compatible: 'S3-compatible',
  filesystem: 'Filesystem',
};

/** Where the backup agents read storage keys kept on the hosts. */
const HOST_KEYS_TEXT =
  "Keys on the hosts go in /etc/pbm-agent/storage.env on each data-bearing member, as AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY, in a regular file (not a link) owned by root with mode 0600, in a directory (not a link) owned by root that only root can write. PMM's pbm-agent setup loads this file and never writes or removes it. Restart pbm-agent on each member after changing the file.";

/** Where a typed key is kept, who can read it and what the hosts need for it. */
const TYPED_KEYS_TEXT =
  "PMM stores the key on each data-bearing member for pbm-agent, not in PBM's configuration, in MongoDB or in a backup. Administrators of these hosts and the system user that runs mongod can read it. Each of these members needs systemd 247 or newer. If one has an older systemd, choose keys on the hosts or an instance role.";

/** How a typed key is limited, which only the storage provider can do. */
const ONE_KEY_TEXT =
  "Use one key for each cluster, and limit it at the storage provider to that cluster's path.";

/** What a filesystem storage's path must be on the members. */
const FILESYSTEM_PATH_TEXT =
  'One directory shared by every data-bearing member at this same path, such as an NFS mount. It must already exist on each member, and pbm-agent must run there as a user that can write it, with the same numeric uid and gid on every member so each can read and write what the others create (or let the storage server map all users to one). PMM checks this before it applies the settings, and never creates the directory.';

/** An admin's fields for one scope's backup storage and its typed keys. */
export const BackupStorageForm = ({
  form,
  onChange,
  errors,
  disabled,
  typedKeysOpen,
  keys,
  onKeysChange,
  keysSet,
  keyInputs,
  keysForOtherStorage,
  onReplaceKeys,
  keysWillBeDeleted,
  sharedBy,
}: {
  form: StorageForm;
  onChange: (form: StorageForm) => void;
  errors: BackupFieldErrors;
  disabled: boolean;
  typedKeysOpen: boolean;
  keys: TypedKeys;
  onKeysChange: (keys: TypedKeys) => void;
  /** Keys are stored for the storage being edited. */
  keysSet: boolean;
  /** The form takes new keys. */
  keyInputs: boolean;
  /** The storage moved away from the one the stored keys are for. */
  keysForOtherStorage: boolean;
  onReplaceKeys: () => void;
  /** Saving deletes the keys stored for the storage being edited. */
  keysWillBeDeleted: boolean;
  /** Whom a key typed at a wider scope than the cluster is for, or null for the cluster's own. */
  sharedBy: string | null;
}) => {
  const set = (patch: Partial<StorageForm>) => onChange({ ...form, ...patch });
  const s3 = form.type !== 'filesystem';
  const typed = s3 && form.credentialSource === 'pmm';
  // While typed keys are off the note below says why the source is refused, so it carries the source's error.
  const keysOff = typed && !typedKeysOpen;

  return (
    <Stack spacing={2}>
      <TextField
        select
        label="Storage type"
        size="small"
        value={form.type}
        disabled={disabled}
        error={!!errors.type}
        helperText={errors.type}
        onChange={(event) =>
          set({ type: event.target.value as OmBackupStorageType })
        }
      >
        {(Object.keys(TYPE_LABELS) as OmBackupStorageType[]).map((type) => (
          <MenuItem key={type} value={type}>
            {TYPE_LABELS[type]}
          </MenuItem>
        ))}
      </TextField>

      {form.type === 's3_compatible' && (
        <TextField
          label="Endpoint"
          size="small"
          autoComplete="off"
          placeholder="https://storage.example.com:9000"
          value={form.endpoint}
          disabled={disabled}
          error={!!errors['s3.endpoint']}
          helperText={errors['s3.endpoint']}
          onChange={(event) => set({ endpoint: event.target.value })}
        />
      )}
      {form.type === 's3_compatible' && isHttpEndpoint(form.endpoint) && (
        <Alert severity="warning">
          This endpoint uses http: the keys and the backup data travel
          unencrypted.
        </Alert>
      )}
      {s3 && (
        <TextField
          label={form.type === 's3' ? 'Region' : 'Region (optional)'}
          size="small"
          autoComplete="off"
          placeholder="us-east-1"
          value={form.region}
          disabled={disabled}
          error={!!errors['s3.region']}
          helperText={errors['s3.region']}
          onChange={(event) => set({ region: event.target.value })}
        />
      )}
      {s3 && (
        <TextField
          label="Bucket"
          size="small"
          autoComplete="off"
          value={form.bucket}
          disabled={disabled}
          error={!!errors['s3.bucket']}
          helperText={errors['s3.bucket']}
          onChange={(event) => set({ bucket: event.target.value })}
        />
      )}
      {!s3 && (
        <TextField
          label="Path"
          size="small"
          autoComplete="off"
          placeholder="/mnt/pbm"
          value={form.path}
          disabled={disabled}
          error={!!errors['filesystem.path']}
          helperText={errors['filesystem.path'] ?? FILESYSTEM_PATH_TEXT}
          onChange={(event) => set({ path: event.target.value })}
        />
      )}

      <TextField
        label="Path template"
        size="small"
        autoComplete="off"
        placeholder={DEFAULT_PATH_TEMPLATE}
        value={form.pathTemplate}
        disabled={disabled}
        error={!!errors.path_template}
        helperText={
          errors.path_template ??
          `Where this cluster's backups go inside the storage. Variables: ${PATH_TEMPLATE_VARIABLES.join(', ')}. Empty uses ${DEFAULT_PATH_TEMPLATE}.`
        }
        onChange={(event) => set({ pathTemplate: event.target.value })}
      />
      {templateUsesNames(form.pathTemplate) && (
        <Alert severity="warning">
          Names can change, but the path is fixed at the first backup, so a
          renamed cluster, project or replica set keeps its old path.
        </Alert>
      )}

      {s3 && (
        <FormControl disabled={disabled} error={!!errors.credential_source}>
          <FormLabel id="om-backup-credential-source">Storage keys</FormLabel>
          <RadioGroup
            aria-labelledby="om-backup-credential-source"
            value={form.credentialSource}
            onChange={(event) =>
              set({
                credentialSource: event.target
                  .value as OmBackupCredentialSource,
              })
            }
          >
            {(typedKeysOpen || form.credentialSource === 'pmm') && (
              <FormControlLabel
                value="pmm"
                control={<Radio size="small" />}
                label="Keys typed into PMM"
                disabled={disabled || !typedKeysOpen}
              />
            )}
            <FormControlLabel
              value="host"
              control={<Radio size="small" />}
              label="Keys on the hosts or an instance role"
            />
          </RadioGroup>
          {errors.credential_source && !keysOff && (
            <FormHelperText>{errors.credential_source}</FormHelperText>
          )}
          {typed && typedKeysOpen && !errors.credential_source && (
            <FormHelperText data-testid="om-backup-typed-keys">
              {TYPED_KEYS_TEXT} {!sharedBy && ONE_KEY_TEXT}
            </FormHelperText>
          )}
          {form.credentialSource === 'host' && !errors.credential_source && (
            <FormHelperText data-testid="om-backup-host-keys">
              {HOST_KEYS_TEXT}
            </FormHelperText>
          )}
        </FormControl>
      )}

      {keysWillBeDeleted && (
        <Alert severity="info">
          Saving deletes the keys stored in PMM for this storage.
        </Alert>
      )}

      {typed && (
        <Stack direction="row" alignItems="center" gap={1}>
          <Typography variant="body2" data-testid="om-backup-keys-state">
            {keysSet ? 'Keys set' : 'Not set'}
          </Typography>
          {keysSet && !keyInputs && !disabled && typedKeysOpen && (
            <Button size="small" onClick={onReplaceKeys}>
              Replace keys
            </Button>
          )}
        </Stack>
      )}
      {keysOff && (
        <Alert severity={errors.credential_source ? 'error' : 'info'}>
          {errors.credential_source ??
            'Typed keys are switched off on this server: to save a change, move this storage to keys on the hosts, a filesystem or the inherited storage.'}
        </Alert>
      )}
      {typed && keysForOtherStorage && (
        <Alert severity="info">
          The stored keys are for the saved storage: type keys for this one.
        </Alert>
      )}
      {typed && keysSet && sharedBy && (
        <Alert severity="warning" data-testid="om-backup-shared-key">
          This key is typed for {sharedBy}, so it is on the hosts of every
          cluster that uses it. Each of those hosts can read, change and delete
          the backups of all of them. {ONE_KEY_TEXT}
        </Alert>
      )}
      {typed && keyInputs && keysSet && (
        <Alert severity="info" data-testid="om-backup-key-change">
          PMM changes the key on one member at a time and restarts pbm-agent
          there, never MongoDB. Keep the old key until PMM says that you can
          revoke it.
        </Alert>
      )}
      {typed && keyInputs && (
        <>
          <TextField
            label="Access key ID"
            size="small"
            type="password"
            autoComplete="new-password"
            value={keys.accessKeyId}
            disabled={disabled}
            error={!!errors.access_key_id}
            helperText={errors.access_key_id}
            onChange={(event) =>
              onKeysChange({ ...keys, accessKeyId: event.target.value })
            }
          />
          <TextField
            label="Secret access key"
            size="small"
            type="password"
            autoComplete="new-password"
            value={keys.secretAccessKey}
            disabled={disabled}
            error={!!errors.secret_access_key}
            helperText={errors.secret_access_key}
            onChange={(event) =>
              onKeysChange({ ...keys, secretAccessKey: event.target.value })
            }
          />
        </>
      )}
    </Stack>
  );
};
