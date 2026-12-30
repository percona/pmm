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
import { useEffect, useRef, useState } from 'react';
import {
  Alert,
  Button,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  IconButton,
  Stack,
  Switch,
  Tooltip,
  Typography,
} from '@mui/material';
import SettingsOutlinedIcon from '@mui/icons-material/SettingsOutlined';
import { useAuth } from '@pmm-extensions/api';
import { OmError } from './OmError';
import { ConfigurePbmDialog, ConfigurePbmProgress } from './ConfigurePbmDialog';
import { PbmConfigureNotice } from './PbmNotices';
import { ClusterStorageKeys } from './StorageKeyNotices';
import { useRowDialog } from './RowDialogHost';
import {
  BackupStorageForm,
  NO_KEYS,
  type TypedKeys,
} from './BackupStorageForm';
import {
  BACKUP_ENABLED_KEY,
  BACKUP_STORAGE_KEY,
  effectiveBackupEnabled,
  fieldOfServerError,
  findSetting,
  formFromStorage,
  isSettingSet,
  keysBound,
  keysReach,
  keysTargetChanged,
  newStorageForm,
  overlaySettings,
  scopeName,
  scopeWord,
  storageInput,
  storageValue,
  typedKeysOpen,
  validateCredentials,
  validateStorageForm,
  type BackupField,
  type BackupFieldErrors,
  type BackupStorageForm as StorageForm,
} from '../backupSettings';
import {
  openConfigureOf,
  pbmByClusterId,
  useClusterPbmSummaries,
} from '../pbmHooks';
import { BACKUP_OWNER_OPERATIONS } from '../backups';
import {
  useOmAdminSettings,
  useOmSettings,
  OmNoAnswerError,
  useUpdateBackupStorage,
  useUpdateSettings,
  type BackupStorageWrite,
} from '../settingsHooks';
import type {
  OmPbmConfigureState,
  OmSetting,
  OmUpdateBackupStorageRequest,
} from '../types';

const CLUSTER_SOURCE = 'OM_SETTING_SOURCE_CLUSTER';

/** The icon that opens a managed cluster's backup settings in the row dialog host, for every role. */
export const BackupSettingsButton = ({
  clusterId,
  clusterName,
}: {
  clusterId: string;
  clusterName: string | null;
}) => {
  const dialog = useRowDialog();
  return (
    <Tooltip title="Backup settings">
      <IconButton
        size="small"
        aria-label={`Backup settings for ${clusterName ?? 'cluster'}`}
        onClick={() =>
          dialog.open(
            <BackupSettingsDialog
              clusterId={clusterId}
              clusterName={clusterName}
              onClose={dialog.close}
            />
          )
        }
      >
        <SettingsOutlinedIcon fontSize="small" />
      </IconButton>
    </Tooltip>
  );
};

/**
 * A managed cluster's backup settings: editable for an admin who can mutate, and admin-only values read only by an
 * admin; a cluster's storage change opens the configure that applies it.
 */
