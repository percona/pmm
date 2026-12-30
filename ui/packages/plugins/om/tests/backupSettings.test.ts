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

import { describe, expect, it } from 'vitest';
import {
  EMPTY_STORAGE_FORM,
  effectiveBackupEnabled,
  fieldOfServerError,
  formFromStorage,
  hasControlCharacter,
  keysBound,
  keysTargetChanged,
  overlaySettings,
  storageInput,
  templateUsesNames,
  typedKeysOpen,
  validateCredentials,
  validateStorageForm,
  type BackupStorageForm,
} from '../src/backupSettings';
import type { OmSetting, OmSettingSource } from '../src/types';

const form = (overrides: Partial<BackupStorageForm>): BackupStorageForm => ({
  ...EMPTY_STORAGE_FORM,
  ...overrides,
});

const s3 = (overrides: Partial<BackupStorageForm> = {}) =>
  form({
    type: 's3',
    region: 'us-east-1',
    bucket: 'pmm-backups',
    ...overrides,
  });
const compatible = (overrides: Partial<BackupStorageForm> = {}) =>
  form({
    type: 's3_compatible',
    endpoint: 'https://minio.lab:9000',
    bucket: 'pmm',
    ...overrides,
  });
const filesystem = (overrides: Partial<BackupStorageForm> = {}) =>
  form({ type: 'filesystem', path: '/mnt/pbm', ...overrides });

const errorsOf = (value: BackupStorageForm, keysOpen = true) =>
  validateStorageForm(value, { typedKeysOpen: keysOpen });

const setting = (
  key: string,
  overrides: Partial<OmSetting> = {}
): OmSetting => ({
  key,
  source: 'OM_SETTING_SOURCE_DEFAULT',
  has_override: false,
  secret: false,
  is_set: false,
  ...overrides,
});

const at = (source: OmSettingSource) => ({
  source,
  has_override: true,
  is_set: true,
});

describe('validateStorageForm accepts valid storages', () => {
  it.each([
    ['AWS S3, keys on the hosts', s3()],
    [
      'a GovCloud region and a dotted bucket',
      s3({ region: 'us-gov-west-1', bucket: 'my.bucket.name' }),
    ],
    [
      'S3-compatible over http with typed keys',
      compatible({
        endpoint: 'http://192.0.2.10:9000',
        region: 'us-east-1',
        credentialSource: 'pmm',
      }),
    ],
    [
      'S3-compatible without a region, endpoint with a slash',
      compatible({ endpoint: 'https://minio.lab:9000/' }),
    ],
    ['filesystem', filesystem()],
    ['default template', s3({ pathTemplate: '' })],
    ['a name variable', s3({ pathTemplate: 'backups/{cluster_name}' })],
    ['a replica-set variable', s3({ pathTemplate: '{project_id}/{replset}' })],
  ])('%s', (_name, value) => {
    expect(errorsOf(value)).toEqual({});
  });
});

