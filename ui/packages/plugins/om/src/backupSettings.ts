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

import type {
  OmBackupCredentialSource,
  OmBackupStorage,
  OmBackupStorageInput,
  OmBackupStorageType,
  OmSetting,
  OmSettingSource,
} from './types';

export const BACKUP_ENABLED_KEY = 'backup.enabled';
export const BACKUP_ALLOWED_KEY = 'backup.allowed';
export const BACKUP_POLICY_KEY = 'backup.policy';
export const BACKUP_SCHEDULES_PAUSED_KEY = 'backup.schedules_paused';
export const BACKUP_STORAGE_KEY = 'backup.storage';
export const BACKUP_CREDENTIALS_KEY = 'backup.storage.credentials';

export const DEFAULT_PATH_TEMPLATE = '{project_id}/{cluster_id}';
export const PATH_TEMPLATE_VARIABLES = [
  '{project_id}',
  '{cluster_id}',
  '{replset}',
  '{cluster_name}',
  '{project_name}',
] as const;
const NAME_VARIABLES = ['{replset}', '{cluster_name}', '{project_name}'];

export const findSetting = (
  settings: OmSetting[] | undefined,
  key: string
): OmSetting | undefined => settings?.find((setting) => setting.key === key);

export type BackupOffReason = 'switched_off_globally' | 'not_enabled';

/** Whether backup is on for the scope: the global `backup.allowed` and the resolved `backup.enabled` both hold. */
export function effectiveBackupEnabled(settings: OmSetting[] | undefined): {
  on: boolean;
  reason: BackupOffReason | null;
} {
  if (findSetting(settings, BACKUP_ALLOWED_KEY)?.value === false) {
    return { on: false, reason: 'switched_off_globally' };
  }
  if (findSetting(settings, BACKUP_ENABLED_KEY)?.value !== true) {
    return { on: false, reason: 'not_enabled' };
  }
  return { on: true, reason: null };
}

/** Whether a setting holds a value at some scope rather than its default. */
export const isSettingSet = (setting: OmSetting | undefined): boolean =>
  !!setting &&
  (setting.is_set || setting.has_override) &&
  setting.source !== 'OM_SETTING_SOURCE_DEFAULT';

/** Whether typed storage keys are offered: the server lists their key only while they are. */
export const typedKeysOpen = (settings: OmSetting[] | undefined): boolean =>
  !!findSetting(settings, BACKUP_CREDENTIALS_KEY);

/** Whether typed keys apply to the storage: set at its very scope, or implied by a pmm storage while typed keys are closed. */
export function keysBound(settings: OmSetting[] | undefined): boolean {
  const storage = findSetting(settings, BACKUP_STORAGE_KEY);
  // While closed the server lists no keys, and it never stores a pmm storage without them.
  if (!typedKeysOpen(settings)) {
    return (
      isSettingSet(storage) &&
      storageValue(storage)?.credential_source === 'pmm'
    );
  }
  const credentials = findSetting(settings, BACKUP_CREDENTIALS_KEY);
  return (
    isSettingSet(storage) &&
    !!credentials?.is_set &&
    credentials.source === storage?.source
  );
}

/** The stored storage an admin read returned, or null where none is set or the value is withheld. */
export function storageValue(
  setting: OmSetting | undefined
): OmBackupStorage | null {
  const value = setting?.value;
  if (!value || typeof value !== 'object' || Array.isArray(value)) {
    return null;
  }
  return value as OmBackupStorage;
}

/** The scope a setting comes from, in the reader's words. */
export function scopeName(source: OmSettingSource | undefined): string {
  switch (source) {
    case 'OM_SETTING_SOURCE_CLUSTER':
      return 'this cluster';
    case 'OM_SETTING_SOURCE_PROJECT':
      return 'the project';
    case 'OM_SETTING_SOURCE_GLOBAL':
      return 'the global setting';
    default:
      return 'the default';
  }
}