export const BackupSettingsDialog = ({
  clusterId,
  clusterName,
  onClose,
}: {
  clusterId: string;
  clusterName: string | null;
  onClose: () => void;
}) => {
  const { isAdmin, canMutate } = useAuth();
  const scope = { cluster_id: clusterId };
  const viewerRead = useOmSettings(scope, { enabled: !isAdmin });
  const adminRead = useOmAdminSettings(scope, { enabled: isAdmin });
  const read = isAdmin ? adminRead : viewerRead;
  const summaries = useClusterPbmSummaries();
  const summary = pbmByClusterId(summaries.data).get(clusterId);
  const [saving, setSaving] = useState(false);
  // The configure shown in place of the settings; a null id starts one.
  const [configuring, setConfiguring] = useState<{
    operationId: string | null;
    cleanUpStorageKeys?: boolean;
  } | null>(null);

  if (configuring && canMutate) {
    return (
      <ConfigurePbmDialog
        clusterId={clusterId}
        clusterName={clusterName}
        operationId={configuring.operationId}
        cleanUpStorageKeys={configuring.cleanUpStorageKeys}
        onClose={onClose}
        onCancelled={() => setConfiguring(null)}
      />
    );
  }

  let body;
  // The summary says who owns PBM there, which decides whether the storage is editable.
  if (read.isPending || summaries.isPending) {
    body = (
      <DialogContent dividers>
        <Stack alignItems="center" sx={{ py: 3 }}>
          <CircularProgress aria-label="Reading the backup settings" />
        </Stack>
      </DialogContent>
    );
  } else if (read.isLoadingError) {
    body = (
      <DialogContent dividers>
        <OmError
          placement="load"
          title="Could not read the backup settings"
          messages={read.error.message}
        />
      </DialogContent>
    );
  } else if (isAdmin) {
    return (
      <Dialog
        open
        onClose={saving ? undefined : onClose}
        maxWidth="sm"
        fullWidth
      >
        <DialogTitle>
          Backup settings for {clusterName ?? 'cluster'}
        </DialogTitle>
        <AdminBackupSettings
          clusterId={clusterId}
          settings={read.data}
          backupOwner={summary?.backup_owner}
          configure={summary?.configure}
          canMutate={canMutate}
          onSaving={setSaving}
          onConfigure={(operationId) => setConfiguring({ operationId })}
          onCleanUp={() =>
            setConfiguring({ operationId: null, cleanUpStorageKeys: true })
          }
          onClose={onClose}
        />
      </Dialog>
    );
  } else {
    body = (
      <ReadOnlyBackupSettings
        clusterId={clusterId}
        settings={read.data}
        configure={summary?.configure}
      />
    );
  }

  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>Backup settings for {clusterName ?? 'cluster'}</DialogTitle>
      {body}
      <DialogActions>
        <Button onClick={onClose}>Close</Button>
      </DialogActions>
    </Dialog>
  );
};

const SwitchedOffBanner = ({ settings }: { settings: OmSetting[] }) =>
  effectiveBackupEnabled(settings).reason === 'switched_off_globally' ? (
    <Alert severity="warning">Backup is switched off for this PMM.</Alert>
  ) : null;

const enabledSourceText = (setting: OmSetting | undefined) =>
  setting?.source === CLUSTER_SOURCE
    ? 'set on this cluster'
    : `inherited from ${scopeName(setting?.source)}`;

/** What a viewer or editor sees: the switch, whether storage and keys are set and how far they are applied, never where the storage is. */
const ReadOnlyBackupSettings = ({
  clusterId,
  settings,
  configure,
}: {
  clusterId: string;
  settings: OmSetting[];
  configure: OmPbmConfigureState | null | undefined;
}) => {
  const { on } = effectiveBackupEnabled(settings);
  const storage = findSetting(settings, BACKUP_STORAGE_KEY);
  const following =
    (configure?.state === 'applying' || configure?.state === 'failed') &&
    configure.operation_id;
  return (
    <DialogContent dividers>
      <Stack spacing={1.5}>
        <SwitchedOffBanner settings={settings} />
        <PbmConfigureNotice configure={configure} />
        {following && (
          <ConfigurePbmProgress
            clusterId={clusterId}
            operationId={configure.operation_id}
          />
        )}
        <Typography variant="body2">
          Backup: {on ? 'On' : 'Off'} (
          {enabledSourceText(findSetting(settings, BACKUP_ENABLED_KEY))})
        </Typography>
        <Typography variant="body2">
          {isSettingSet(storage)
            ? `Storage: set (${scopeWord(storage?.source)}); details are for admins`
            : 'Storage: not set'}
        </Typography>
        {typedKeysOpen(settings) && (
          <Typography variant="body2">
            Keys: {keysBound(settings) ? 'set' : 'not set'}
          </Typography>
        )}
      </Stack>
    </DialogContent>
  );
};

const keysTyped = (keys: TypedKeys) =>
  keys.accessKeyId !== '' || keys.secretAccessKey !== '';

/** Whether the form shows a field, so a refusal naming a hidden one goes above the form instead. */
const fieldShown = (
  field: BackupField,
  form: StorageForm,
  keyInputs: boolean
): boolean => {
  switch (field) {
    case 's3.endpoint':
      return form.type === 's3_compatible';
    case 's3.region':
    case 's3.bucket':
    case 'credential_source':
      return form.type !== 'filesystem';
    case 'filesystem.path':
      return form.type === 'filesystem';
    case 'access_key_id':
    case 'secret_access_key':
      return keyInputs;
    default:
      return true;
  }
};