describe('validateStorageForm refuses invalid storages, naming the field and never the value', () => {
  it.each([
    [
      'type gcs',
      form({ type: 'gcs' as BackupStorageForm['type'] }),
      'type',
      'gcs',
    ],
    ['S3 without a region', s3({ region: '' }), 's3.region', ''],
    [
      'an upper-case region',
      s3({ region: 'US-EAST-1' }),
      's3.region',
      'US-EAST-1',
    ],
    [
      'a region without its number',
      s3({ region: 'us-east' }),
      's3.region',
      'us-east',
    ],
    [
      'S3-compatible without an endpoint',
      compatible({ endpoint: '' }),
      's3.endpoint',
      '',
    ],
    ['ftp', compatible({ endpoint: 'ftp://x' }), 's3.endpoint', 'ftp://x'],
    [
      'no host',
      compatible({ endpoint: 'https://' }),
      's3.endpoint',
      'https://',
    ],
    [
      'user info',
      compatible({ endpoint: 'https://u:p@m:9000' }),
      's3.endpoint',
      'u:p@m',
    ],
    [
      'a query',
      compatible({ endpoint: 'https://m:9000/?a=1' }),
      's3.endpoint',
      '?a=1',
    ],
    [
      'a fragment',
      compatible({ endpoint: 'https://m:9000/#f' }),
      's3.endpoint',
      '#f',
    ],
    [
      'a path',
      compatible({ endpoint: 'https://m:9000/b' }),
      's3.endpoint',
      'm:9000/b',
    ],
    ['upper case', s3({ bucket: 'AB' }), 's3.bucket', 'AB'],
    ['too short', s3({ bucket: 'ab' }), 's3.bucket', ''],
    [
      '64 characters',
      s3({ bucket: 'a'.repeat(64) }),
      's3.bucket',
      'a'.repeat(64),
    ],
    [
      'an IPv4 address',
      s3({ bucket: '192.168.5.4' }),
      's3.bucket',
      '192.168.5.4',
    ],
    ['consecutive dots', s3({ bucket: 'a..b' }), 's3.bucket', 'a..b'],
    ['a leading hyphen', s3({ bucket: '-abc' }), 's3.bucket', '-abc'],
    ['a trailing hyphen', s3({ bucket: 'abc-' }), 's3.bucket', 'abc-'],
    ['a dot beside a hyphen', s3({ bucket: 'a.-b' }), 's3.bucket', 'a.-b'],
    ['no bucket', s3({ bucket: '' }), 's3.bucket', ''],
    [
      'a relative path',
      filesystem({ path: 'mnt/pbm' }),
      'filesystem.path',
      'mnt/pbm',
    ],
    ['the root', filesystem({ path: '/' }), 'filesystem.path', ''],
    [
      'a dot-dot segment',
      filesystem({ path: '/mnt/../etc' }),
      'filesystem.path',
      '/mnt/../etc',
    ],
    [
      'a double slash',
      filesystem({ path: '/mnt//pbm' }),
      'filesystem.path',
      '/mnt//pbm',
    ],
    [
      '1025 bytes',
      filesystem({ path: `/${'p'.repeat(1024)}` }),
      'filesystem.path',
      'pppp',
    ],
    [
      'cluster',
      s3({
        credentialSource: 'cluster' as BackupStorageForm['credentialSource'],
      }),
      'credential_source',
      '',
    ],
    [
      'vault',
      s3({
        credentialSource: 'vault' as BackupStorageForm['credentialSource'],
      }),
      'credential_source',
      'vault',
    ],
    [
      'absolute',
      s3({ pathTemplate: '/abs/{cluster_id}' }),
      'path_template',
      '/abs',
    ],
    ['an empty segment', s3({ pathTemplate: 'a//b' }), 'path_template', 'a//b'],
    [
      'a dot-dot segment',
      s3({ pathTemplate: '{cluster_id}/../x' }),
      'path_template',
      '../x',
    ],
    ['a dot segment', s3({ pathTemplate: './x' }), 'path_template', './x'],
    [
      'an unknown variable',
      s3({ pathTemplate: '{date}' }),
      'path_template',
      '{date}',
    ],
    ['env', s3({ pathTemplate: '{env}/x' }), 'path_template', '{env}'],
    [
      'an open brace',
      s3({ pathTemplate: '{cluster_id' }),
      'path_template',
      '{cluster_id}x',
    ],
    ['a space', s3({ pathTemplate: 'a b' }), 'path_template', 'a b'],
    [
      '257 bytes',
      s3({ pathTemplate: 't'.repeat(257) }),
      'path_template',
      'tttt',
    ],
    [
      'a newline in the bucket',
      s3({ bucket: 'pmm\nbackups' }),
      's3.bucket',
      'backups',
    ],
    [
      'a newline in the endpoint',
      compatible({ endpoint: 'https://m:9000\n' }),
      's3.endpoint',
      'm:9000',
    ],
  ])('%s', (_name, value, field, absent) => {
    const errors = errorsOf(value);
    expect(Object.keys(errors)).toEqual([field]);
    if (absent) {
      expect(errors[field as keyof typeof errors]).not.toContain(absent);
    }
  });

  it('refuses keys typed into PMM while they are not available', () => {
    expect(
      Object.keys(errorsOf(compatible({ credentialSource: 'pmm' }), false))
    ).toEqual(['credential_source']);
  });
});