/** Whose clusters a storage key typed at a scope reaches, or null for a cluster's own. */
export function keysReach(source: OmSettingSource | undefined): string | null {
  switch (source) {
    case 'OM_SETTING_SOURCE_PROJECT':
      return 'the project';
    case 'OM_SETTING_SOURCE_GLOBAL':
      return 'all clusters';
    default:
      return null;
  }
}

/** The scope a setting comes from, in one word. */
export function scopeWord(source: OmSettingSource | undefined): string {
  switch (source) {
    case 'OM_SETTING_SOURCE_CLUSTER':
      return 'cluster';
    case 'OM_SETTING_SOURCE_PROJECT':
      return 'project';
    case 'OM_SETTING_SOURCE_GLOBAL':
      return 'global';
    default:
      return 'default';
  }
}

/** The storage form's state; key inputs are kept apart so they never join it. */
export interface BackupStorageForm {
  type: OmBackupStorageType;
  endpoint: string;
  region: string;
  bucket: string;
  path: string;
  pathTemplate: string;
  credentialSource: OmBackupCredentialSource;
}

export const EMPTY_STORAGE_FORM: BackupStorageForm = {
  type: 's3',
  endpoint: '',
  region: '',
  bucket: '',
  path: '',
  pathTemplate: '',
  credentialSource: 'host',
};

/** The form of a storage nobody chose yet: its keys are typed into PMM where that is offered. */
export const newStorageForm = (keysOpen: boolean): BackupStorageForm => ({
  ...EMPTY_STORAGE_FORM,
  credentialSource: keysOpen ? 'pmm' : 'host',
});

export function formFromStorage(
  storage: OmBackupStorage | null,
  { typedKeysOpen: keysOpen }: { typedKeysOpen: boolean }
): BackupStorageForm {
  const empty = newStorageForm(keysOpen);
  if (!storage) {
    return empty;
  }
  return {
    type: storage.type,
    endpoint: storage.s3?.endpoint ?? '',
    region: storage.s3?.region ?? '',
    bucket: storage.s3?.bucket ?? '',
    path: storage.filesystem?.path ?? '',
    pathTemplate: storage.path_template ?? '',
    credentialSource:
      storage.credential_source ||
      (storage.type === 'filesystem' ? empty.credentialSource : 'host'),
  };
}

const TYPE_ENUM = {
  s3: 'BACKUP_STORAGE_TYPE_S3',
  s3_compatible: 'BACKUP_STORAGE_TYPE_S3_COMPATIBLE',
  filesystem: 'BACKUP_STORAGE_TYPE_FILESYSTEM',
} as const;

const SOURCE_ENUM = {
  host: 'BACKUP_CREDENTIAL_SOURCE_HOST',
  pmm: 'BACKUP_CREDENTIAL_SOURCE_PMM',
} as const;

/** The storage as UpdateBackupStorage takes it, carrying only the block and fields its type uses. */
export function storageInput(form: BackupStorageForm): OmBackupStorageInput {
  const pathTemplate = form.pathTemplate
    ? { path_template: form.pathTemplate }
    : {};
  if (form.type === 'filesystem') {
    return {
      type: TYPE_ENUM.filesystem,
      filesystem: { path: form.path },
      ...pathTemplate,
    };
  }
  return {
    type: TYPE_ENUM[form.type],
    s3: {
      ...(form.type === 's3_compatible' && { endpoint: form.endpoint }),
      ...(form.region && { region: form.region }),
      bucket: form.bucket,
    },
    ...pathTemplate,
    credential_source: SOURCE_ENUM[form.credentialSource],
  };
}

/** Whether a form moves the storage to another place than the one its saved keys are for, as the server compares them. */
export function keysTargetChanged(
  form: BackupStorageForm,
  saved: BackupStorageForm
): boolean {
  const next = storageInput(form);
  const was = storageInput(saved);
  return (
    next.type !== was.type ||
    (next.s3?.endpoint ?? '') !== (was.s3?.endpoint ?? '') ||
    (next.s3?.region ?? '') !== (was.s3?.region ?? '') ||
    (next.s3?.bucket ?? '') !== (was.s3?.bucket ?? '')
  );
}

