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
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BackupSettingsDialog } from '../src/components/BackupSettingsDialog';
import type { OmSetting, OmSettingSource } from '../src/types';
import { asAdminWhoCannotMutate, asReadOnlyReader } from './auth';

const ACCESS_KEY = 'AKIAZZTESTACCESS01';
const SECRET_KEY = 'zzTestSecretValue/0123456789';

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

const S3_STORAGE = {
  type: 's3',
  s3: { region: 'eu-central-1', bucket: 'inherited-bucket' },
  credential_source: 'host',
};

interface Fixture {
  enabled?: { value: boolean; source: OmSettingSource };
  allowed?: boolean;
  storage?: { value: unknown; source: OmSettingSource };
  keysListed?: boolean;
  keysAt?: OmSettingSource;
}

/** The settings a cluster resolves, as the admin read returns them; the viewer read drops admin-only values. */
const settingsFor = (fixture: Fixture, { admin }: { admin: boolean }) => {
  const settings: OmSetting[] = [
    setting('backup.allowed', {
      value: fixture.allowed ?? true,
      ...(fixture.allowed === false && at('OM_SETTING_SOURCE_GLOBAL')),
    }),
    setting('backup.enabled', {
      value: fixture.enabled?.value ?? false,
      ...(fixture.enabled && at(fixture.enabled.source)),
    }),
    setting('backup.storage', {
      admin_only: true,
      ...(fixture.storage && at(fixture.storage.source)),
      ...(admin && fixture.storage && { value: fixture.storage.value }),
    }),
  ];
  if (fixture.keysListed) {
    settings.push(
      setting('backup.storage.credentials', {
        secret: true,
        ...(fixture.keysAt && at(fixture.keysAt)),
      })
    );
  }
  return settings;
};

interface Call {
  method: string;
  url: string;
  body: unknown;
}

let calls: Call[];
let fixture: Fixture;
let refusal: { status: number; message: string; path?: string } | null;
// A request of that method waits for the promise, so a test can look at the dialog in between.
let hold: { method: string; until: Promise<void> } | null;

const STORED_TYPE: Record<string, string> = {
  BACKUP_STORAGE_TYPE_S3: 's3',
  BACKUP_STORAGE_TYPE_S3_COMPATIBLE: 's3_compatible',
  BACKUP_STORAGE_TYPE_FILESYSTEM: 'filesystem',
};
const STORED_SOURCE: Record<string, string> = {
  BACKUP_CREDENTIAL_SOURCE_HOST: 'host',
  BACKUP_CREDENTIAL_SOURCE_PMM: 'pmm',
};

const holdRequests = (method: string) => {
  let release = () => {};
  const held = {
    method,
    until: new Promise<void>((resolve) => {
      release = resolve;
    }),
  };
  hold = held;
  return () => {
    if (hold === held) {
      hold = null;
    }
    release();
  };
};

const fakeFetch = vi.fn(async (url: string, init?: RequestInit) => {
  const method = init?.method ?? 'GET';
  const body = init?.body ? JSON.parse(init.body as string) : undefined;
  calls.push({ method, url, body });
  if (hold?.method === method) {
    await hold.until;
  }
  if (
    method === 'PUT' &&
    refusal &&
    (!refusal.path || url.endsWith(refusal.path))
  ) {
    return new Response(JSON.stringify({ code: 3, message: refusal.message }), {
      status: refusal.status,
    });
  }
  if (method === 'PUT' && url.endsWith('/settings/backupStorage')) {
    if (body.inherit_storage) {
      fixture = {
        ...fixture,
        storage: { value: S3_STORAGE, source: 'OM_SETTING_SOURCE_GLOBAL' },
        keysAt: undefined,
      };
    } else {
      const source = STORED_SOURCE[body.storage.credential_source];
      fixture = {
        ...fixture,
        storage: {
          value: {
            type: STORED_TYPE[body.storage.type],
            s3: body.storage.s3,
            filesystem: body.storage.filesystem,
            path_template: body.storage.path_template,
            credential_source: source,
          },
          source: 'OM_SETTING_SOURCE_CLUSTER',
        },
        keysAt:
          source !== 'pmm'
            ? undefined
            : body.credentials
              ? 'OM_SETTING_SOURCE_CLUSTER'
              : fixture.keysAt,
      };
    }
  }
  if (method === 'PUT' && url.endsWith('/settings')) {
    fixture = {
      ...fixture,
      enabled: {
        value: body.values['backup.enabled'],
        source: 'OM_SETTING_SOURCE_CLUSTER',
      },
    };
  }
  const admin =
    url.includes('/adminSettings') || url.endsWith('/settings/backupStorage');
  return new Response(
    JSON.stringify({ settings: settingsFor(fixture, { admin }) }),
    { status: 200 }
  );
});