describe('validateCredentials', () => {
  it('accepts a key pair', () => {
    expect(
      validateCredentials(
        'AKIAIOSFODNN7EXAMPLE',
        'wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY'
      )
    ).toEqual({});
  });

  it.each([
    ['an empty access key', '', 'secret', 'access_key_id'],
    ['an empty secret', 'AKIAEXAMPLE', '', 'secret_access_key'],
    [
      'a newline in the secret',
      'AKIAEXAMPLE',
      'line\nbreak',
      'secret_access_key',
    ],
    [
      'a NUL in the secret',
      'AKIAEXAMPLE',
      'nul\u0000byte',
      'secret_access_key',
    ],
    [
      'a 257-character secret',
      'AKIAEXAMPLE',
      's'.repeat(257),
      'secret_access_key',
    ],
    ['a space in the access key', 'AKIA EXAMPLE', 'secret', 'access_key_id'],
  ])('%s', (_name, accessKeyId, secret, field) => {
    const errors = validateCredentials(accessKeyId, secret);
    expect(Object.keys(errors)).toEqual([field]);
    for (const message of Object.values(errors)) {
      expect(message).not.toContain('AKIA');
      expect(message).not.toContain('line');
      expect(message).not.toContain('ssss');
    }
  });
});

describe('hasControlCharacter', () => {
  it('finds C0 and C1 control characters and nothing else', () => {
    expect(hasControlCharacter('a\tb')).toBe(true);
    expect(hasControlCharacter('a\u0085b')).toBe(true);
    expect(hasControlCharacter('żółw /:@')).toBe(false);
  });
});

describe('templateUsesNames', () => {
  it('warns for names, not ids', () => {
    expect(templateUsesNames('{project_id}/{cluster_id}')).toBe(false);
    expect(templateUsesNames('x/{cluster_name}')).toBe(true);
    expect(templateUsesNames('{replset}')).toBe(true);
  });
});

describe('storageInput', () => {
  it('sends only the block and the fields the type uses', () => {
    expect(storageInput(s3({ endpoint: 'https://left.over' }))).toEqual({
      type: 'BACKUP_STORAGE_TYPE_S3',
      s3: { region: 'us-east-1', bucket: 'pmm-backups' },
      credential_source: 'BACKUP_CREDENTIAL_SOURCE_HOST',
    });
    expect(
      storageInput(
        compatible({ credentialSource: 'pmm', pathTemplate: 'b/{cluster_id}' })
      )
    ).toEqual({
      type: 'BACKUP_STORAGE_TYPE_S3_COMPATIBLE',
      s3: { endpoint: 'https://minio.lab:9000', bucket: 'pmm' },
      path_template: 'b/{cluster_id}',
      credential_source: 'BACKUP_CREDENTIAL_SOURCE_PMM',
    });
    expect(storageInput(filesystem({ bucket: 'left-over' }))).toEqual({
      type: 'BACKUP_STORAGE_TYPE_FILESYSTEM',
      filesystem: { path: '/mnt/pbm' },
    });
  });

  it('round-trips a stored storage through the form', () => {
    expect(
      formFromStorage(
        {
          type: 's3_compatible',
          s3: { endpoint: 'https://m', bucket: 'pmm' },
          credential_source: 'pmm',
        },
        { typedKeysOpen: true }
      )
    ).toEqual(compatible({ endpoint: 'https://m', credentialSource: 'pmm' }));
    expect(formFromStorage(null, { typedKeysOpen: false })).toEqual(
      EMPTY_STORAGE_FORM
    );
  });

  it('takes typed keys for a storage without a choice of its own while they are offered', () => {
    const shared = {
      type: 'filesystem' as const,
      filesystem: { path: '/mnt/pbm' },
    };
    const sourceOf = (
      storage: Parameters<typeof formFromStorage>[0],
      open: boolean
    ) => formFromStorage(storage, { typedKeysOpen: open }).credentialSource;
    expect(sourceOf(null, true)).toBe('pmm');
    expect(sourceOf(shared, true)).toBe('pmm');
    expect(sourceOf(shared, false)).toBe('host');
    expect(sourceOf({ type: 's3', s3: { bucket: 'pmm' } }, true)).toBe('host');
  });
});

describe('keysTargetChanged', () => {
  const saved = compatible({ credentialSource: 'pmm' });

  it.each([
    ['the type', s3({ credentialSource: 'pmm' })],
    ['the endpoint', compatible({ endpoint: 'https://other.lab:9000' })],
    ['the region', compatible({ region: 'eu-1' })],
    ['the bucket', compatible({ bucket: 'other' })],
  ])('sees a change of %s', (_name, next) => {
    expect(keysTargetChanged({ ...next, credentialSource: 'pmm' }, saved)).toBe(
      true
    );
  });

  it('keeps the keys for a new path template or a field the type does not send', () => {
    expect(
      keysTargetChanged(
        { ...saved, pathTemplate: '{cluster_id}', path: '/left/over' },
        saved
      )
    ).toBe(false);
  });
});