/** The settings with each one a write returned in its place. */
export const overlaySettings = (
  settings: OmSetting[],
  written: OmSetting[]
): OmSetting[] =>
  settings.map(
    (setting) => written.find((next) => next.key === setting.key) ?? setting
  );

/** The fields a refusal can name, as the server names them. */
export type BackupField =
  | 'type'
  | 's3.endpoint'
  | 's3.region'
  | 's3.bucket'
  | 'filesystem.path'
  | 'path_template'
  | 'credential_source'
  | 'access_key_id'
  | 'secret_access_key';

export type BackupFieldErrors = Partial<Record<BackupField, string>>;

const AWS_REGION = /^[a-z]{2}-[a-z-]+-\d+$/;
const COMPATIBLE_REGION = /^[a-z0-9-]{1,64}$/;
const BUCKET =
  /^(?=.{3,63}$)[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)*$/;
const IPV4 = /^\d+(?:\.\d+){3}$/;
const TEMPLATE_SEGMENT =
  /^(?:[A-Za-z0-9._-]|\{(?:project_id|cluster_id|replset|cluster_name|project_name)\})+$/;
const ACCESS_KEY_ID = /^[\x21-\x7e]{1,128}$/;
const MAX_PATH_BYTES = 1024;
const MAX_TEMPLATE_BYTES = 256;
const MAX_SECRET_CHARACTERS = 256;

const byteLength = (value: string) => new TextEncoder().encode(value).length;

/** Whether a string holds a C0 or C1 control character, a newline included. */
export const hasControlCharacter = (value: string) =>
  Array.from(value).some((character) => {
    const code = character.codePointAt(0) ?? 0;
    return code < 0x20 || (code >= 0x7f && code <= 0x9f);
  });

export const isAwsRegion = (region: string) => AWS_REGION.test(region);

export const isBucketName = (bucket: string) =>
  BUCKET.test(bucket) && !IPV4.test(bucket);