let queryClient: QueryClient;

const renderDialog = (backupOwner = 'operations') => {
  queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <BackupSettingsDialog
        clusterId="c-alpha"
        clusterName="alpha"
        backupOwner={backupOwner}
        onClose={() => {}}
      />
    </QueryClientProvider>
  );
};

const puts = () => calls.filter((call) => call.method === 'PUT');
const saveButton = () => screen.getByRole('button', { name: 'Save' });

const chooseType = async (label: string) => {
  fireEvent.mouseDown(screen.getByRole('combobox', { name: 'Storage type' }));
  fireEvent.click(await screen.findByRole('option', { name: label }));
};

const type = (label: string | RegExp, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });

beforeEach(() => {
  calls = [];
  fixture = {};
  refusal = null;
  hold = null;
  vi.stubGlobal('fetch', fakeFetch);
});

afterEach(() => {
  vi.unstubAllGlobals();
  localStorage.clear();
});

describe('BackupSettingsDialog for a viewer or editor', () => {
  beforeEach(asReadOnlyReader);

  it('reads only the plain settings and shows a summary without inputs or the storage location', async () => {
    fixture = {
      enabled: { value: true, source: 'OM_SETTING_SOURCE_PROJECT' },
      storage: { value: S3_STORAGE, source: 'OM_SETTING_SOURCE_GLOBAL' },
      keysListed: true,
    };
    renderDialog();

    expect(
      await screen.findByText('Storage: set (global); details are for admins')
    ).toBeInTheDocument();
    expect(
      screen.getByText(/Backup: On \(inherited from the project\)/)
    ).toBeInTheDocument();
    expect(screen.getByText('Keys: not set')).toBeInTheDocument();
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(screen.queryByRole('switch')).toBeNull();
    expect(document.body.textContent).not.toContain('inherited-bucket');
    expect(calls.map((call) => call.url)).toEqual([
      '/v1/om/settings?cluster_id=c-alpha',
    ]);
  });

  it('says when nothing is set and when backup is switched off for this PMM', async () => {
    fixture = {
      allowed: false,
      enabled: { value: true, source: 'OM_SETTING_SOURCE_CLUSTER' },
    };
    renderDialog();

    expect(
      await screen.findByText('Backup is switched off for this PMM.')
    ).toBeInTheDocument();
    expect(
      screen.getByText(/Backup: Off \(set on this cluster\)/)
    ).toBeInTheDocument();
    expect(screen.getByText('Storage: not set')).toBeInTheDocument();
    expect(screen.queryByText(/Keys:/)).toBeNull();
  });
});

describe('BackupSettingsDialog for an admin who cannot change settings', () => {
  beforeEach(asAdminWhoCannotMutate);

  it('reads the admin settings and shows them without edit controls', async () => {
    fixture = {
      storage: {
        value: { ...S3_STORAGE, s3: { region: 'us-east-1', bucket: 'own' } },
        source: 'OM_SETTING_SOURCE_CLUSTER',
      },
    };
    renderDialog();

    expect(
      await screen.findByTestId('om-backup-storage-caption')
    ).toHaveTextContent('Set on this cluster');
    expect(calls.map((call) => call.url)).toEqual([
      '/v1/om/adminSettings?cluster_id=c-alpha',
    ]);
    expect(screen.getByLabelText('Bucket')).toHaveValue('own');
    expect(screen.getByLabelText('Bucket')).toBeDisabled();
    expect(
      screen.getByRole('switch', { name: 'Back up this cluster' })
    ).toBeDisabled();
    for (const name of [
      'Save',
      'Revert to inherited',
      'Override for this cluster',
    ]) {
      expect(screen.queryByRole('button', { name })).toBeNull();
    }
  });
});