describe('overlaySettings', () => {
  it('puts each written setting in place of the one read and keeps the rest', () => {
    const read = [
      setting('backup.enabled', { value: true }),
      setting('backup.storage'),
    ];
    const written = setting('backup.storage', {
      ...at('OM_SETTING_SOURCE_CLUSTER'),
    });
    expect(overlaySettings(read, [written])).toEqual([read[0], written]);
  });
});

describe('effectiveBackupEnabled', () => {
  it.each([
    ['defaults', [], { on: false, reason: 'not_enabled' }],
    [
      'enabled',
      [
        setting('backup.enabled', {
          value: true,
          ...at('OM_SETTING_SOURCE_CLUSTER'),
        }),
      ],
      { on: true, reason: null },
    ],
    [
      'switched off globally',
      [
        setting('backup.allowed', {
          value: false,
          ...at('OM_SETTING_SOURCE_GLOBAL'),
        }),
        setting('backup.enabled', {
          value: true,
          ...at('OM_SETTING_SOURCE_CLUSTER'),
        }),
      ],
      { on: false, reason: 'switched_off_globally' },
    ],
    [
      'not enabled',
      [
        setting('backup.allowed', { value: true }),
        setting('backup.enabled', { value: false }),
      ],
      { on: false, reason: 'not_enabled' },
    ],
  ])('%s', (_name, settings, expected) => {
    expect(effectiveBackupEnabled(settings as OmSetting[])).toEqual(expected);
  });
});

describe('keysBound', () => {
  const storageAt = (source: OmSettingSource) =>
    setting('backup.storage', { admin_only: true, ...at(source) });
  const keysAt = (source: OmSettingSource) =>
    setting('backup.storage.credentials', { secret: true, ...at(source) });

  it('binds keys set where the storage is', () => {
    expect(
      keysBound([
        storageAt('OM_SETTING_SOURCE_CLUSTER'),
        keysAt('OM_SETTING_SOURCE_CLUSTER'),
      ])
    ).toBe(true);
  });

  it('does not bind keys set at another scope', () => {
    expect(
      keysBound([
        storageAt('OM_SETTING_SOURCE_CLUSTER'),
        keysAt('OM_SETTING_SOURCE_GLOBAL'),
      ])
    ).toBe(false);
  });

  it('binds nothing without a storage', () => {
    expect(
      keysBound([setting('backup.storage'), keysAt('OM_SETTING_SOURCE_GLOBAL')])
    ).toBe(false);
  });

  it('reads keys as bound to a pmm storage while typed keys are closed', () => {
    const storedWith = (credentialSource: string) =>
      setting('backup.storage', {
        admin_only: true,
        ...at('OM_SETTING_SOURCE_CLUSTER'),
        value: {
          type: 's3',
          s3: { region: 'eu-central-1', bucket: 'own' },
          credential_source: credentialSource,
        },
      });
    expect(keysBound([storedWith('pmm')])).toBe(true);
    expect(keysBound([storedWith('host')])).toBe(false);
    expect(keysBound([storageAt('OM_SETTING_SOURCE_CLUSTER')])).toBe(false);
  });

  it('reads typed keys as offered only when their key is listed', () => {
    expect(typedKeysOpen([storageAt('OM_SETTING_SOURCE_GLOBAL')])).toBe(false);
    expect(typedKeysOpen([keysAt('OM_SETTING_SOURCE_DEFAULT')])).toBe(true);
  });
});

describe('fieldOfServerError', () => {
  it.each([
    [
      "settings: value for 'backup.storage' is invalid: s3.bucket must be a DNS-compliant bucket name",
      's3.bucket',
    ],
    [
      "settings: value for 'backup.storage' is invalid: path_template must be relative",
      'path_template',
    ],
    [
      'invalid BackupStorageCredentials.AccessKeyId: value length must be between 1 and 128 runes, inclusive',
      'access_key_id',
    ],
    [
      'typed storage keys are not available yet; use credential source host',
      null,
    ],
  ])('%s', (message, field) => {
    expect(fieldOfServerError(message)).toBe(field);
  });
});