/** Whether an endpoint is an absolute http or https URL with a host and nothing but an optional port and a bare path. */
export function isEndpoint(endpoint: string): boolean {
  if (/[\s@?#\\]/.test(endpoint)) {
    return false;
  }
  let url: URL;
  try {
    url = new URL(endpoint);
  } catch {
    return false;
  }
  return (
    (url.protocol === 'http:' || url.protocol === 'https:') &&
    url.hostname !== '' &&
    url.pathname === '/' &&
    /^https?:\/\/[^/]+\/?$/i.test(endpoint)
  );
}

/** Whether a filesystem path is absolute, already clean, not the root, and short enough. */
export function isFilesystemPath(path: string): boolean {
  if (!path.startsWith('/') || path === '/' || path.endsWith('/')) {
    return false;
  }
  if (path.includes('//') || byteLength(path) > MAX_PATH_BYTES) {
    return false;
  }
  return path
    .split('/')
    .slice(1)
    .every((segment) => segment !== '.' && segment !== '..');
}

/** Whether a path template is relative and made only of plain segments and the known variables. */
export function isPathTemplate(template: string): boolean {
  if (template === '') {
    return true;
  }
  if (template.startsWith('/') || byteLength(template) > MAX_TEMPLATE_BYTES) {
    return false;
  }
  return template
    .split('/')
    .every(
      (segment) =>
        segment !== '.' && segment !== '..' && TEMPLATE_SEGMENT.test(segment)
    );
}

/** Whether a template names something that can be renamed, which a prefix fixed at the first backup would not follow. */
export const templateUsesNames = (template: string) =>
  NAME_VARIABLES.some((variable) => template.includes(variable));

export const isHttpEndpoint = (endpoint: string) =>
  endpoint.toLowerCase().startsWith('http://');

/** The form's errors by field, each naming the rule and never the value. */
export function validateStorageForm(
  form: BackupStorageForm,
  { typedKeysOpen: keysOpen }: { typedKeysOpen: boolean }
): BackupFieldErrors {
  const errors: BackupFieldErrors = {};
  if (!(form.type in TYPE_ENUM)) {
    errors.type = 'Choose S3, S3-compatible or Filesystem.';
    return errors;
  }
  if (
    hasControlCharacter(form.pathTemplate) ||
    !isPathTemplate(form.pathTemplate)
  ) {
    errors.path_template =
      'Use a relative path of letters, digits, dots, hyphens and underscores, and the listed variables, up to 256 bytes.';
  }
  if (form.type === 'filesystem') {
    if (hasControlCharacter(form.path) || !isFilesystemPath(form.path)) {
      errors['filesystem.path'] =
        'Enter an absolute, clean path other than /, up to 1024 bytes.';
    }
    return errors;
  }
  if (form.type === 's3_compatible') {
    if (form.endpoint === '') {
      errors['s3.endpoint'] = 'An S3-compatible storage needs its endpoint.';
    } else if (
      hasControlCharacter(form.endpoint) ||
      !isEndpoint(form.endpoint)
    ) {
      errors['s3.endpoint'] =
        'Enter an http or https URL with a host and an optional port, without user info, path, query or fragment.';
    }
    if (form.region !== '' && !COMPATIBLE_REGION.test(form.region)) {
      errors['s3.region'] =
        'Use up to 64 lower-case letters, digits and hyphens.';
    }
  } else if (form.region === '') {
    errors['s3.region'] = 'An AWS S3 storage needs its region.';
  } else if (!isAwsRegion(form.region)) {
    errors['s3.region'] = 'Enter an AWS region, such as eu-west-1.';
  }
  if (form.bucket === '') {
    errors['s3.bucket'] = 'Enter the bucket.';
  } else if (!isBucketName(form.bucket)) {
    errors['s3.bucket'] =
      'Use a DNS-compliant bucket name: 3-63 lower-case letters, digits, dots and hyphens, not an IP address.';
  }
  if (form.credentialSource !== 'host' && form.credentialSource !== 'pmm') {
    errors.credential_source = 'Choose where the storage keys come from.';
  } else if (form.credentialSource === 'pmm' && !keysOpen) {
    errors.credential_source =
      'Typed keys are switched off on this server: move this storage to keys on the hosts, a filesystem or the inherited storage.';
  }
  return errors;
}

/** The typed keys' errors by field, each naming the rule and never the value. */
export function validateCredentials(
  accessKeyId: string,
  secretAccessKey: string
): BackupFieldErrors {
  const errors: BackupFieldErrors = {};
  if (accessKeyId === '') {
    errors.access_key_id = 'Enter the access key ID.';
  } else if (!ACCESS_KEY_ID.test(accessKeyId)) {
    errors.access_key_id =
      'Use up to 128 printable ASCII characters without spaces.';
  }
  if (secretAccessKey === '') {
    errors.secret_access_key = 'Enter the secret access key.';
  } else if (
    hasControlCharacter(secretAccessKey) ||
    Array.from(secretAccessKey).length > MAX_SECRET_CHARACTERS
  ) {
    errors.secret_access_key =
      'Use up to 256 characters without control characters.';
  }
  return errors;
}

// Most specific first: s3.region must win over a bare region in the same message.
const SERVER_FIELDS: [RegExp, BackupField][] = [
  [/\bs3\.endpoint\b/, 's3.endpoint'],
  [/\bs3\.region\b/, 's3.region'],
  [/\bs3\.bucket\b/, 's3.bucket'],
  [/\bfilesystem\.path\b/, 'filesystem.path'],
  [/\bpath_template\b/, 'path_template'],
  [/\bcredential_source\b/, 'credential_source'],
  [/\baccess_key_id\b|\bAccessKeyId\b/, 'access_key_id'],
  [/\bsecret_access_key\b|\bSecretAccessKey\b/, 'secret_access_key'],
];

/** The form field a server refusal names, or null to show it for the whole form. */
export function fieldOfServerError(message: string): BackupField | null {
  for (const [pattern, field] of SERVER_FIELDS) {
    if (pattern.test(message)) {
      return field;
    }
  }
  return null;
}