describe('BackupSettingsDialog for an admin', () => {
  it('reads the admin settings only and offers each storage type its own fields', async () => {
    renderDialog();

    expect(await screen.findByText('Storage: not set')).toBeInTheDocument();
    expect(calls.map((call) => call.url)).toEqual([
      '/v1/om/adminSettings?cluster_id=c-alpha',
    ]);
    expect(screen.getByLabelText('Region')).toBeInTheDocument();
    expect(screen.getByLabelText('Bucket')).toBeInTheDocument();
    expect(screen.queryByLabelText('Endpoint')).toBeNull();

    await chooseType('S3-compatible');
    expect(screen.getByLabelText('Endpoint')).toBeInTheDocument();
    expect(screen.getByLabelText('Region (optional)')).toBeInTheDocument();

    await chooseType('Filesystem');
    expect(screen.getByLabelText('Path')).toBeInTheDocument();
    expect(screen.queryByLabelText('Bucket')).toBeNull();
    expect(screen.queryByRole('radiogroup')).toBeNull();
  });

  it('refuses an invalid storage in the browser, without echoing it, and sends nothing', async () => {
    renderDialog();
    await screen.findByText('Storage: not set');

    type('Region', 'US-EAST-1');
    type('Bucket', '192.168.5.4');
    type(/Path template/, '/abs/{env}');
    fireEvent.click(saveButton());

    expect(
      screen.getByText('Enter an AWS region, such as eu-west-1.')
    ).toBeInTheDocument();
    expect(screen.getByText(/DNS-compliant bucket name/)).toBeInTheDocument();
    expect(screen.getByText(/Use a relative path/)).toBeInTheDocument();
    expect(puts()).toEqual([]);
  });

  it('offers keys typed into PMM only while the server lists their key', async () => {
    renderDialog();
    await screen.findByText('Storage: not set');

    expect(
      screen.getByLabelText('Keys on the hosts or an instance role')
    ).toBeChecked();
    expect(screen.queryByLabelText('Keys typed into PMM')).toBeNull();
    expect(screen.queryByLabelText('Access key ID')).toBeNull();
  });

  describe('with typed keys closed and a pmm storage stored while they were open', () => {
    beforeEach(() => {
      fixture = {
        storage: {
          value: {
            type: 's3_compatible',
            s3: { endpoint: 'https://minio.lab:9000', bucket: 'own' },
            credential_source: 'pmm',
          },
          source: 'OM_SETTING_SOURCE_CLUSTER',
        },
      };
    });

    it('shows the stored source read-only with its keys, and takes no keys', async () => {
      renderDialog();

      expect(
        await screen.findByTestId('om-backup-keys-state')
      ).toHaveTextContent('Keys set');
      expect(screen.getByLabelText('Keys typed into PMM')).toBeChecked();
      expect(screen.getByLabelText('Keys typed into PMM')).toBeDisabled();
      expect(
        screen.getByLabelText('Keys on the hosts or an instance role')
      ).toBeEnabled();
      expect(
        screen.getByText(
          'Typed keys are switched off on this server: to save a change, move this storage to keys on the hosts, a filesystem or the inherited storage.'
        )
      ).toBeInTheDocument();
      expect(screen.queryByLabelText('Access key ID')).toBeNull();
      expect(screen.queryByRole('button', { name: 'Replace keys' })).toBeNull();

      type('Bucket', 'moved');
      expect(screen.queryByLabelText('Access key ID')).toBeNull();
      expect(
        screen.queryByText(/stored keys are for the saved storage/)
      ).toBeNull();
    });

    it('moves the storage to keys on the hosts, deleting the stored keys', async () => {
      renderDialog();
      await screen.findByTestId('om-backup-keys-state');

      fireEvent.click(
        screen.getByLabelText('Keys on the hosts or an instance role')
      );
      expect(screen.queryByLabelText('Keys typed into PMM')).toBeNull();
      expect(
        screen.getByText(
          'Saving deletes the keys stored in PMM for this storage.'
        )
      ).toBeInTheDocument();
      fireEvent.click(saveButton());

      await screen.findByText('Saved.');
      expect(puts()[0].body).toEqual({
        cluster_id: 'c-alpha',
        storage: {
          type: 'BACKUP_STORAGE_TYPE_S3_COMPATIBLE',
          s3: { endpoint: 'https://minio.lab:9000', bucket: 'own' },
          credential_source: 'BACKUP_CREDENTIAL_SOURCE_HOST',
        },
      });
    });

    it('moves the storage to a filesystem, deleting the stored keys', async () => {
      renderDialog();
      await screen.findByTestId('om-backup-keys-state');

      await chooseType('Filesystem');
      type('Path', '/mnt/pbm');
      expect(
        screen.getByText(
          'Saving deletes the keys stored in PMM for this storage.'
        )
      ).toBeInTheDocument();
      fireEvent.click(saveButton());

      await screen.findByText('Saved.');
      expect(puts()[0].body).toEqual({
        cluster_id: 'c-alpha',
        storage: {
          type: 'BACKUP_STORAGE_TYPE_FILESYSTEM',
          filesystem: { path: '/mnt/pbm' },
        },
      });
    });

    it('takes no keys for an inherited pmm storage overridden here', async () => {
      fixture = {
        ...fixture,
        storage: { ...fixture.storage!, source: 'OM_SETTING_SOURCE_GLOBAL' },
      };
      renderDialog();
      fireEvent.click(
        await screen.findByRole('button', { name: 'Override for this cluster' })
      );

      expect(screen.getByLabelText('Keys typed into PMM')).toBeDisabled();
      expect(screen.queryByLabelText('Access key ID')).toBeNull();
    });

    it('refuses a change that keeps the pmm source, and sends nothing', async () => {
      renderDialog();
      await screen.findByTestId('om-backup-keys-state');

      type(/Path template/, '{cluster_id}');
      fireEvent.click(saveButton());

      expect(
        screen.getByText(
          'Typed keys are switched off on this server: move this storage to keys on the hosts, a filesystem or the inherited storage.'
        )
      ).toBeInTheDocument();
      expect(puts()).toEqual([]);
    });

    it('shows the switched-off text once on a refused change, in the note', async () => {
      renderDialog();
      await screen.findByTestId('om-backup-keys-state');
      const note = screen.getByText(/^Typed keys are switched off/);
      expect(note.closest('.MuiAlert-root')).toHaveClass('MuiAlert-colorInfo');

      type(/Path template/, '{cluster_id}');
      fireEvent.click(saveButton());

      const refused = screen.getAllByText(/Typed keys are switched off/);
      expect(refused).toHaveLength(1);
      expect(refused[0]).toHaveTextContent(
        'Typed keys are switched off on this server: move this storage to keys on the hosts, a filesystem or the inherited storage.'
      );
      expect(refused[0].closest('.MuiAlert-root')).toHaveClass(
        'MuiAlert-colorError'
      );
    });

    it('reverts a pmm storage with its keys set to the inherited one', async () => {
      renderDialog();
      expect(
        await screen.findByTestId('om-backup-keys-state')
      ).toHaveTextContent('Keys set');
      expect(screen.queryByLabelText('Access key ID')).toBeNull();

      fireEvent.click(
        screen.getByRole('button', { name: 'Revert to inherited' })
      );

      await screen.findByText('Saved.');
      expect(puts()[0].body).toEqual({
        cluster_id: 'c-alpha',
        inherit_storage: true,
      });
    });
  });

  it('sends typed keys once, then clears them and leaves no copy behind', async () => {
    const log = vi.spyOn(console, 'log');
    const error = vi.spyOn(console, 'error');
    fixture = { keysListed: true };
    renderDialog();
    await screen.findByText('Storage: not set');

    await chooseType('S3-compatible');
    type('Endpoint', 'http://192.0.2.10:9000');
    type('Bucket', 'pmm');
    expect(screen.getByText(/uses http/)).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText('Keys typed into PMM'));
    expect(screen.getByTestId('om-backup-keys-state')).toHaveTextContent(
      'Not set'
    );

    const accessInput = screen.getByLabelText('Access key ID');
    const secretInput = screen.getByLabelText('Secret access key');
    expect(accessInput).toHaveAttribute('type', 'password');
    expect(accessInput).toHaveAttribute('autocomplete', 'new-password');
    expect(secretInput).toHaveAttribute('type', 'password');
    expect(accessInput).toHaveValue('');
    fireEvent.change(accessInput, { target: { value: ACCESS_KEY } });
    fireEvent.change(secretInput, { target: { value: SECRET_KEY } });
    fireEvent.click(saveButton());

    await screen.findByText('Saved.');
    expect(puts()).toEqual([
      {
        method: 'PUT',
        url: '/v1/om/settings/backupStorage',
        body: {
          cluster_id: 'c-alpha',
          storage: {
            type: 'BACKUP_STORAGE_TYPE_S3_COMPATIBLE',
            s3: { endpoint: 'http://192.0.2.10:9000', bucket: 'pmm' },
            credential_source: 'BACKUP_CREDENTIAL_SOURCE_PMM',
          },
          credentials: {
            access_key_id: ACCESS_KEY,
            secret_access_key: SECRET_KEY,
          },
        },
      },
    ]);
    await waitFor(() =>
      expect(screen.getByTestId('om-backup-keys-state')).toHaveTextContent(
        'Keys set'
      )
    );
    expect(screen.queryByLabelText('Access key ID')).toBeNull();
    expect(screen.getByTestId('om-backup-storage-caption')).toHaveTextContent(
      'Set on this cluster'
    );

    fireEvent.click(screen.getByRole('button', { name: 'Replace keys' }));
    expect(screen.getByLabelText('Access key ID')).toHaveValue('');
    expect(screen.getByLabelText('Secret access key')).toHaveValue('');

    await waitFor(() =>
      expect(queryClient.getMutationCache().getAll()).toEqual([])
    );
    const cached = JSON.stringify(
      queryClient
        .getQueryCache()
        .getAll()
        .map((query) => [query.queryKey, query.state.data])
    );
    expect(cached).not.toContain(SECRET_KEY);
    expect(cached).not.toContain(ACCESS_KEY);
    for (const storage of [localStorage, sessionStorage]) {
      expect(JSON.stringify({ ...storage })).not.toContain(SECRET_KEY);
    }
    for (const spy of [log, error]) {
      expect(JSON.stringify(spy.mock.calls)).not.toContain(SECRET_KEY);
    }
  });

  it('keeps the saved storage until the read catches up, and disables the key inputs while saving', async () => {
    fixture = { keysListed: true };
    renderDialog();
    await screen.findByText('Storage: not set');

    await chooseType('S3-compatible');
    type('Endpoint', 'https://minio.lab:9000');
    type('Bucket', 'pmm');
    fireEvent.click(screen.getByLabelText('Keys typed into PMM'));
    type('Access key ID', ACCESS_KEY);
    type('Secret access key', SECRET_KEY);
    const releasePut = holdRequests('PUT');
    fireEvent.click(saveButton());

    await waitFor(() => expect(puts()).toHaveLength(1));
    expect(screen.getByLabelText('Access key ID')).toBeDisabled();
    expect(screen.getByLabelText('Secret access key')).toBeDisabled();

    const releaseGet = holdRequests('GET');
    releasePut();
    await screen.findByText('Saved.');
    expect(screen.getByTestId('om-backup-storage-caption')).toHaveTextContent(
      'Set on this cluster'
    );
    expect(screen.getByTestId('om-backup-keys-state')).toHaveTextContent(
      'Keys set'
    );
    expect(screen.queryByLabelText('Access key ID')).toBeNull();
    expect(saveButton()).toBeDisabled();
    releaseGet();
  });

  it('clears typed keys when the storage stops using them', async () => {
    fixture = { keysListed: true };
    renderDialog();
    await screen.findByText('Storage: not set');

    await chooseType('S3-compatible');
    type('Endpoint', 'https://minio.lab:9000');
    type('Bucket', 'pmm');
    fireEvent.click(screen.getByLabelText('Keys typed into PMM'));
    type('Access key ID', ACCESS_KEY);
    type('Secret access key', SECRET_KEY);
    fireEvent.click(
      screen.getByLabelText('Keys on the hosts or an instance role')
    );
    fireEvent.click(screen.getByLabelText('Keys typed into PMM'));

    expect(screen.getByLabelText('Access key ID')).toHaveValue('');
    expect(screen.getByLabelText('Secret access key')).toHaveValue('');
  });

  it('asks for new keys when the storage moves to another bucket', async () => {
    fixture = {
      keysListed: true,
      keysAt: 'OM_SETTING_SOURCE_CLUSTER',
      storage: {
        value: {
          type: 's3_compatible',
          s3: { endpoint: 'https://minio.lab:9000', bucket: 'own' },
          credential_source: 'pmm',
        },
        source: 'OM_SETTING_SOURCE_CLUSTER',
      },
    };
    renderDialog();

    expect(await screen.findByTestId('om-backup-keys-state')).toHaveTextContent(
      'Keys set'
    );
    type(/Path template/, '{cluster_id}');
    expect(screen.queryByLabelText('Access key ID')).toBeNull();

    type('Bucket', 'moved');
    expect(
      screen.getByText(/stored keys are for the saved storage/)
    ).toBeInTheDocument();
    fireEvent.click(saveButton());
    expect(screen.getByText('Enter the access key ID.')).toBeInTheDocument();
    expect(puts()).toEqual([]);

    type('Access key ID', ACCESS_KEY);
    type('Secret access key', SECRET_KEY);
    fireEvent.click(saveButton());
    await screen.findByText('Saved.');
    expect(puts()[0].body).toEqual({
      cluster_id: 'c-alpha',
      storage: {
        type: 'BACKUP_STORAGE_TYPE_S3_COMPATIBLE',
        s3: { endpoint: 'https://minio.lab:9000', bucket: 'moved' },
        path_template: '{cluster_id}',
        credential_source: 'BACKUP_CREDENTIAL_SOURCE_PMM',
      },
      credentials: {
        access_key_id: ACCESS_KEY,
        secret_access_key: SECRET_KEY,
      },
    });
  });

  it('drops typed keys once the bucket moves back, and asks for them afresh', async () => {
    fixture = {
      keysListed: true,
      keysAt: 'OM_SETTING_SOURCE_CLUSTER',
      storage: {
        value: {
          type: 's3_compatible',
          s3: { endpoint: 'https://minio.lab:9000', bucket: 'own' },
          credential_source: 'pmm',
        },
        source: 'OM_SETTING_SOURCE_CLUSTER',
      },
    };
    renderDialog();
    await screen.findByTestId('om-backup-keys-state');

    type('Bucket', 'moved');
    type('Access key ID', ACCESS_KEY);
    type('Secret access key', SECRET_KEY);
    type('Bucket', 'own');
    expect(screen.queryByLabelText('Access key ID')).toBeNull();
    expect(saveButton()).toBeDisabled();

    type('Bucket', 'moved');
    expect(screen.getByLabelText('Access key ID')).toHaveValue('');
    expect(screen.getByLabelText('Secret access key')).toHaveValue('');
  });

  it('warns that keys on the hosts delete the stored keys, and hides the key inputs', async () => {
    fixture = {
      keysListed: true,
      keysAt: 'OM_SETTING_SOURCE_CLUSTER',
      storage: {
        value: {
          type: 's3',
          s3: { region: 'us-east-1', bucket: 'own' },
          credential_source: 'pmm',
        },
        source: 'OM_SETTING_SOURCE_CLUSTER',
      },
    };
    renderDialog();

    expect(await screen.findByTestId('om-backup-keys-state')).toHaveTextContent(
      'Keys set'
    );
    expect(screen.queryByLabelText('Access key ID')).toBeNull();
    fireEvent.click(
      screen.getByLabelText('Keys on the hosts or an instance role')
    );

    expect(
      screen.getByText(/deletes the keys stored in PMM/)
    ).toBeInTheDocument();
    expect(screen.queryByTestId('om-backup-keys-state')).toBeNull();
    fireEvent.click(saveButton());
    await screen.findByText('Saved.');
    expect(puts()[0].body).toEqual({
      cluster_id: 'c-alpha',
      storage: {
        type: 'BACKUP_STORAGE_TYPE_S3',
        s3: { region: 'us-east-1', bucket: 'own' },
        credential_source: 'BACKUP_CREDENTIAL_SOURCE_HOST',
      },
    });
  });

  it('shows an inherited storage read-only until the admin overrides it for this cluster', async () => {
    fixture = {
      storage: { value: S3_STORAGE, source: 'OM_SETTING_SOURCE_GLOBAL' },
    };
    renderDialog();

    expect(
      await screen.findByTestId('om-backup-storage-caption')
    ).toHaveTextContent('Inherited from the global setting');
    expect(screen.getByLabelText('Bucket')).toHaveValue('inherited-bucket');
    expect(screen.getByLabelText('Bucket')).toBeDisabled();
    expect(saveButton()).toBeDisabled();

    fireEvent.click(
      screen.getByRole('button', { name: 'Override for this cluster' })
    );
    expect(screen.getByLabelText('Bucket')).toBeEnabled();
    type('Bucket', 'own-bucket');
    fireEvent.click(saveButton());

    await screen.findByText('Saved.');
    expect(puts()[0].body).toMatchObject({
      cluster_id: 'c-alpha',
      storage: { s3: { region: 'eu-central-1', bucket: 'own-bucket' } },
    });
  });

  it('reverts a cluster storage to the inherited one', async () => {
    fixture = {
      storage: {
        value: { ...S3_STORAGE, s3: { region: 'us-east-1', bucket: 'own' } },
        source: 'OM_SETTING_SOURCE_CLUSTER',
      },
    };
    renderDialog();

    fireEvent.click(
      await screen.findByRole('button', { name: 'Revert to inherited' })
    );

    await waitFor(() =>
      expect(screen.getByTestId('om-backup-storage-caption')).toHaveTextContent(
        'Inherited from the global setting'
      )
    );
    expect(puts()).toEqual([
      {
        method: 'PUT',
        url: '/v1/om/settings/backupStorage',
        body: { cluster_id: 'c-alpha', inherit_storage: true },
      },
    ]);
  });

  it('keeps the switch editable while backup is switched off for this PMM, and saves it', async () => {
    fixture = { allowed: false };
    renderDialog();

    expect(
      await screen.findByText('Backup is switched off for this PMM.')
    ).toBeInTheDocument();
    const toggle = screen.getByRole('switch', { name: 'Back up this cluster' });
    expect(toggle).toBeEnabled();
    expect(
      screen.getByText(
        /Inherited from the default\. Backup for this cluster: Off/
      )
    ).toBeInTheDocument();
    fireEvent.click(toggle);
    expect(
      screen.getByText('Backup for this cluster: Off')
    ).toBeInTheDocument();
    fireEvent.click(saveButton());

    await screen.findByText('Saved.');
    expect(puts()).toEqual([
      {
        method: 'PUT',
        url: '/v1/om/settings',
        body: { cluster_id: 'c-alpha', values: { 'backup.enabled': true } },
      },
    ]);
  });

  it('shows the saved switch until the read catches up, keeping the values its answer withholds', async () => {
    fixture = {
      storage: {
        value: {
          type: 's3',
          s3: { region: 'eu-central-1', bucket: 'own' },
          credential_source: 'host',
        },
        source: 'OM_SETTING_SOURCE_CLUSTER',
      },
    };
    renderDialog();
    const toggle = await screen.findByRole('switch', {
      name: 'Back up this cluster',
    });
    fireEvent.click(toggle);
    const releaseGet = holdRequests('GET');
    fireEvent.click(saveButton());

    await screen.findByText('Saved.');
    expect(toggle).toBeChecked();
    expect(screen.getByText('Backup for this cluster: On')).toBeInTheDocument();
    expect(saveButton()).toBeDisabled();
    releaseGet();
  });

  it('shows a refusal at the field it names, keeping the typed keys out of the page text', async () => {
    fixture = { keysListed: true };
    refusal = {
      status: 400,
      message:
        "settings: value for 'backup.storage' is invalid: s3.bucket must be a DNS-compliant bucket name",
    };
    renderDialog();
    await screen.findByText('Storage: not set');

    await chooseType('S3-compatible');
    type('Endpoint', 'https://minio.lab:9000');
    type('Bucket', 'pmm');
    fireEvent.click(screen.getByLabelText('Keys typed into PMM'));
    type('Access key ID', ACCESS_KEY);
    type('Secret access key', SECRET_KEY);
    fireEvent.click(saveButton());

    const bucket = screen.getByLabelText('Bucket');
    await waitFor(() => expect(bucket).toHaveAttribute('aria-invalid', 'true'));
    expect(
      screen.getByText(/s3\.bucket must be a DNS-compliant/)
    ).toBeInTheDocument();
    expect(document.body.textContent).not.toContain(SECRET_KEY);
    expect(document.body.textContent).not.toContain(ACCESS_KEY);
  });

  it('shows a refusal that names no field above the form', async () => {
    refusal = {
      status: 400,
      message:
        'typed storage keys are not available yet; use credential source host',
    };
    renderDialog();
    await screen.findByText('Storage: not set');

    type('Region', 'us-east-1');
    type('Bucket', 'pmm-backups');
    fireEvent.click(saveButton());

    const alert = (
      await screen.findByText(/typed storage keys are not available yet/)
    ).closest('[role="alert"]') as HTMLElement;
    expect(
      within(alert).getByText(/Could not save the storage/)
    ).toBeInTheDocument();
  });

  it('shows a refusal naming a field the form hides above the form, and drops it once the admin edits', async () => {
    refusal = {
      status: 400,
      message:
        "settings: value for 'backup.storage' is invalid: s3.endpoint is only for s3_compatible",
    };
    renderDialog();
    await screen.findByText('Storage: not set');

    type('Region', 'us-east-1');
    type('Bucket', 'pmm-backups');
    fireEvent.click(saveButton());

    const alert = (await screen.findByText(/s3\.endpoint is only for/)).closest(
      '[role="alert"]'
    ) as HTMLElement;
    expect(
      within(alert).getByText(/Could not save the storage/)
    ).toBeInTheDocument();

    type('Bucket', 'pmm-backups-2');
    expect(screen.queryByText(/s3\.endpoint is only for/)).toBeNull();
  });

  it('does not report a save while the storage half was refused', async () => {
    refusal = {
      status: 400,
      message: 'storage refused',
      path: '/settings/backupStorage',
    };
    renderDialog();
    await screen.findByText('Storage: not set');

    fireEvent.click(
      screen.getByRole('switch', { name: 'Back up this cluster' })
    );
    type('Region', 'us-east-1');
    type('Bucket', 'pmm-backups');
    fireEvent.click(saveButton());

    await screen.findByText('storage refused');
    expect(puts().map((call) => call.url)).toEqual([
      '/v1/om/settings',
      '/v1/om/settings/backupStorage',
    ]);
    expect(screen.queryByText('Saved.')).toBeNull();
  });

  it('leaves the storage alone where PBM was not installed by Operations', async () => {
    fixture = {
      storage: { value: S3_STORAGE, source: 'OM_SETTING_SOURCE_GLOBAL' },
    };
    renderDialog('');

    expect(
      await screen.findByText('Install PBM to choose its storage.')
    ).toBeInTheDocument();
    expect(screen.getByLabelText('Bucket')).toBeDisabled();
    expect(
      screen.queryByRole('button', { name: 'Override for this cluster' })
    ).toBeNull();
    expect(
      screen.getByRole('switch', { name: 'Back up this cluster' })
    ).toBeEnabled();
  });
});