/** An admin's view of the cluster's backup switch and storage, an editor when they can mutate. */
const AdminBackupSettings = ({
  clusterId,
  settings: read,
  backupOwner,
  configure,
  canMutate,
  onSaving,
  onConfigure,
  onCleanUp,
  onClose,
}: {
  clusterId: string;
  settings: OmSetting[];
  backupOwner: string | undefined;
  configure: OmPbmConfigureState | null | undefined;
  canMutate: boolean;
  /** Told whether a write is on its way, during which the dialog stays open. */
  onSaving: (saving: boolean) => void;
  onConfigure: (operationId: string | null) => void;
  /** Starts the configure that only removes what an earlier change of the storage key left. */
  onCleanUp: () => void;
  onClose: () => void;
}) => {
  const updateSettings = useUpdateSettings();
  const updateStorage = useUpdateBackupStorage();
  // Saved values stand in for the read until its refetch lands.
  const [justSaved, setJustSaved] = useState<{
    over: OmSetting[];
    written: OmSetting[];
  } | null>(null);
  const settings =
    justSaved?.over === read ? overlaySettings(read, justSaved.written) : read;

  const enabledSetting = findSetting(settings, BACKUP_ENABLED_KEY);
  const resolvedEnabled = enabledSetting?.value === true;
  const storageSetting = findSetting(settings, BACKUP_STORAGE_KEY);
  const storageSet = isSettingSet(storageSetting);
  const ownStorage = storageSet && storageSetting?.source === CLUSTER_SOURCE;
  const stored = storageValue(storageSetting);
  const keysOpen = typedKeysOpen(settings);
  const pbmByOperations = backupOwner === BACKUP_OWNER_OPERATIONS;
  const storedForm = formFromStorage(stored, { typedKeysOpen: keysOpen });
  const baseline = ownStorage ? storedForm : newStorageForm(keysOpen);

  const [enabledDraft, setEnabledDraft] = useState<boolean | null>(null);
  const [overriding, setOverriding] = useState(false);
  const [form, setForm] = useState<StorageForm>(baseline);
  const [keys, setKeys] = useState<TypedKeys>(NO_KEYS);
  const [replacingKeys, setReplacingKeys] = useState(false);
  const [errors, setErrors] = useState<BackupFieldErrors>({});
  // What the last Save wrote; 'switch' while its storage is not written yet.
  const [saved, setSaved] = useState<'all' | 'switch' | null>(null);

  const editable =
    canMutate && pbmByOperations && (ownStorage || !storageSet || overriding);
  const keysHere = ownStorage && keysBound(settings);
  const storageDirty =
    editable &&
    (overriding ||
      keysTyped(keys) ||
      JSON.stringify(storageInput(form)) !==
        JSON.stringify(storageInput(baseline)));
  const toggleDirty = enabledDraft !== null && enabledDraft !== resolvedEnabled;
  const typedSource =
    form.type !== 'filesystem' && form.credentialSource === 'pmm';
  const keysWillBeDeleted = editable && keysHere && !typedSource;
  const keysForOtherStorage =
    keysOpen && keysHere && typedSource && keysTargetChanged(form, baseline);
  const needKeys =
    keysOpen &&
    typedSource &&
    (!keysHere || replacingKeys || keysForOtherStorage);
  const keyInputs = editable && needKeys;
  const busy = updateSettings.isPending || updateStorage.isPending;
  useEffect(() => {
    onSaving(busy);
    return () => onSaving(false);
  }, [busy, onSaving]);
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  // Keys typed for inputs that are gone would be hidden and dropped by the next Save.
  const [keyInputsBefore, setKeyInputsBefore] = useState(keyInputs);
  if (keyInputs !== keyInputsBefore) {
    setKeyInputsBefore(keyInputs);
    if (!keyInputs) {
      setKeys(NO_KEYS);
      setReplacingKeys(false);
    }
  }

  const { on } = effectiveBackupEnabled(
    settings.map((setting) =>
      setting.key === BACKUP_ENABLED_KEY && enabledDraft !== null
        ? { ...setting, value: enabledDraft }
        : setting
    )
  );

  const changed = () => {
    setSaved(null);
    setErrors({});
    if (updateStorage.isError) {
      updateStorage.reset();
    }
    if (updateSettings.isError) {
      updateSettings.reset();
    }
  };

  // A write answered after another one finds the settings read again since its Save.
  const latestRead = useRef(read);
  useEffect(() => {
    latestRead.current = read;
  }, [read]);
  const keepWritten = (written: OmSetting[]) => {
    const over = latestRead.current;
    setJustSaved((before) => ({
      over,
      written: [
        ...(before?.over === over
          ? before.written.filter(
              (old) => !written.some((next) => next.key === old.key)
            )
          : []),
        ...written,
      ],
    }));
  };

  const afterStorageSaved = ({
    settings: written,
    operationId,
  }: BackupStorageWrite) => {
    setKeys(NO_KEYS);
    setReplacingKeys(false);
    setOverriding(false);
    updateStorage.reset();
    if (operationId) {
      onConfigure(operationId);
      return;
    }
    keepWritten(written);
    setSaved('all');
  };

  const onSave = async () => {
    changed();
    let request: OmUpdateBackupStorageRequest | null = null;
    if (storageDirty) {
      const found = {
        ...validateStorageForm(form, { typedKeysOpen: keysOpen }),
        ...(needKeys &&
          validateCredentials(keys.accessKeyId, keys.secretAccessKey)),
      };
      if (Object.keys(found).length > 0) {
        setErrors(found);
        return;
      }
      request = {
        cluster_id: clusterId,
        storage: storageInput(form),
        ...(needKeys && {
          credentials: {
            access_key_id: keys.accessKeyId,
            secret_access_key: keys.secretAccessKey,
          },
        }),
      };
    }
    if (toggleDirty) {
      let written: OmSetting[];
      try {
        written = await updateSettings.mutateAsync({
          cluster_id: clusterId,
          values: { [BACKUP_ENABLED_KEY]: enabledDraft },
        });
      } catch (error) {
        // The switch may be saved, so it shows what is read again.
        if (error instanceof OmNoAnswerError) {
          setEnabledDraft(null);
        }
        // The storage may open its configure in place of this dialog, which would hide the refusal shown here.
        return;
      }
      // Nobody would be told of the storage's answer, and its mutation would keep the typed keys.
      if (!mounted.current) {
        return;
      }
      keepWritten(
        written.filter((setting) => setting.key === BACKUP_ENABLED_KEY)
      );
      setEnabledDraft(null);
      setSaved(request ? 'switch' : 'all');
    }
    if (request) {
      updateStorage.mutate(request, { onSuccess: afterStorageSaved });
    }
  };

  const onRevert = () => {
    changed();
    updateStorage.mutate(
      { cluster_id: clusterId, inherit_storage: true },
      {
        onSuccess: (write) => {
          afterStorageSaved(write);
          setForm(newStorageForm(keysOpen));
        },
      }
    );
  };

  const onOverride = () => {
    changed();
    setForm(storedForm);
    setKeys(NO_KEYS);
    setOverriding(true);
  };

  const switchUnanswered = updateSettings.error instanceof OmNoAnswerError;
  const storageUnanswered = updateStorage.error instanceof OmNoAnswerError;
  const serverMessage = updateStorage.error?.message ?? '';
  const namedField = serverMessage ? fieldOfServerError(serverMessage) : null;
  const serverField =
    namedField && editable && fieldShown(namedField, form, keyInputs)
      ? namedField
      : null;
  // A refusal re-reads the backup summaries, which name the configure holding the cluster.
  const refusingConfigure = serverMessage ? openConfigureOf(configure) : null;
  const fieldErrors: BackupFieldErrors = serverField
    ? { ...errors, [serverField]: serverMessage }
    : errors;

  let storageCaption: string;
  if (!storageSet && !overriding) {
    storageCaption = 'Storage: not set';
  } else if (ownStorage) {
    storageCaption = 'Set on this cluster';
  } else if (overriding) {
    storageCaption = 'Overriding for this cluster';
  } else {
    storageCaption = `Inherited from ${scopeName(storageSetting?.source)}`;
  }

  return (
    <>
      <DialogContent dividers>
        <Stack spacing={2}>
          <SwitchedOffBanner settings={settings} />
          <PbmConfigureNotice
            configure={configure}
            onAct={
              canMutate && pbmByOperations && !busy ? onConfigure : undefined
            }
          />
          {updateSettings.isError && (
            <OmError
              placement="item"
              title={
                switchUnanswered
                  ? updateSettings.error.message
                  : 'Could not change backup for this cluster'
              }
              messages={
                switchUnanswered
                  ? [
                      'It is not known whether the backup switch was saved. Check it below before you save again.',
                      storageDirty ? 'The storage was not sent.' : '',
                    ]
                  : [
                      updateSettings.error.message,
                      storageDirty ? 'The storage was not saved either.' : '',
                    ]
              }
            />
          )}
          <Stack spacing={0.5}>
            <FormControlLabel
              control={
                <Switch
                  checked={enabledDraft ?? resolvedEnabled}
                  disabled={busy || !canMutate}
                  onChange={(event) => {
                    changed();
                    setEnabledDraft(event.target.checked);
                  }}
                />
              }
              label="Back up this cluster"
            />
            <Typography variant="caption" color="text.secondary">
              {enabledDraft === null &&
              enabledSetting?.source !== CLUSTER_SOURCE
                ? `Inherited from ${scopeName(enabledSetting?.source)}. `
                : ''}
              Backup for this cluster: {on ? 'On' : 'Off'}
            </Typography>
          </Stack>

          <Typography variant="subtitle2">Storage</Typography>
          {!pbmByOperations && (
            <Alert severity="info">Install PBM to choose its storage.</Alert>
          )}
          <Typography variant="body2" data-testid="om-backup-storage-caption">
            {storageCaption}
          </Typography>
          {serverMessage && !serverField && (
            <OmError
              placement="item"
              title={
                storageUnanswered ? serverMessage : 'Could not save the storage'
              }
              messages={
                storageUnanswered
                  ? 'It is not known whether the storage was saved. Close the backup settings and open them again to see what PMM has.'
                  : serverMessage
              }
              action={
                refusingConfigure && canMutate ? (
                  <Button
                    color="inherit"
                    size="small"
                    onClick={() => onConfigure(refusingConfigure)}
                  >
                    Show the operation
                  </Button>
                ) : undefined
              }
            />
          )}
          {saved === 'switch' && updateStorage.isError && (
            <Alert severity="success">The backup switch was saved.</Alert>
          )}
          {(editable || storageSet) && (
            <BackupStorageForm
              form={editable ? form : storedForm}
              onChange={(next) => {
                changed();
                setForm(next);
              }}
              errors={editable ? fieldErrors : {}}
              disabled={!editable || busy}
              typedKeysOpen={keysOpen}
              keys={keys}
              onKeysChange={(next) => {
                changed();
                setKeys(next);
              }}
              keysSet={editable ? keysHere : keysBound(settings)}
              keyInputs={keyInputs}
              keysForOtherStorage={editable && keysForOtherStorage}
              onReplaceKeys={() => setReplacingKeys(true)}
              keysWillBeDeleted={keysWillBeDeleted}
              sharedBy={
                editable || !storageSet
                  ? null
                  : keysReach(storageSetting?.source)
              }
            />
          )}
          <ClusterStorageKeys
            clusterId={clusterId}
            onConfigure={
              canMutate &&
              pbmByOperations &&
              !busy &&
              configure?.state === 'applied'
                ? () => onConfigure(null)
                : undefined
            }
            onCleanUp={
              canMutate && pbmByOperations && !busy ? onCleanUp : undefined
            }
          />
          {saved === 'all' &&
            !busy &&
            !updateStorage.isError &&
            !updateSettings.isError && <Alert severity="success">Saved.</Alert>}
        </Stack>
      </DialogContent>
      <DialogActions>
        {canMutate && pbmByOperations && ownStorage && (
          <Button color="inherit" disabled={busy} onClick={onRevert}>
            Revert to inherited
          </Button>
        )}
        {canMutate &&
          pbmByOperations &&
          storageSet &&
          !ownStorage &&
          !overriding && (
            <Button disabled={busy} onClick={onOverride}>
              Override for this cluster
            </Button>
          )}
        {overriding && (
          <Button
            color="inherit"
            disabled={busy}
            onClick={() => {
              changed();
              setOverriding(false);
              setKeys(NO_KEYS);
            }}
          >
            Keep inherited
          </Button>
        )}
        <Button onClick={onClose} disabled={busy}>
          Close
        </Button>
        {canMutate && (
          <Button
            variant="contained"
            disabled={busy || (!storageDirty && !toggleDirty)}
            onClick={() => void onSave()}
            startIcon={
              busy ? <CircularProgress size={16} color="inherit" /> : undefined
            }
          >
            {busy ? 'Saving…' : 'Save'}
          </Button>
        )}
      </DialogActions>
    </>
  );
};
