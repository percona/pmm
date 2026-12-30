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
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import {
  QueryClient,
  QueryClientProvider,
  onlineManager,
} from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BackupSettingsDialog } from '../src/components/BackupSettingsDialog';
import { PBM_KEY } from '../src/pbmHooks';
import { ADMIN_SETTINGS_KEY } from '../src/settingsHooks';
import type {
  OmPbmConfigureState,
  OmSetting,
  OmSettingSource,
} from '../src/types';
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
let refusal: {
  status: number;
  message: string;
  path?: string;
  code?: number;
} | null;
// A request of that method, and path when given, waits for the promise, so a test can look at the dialog in between.
let hold: { method: string; path?: string; until: Promise<void> } | null;
// Answers a request before the settings fake does, when it returns a response.
let serve: ((call: Call) => Response | null) | null;
// The configure state the cluster's backup summary carries, none when unset.
let summaryConfigure: OmPbmConfigureState | undefined;
// Who owns PBM on the cluster, as its backup summary says.
let summaryOwner: string;

const PBM_SUMMARY = {
  cluster_id: 'c-alpha',
  state: 'read',
  reason: '',
  storage_type: 's3',
  backup_count: 0,
  stale: false,
  installed_by_operations: true,
  backup_owner: 'operations',
};

const STORED_TYPE: Record<string, string> = {
  BACKUP_STORAGE_TYPE_S3: 's3',
  BACKUP_STORAGE_TYPE_S3_COMPATIBLE: 's3_compatible',
  BACKUP_STORAGE_TYPE_FILESYSTEM: 'filesystem',
};
const STORED_SOURCE: Record<string, string> = {
  BACKUP_CREDENTIAL_SOURCE_HOST: 'host',
  BACKUP_CREDENTIAL_SOURCE_PMM: 'pmm',
};

const holdRequests = (method: string, path?: string) => {
  let release = () => {};
  const held = {
    method,
    path,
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
  if (hold?.method === method && (!hold.path || url.endsWith(hold.path))) {
    await hold.until;
  }
  const served = serve?.({ method, url, body });
  if (served) {
    return served;
  }
  if (url.endsWith('/clusters/pbmSummaries')) {
    const summary = {
      ...PBM_SUMMARY,
      backup_owner: summaryOwner,
      ...(summaryConfigure && { configure: summaryConfigure }),
    };
    return new Response(JSON.stringify({ summaries: [summary] }), {
      status: 200,
    });
  }
  if (
    method === 'PUT' &&
    refusal &&
    (!refusal.path || url.endsWith(refusal.path))
  ) {
    return new Response(
      JSON.stringify({ code: refusal.code ?? 3, message: refusal.message }),
      { status: refusal.status }
    );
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

const renderDialog = (
  backupOwner = 'operations',
  configure?: OmPbmConfigureState,
  onClose = () => {}
) => {
  summaryOwner = backupOwner;
  summaryConfigure = configure;
  queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <BackupSettingsDialog
        clusterId="c-alpha"
        clusterName="alpha"
        onClose={onClose}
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
  serve = null;
  summaryConfigure = undefined;
  vi.stubGlobal('fetch', fakeFetch);
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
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
    expect(calls.map((call) => call.url).sort()).toEqual([
      '/v1/om/clusters/pbmSummaries',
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
    expect(calls.map((call) => call.url).sort()).toEqual([
      '/v1/om/adminSettings?cluster_id=c-alpha',
      '/v1/om/clusters/pbmSummaries',
      '/v1/om/storageKeys?cluster_id=c-alpha',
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
  it('keeps reading until the backup summary says who owns PBM, so the storage never shows locked first', async () => {
    const releaseSummaries = holdRequests('GET', '/clusters/pbmSummaries');
    renderDialog();
    await waitFor(() =>
      expect(
        queryClient.getQueryState([
          ADMIN_SETTINGS_KEY,
          { cluster_id: 'c-alpha' },
        ])?.status
      ).toBe('success')
    );
    expect(
      screen.getByRole('progressbar', { name: 'Reading the backup settings' })
    ).toBeInTheDocument();
    expect(screen.queryByText('Install PBM to choose its storage.')).toBeNull();

    releaseSummaries();
    expect(await screen.findByText('Storage: not set')).toBeInTheDocument();
    expect(
      screen.queryByRole('progressbar', { name: 'Reading the backup settings' })
    ).toBeNull();
    expect(screen.getByLabelText('Bucket')).toBeEnabled();
  });

  it('reads the admin settings only and offers each storage type its own fields', async () => {
    renderDialog();

    expect(await screen.findByText('Storage: not set')).toBeInTheDocument();
    expect(calls.map((call) => call.url).sort()).toEqual([
      '/v1/om/adminSettings?cluster_id=c-alpha',
      '/v1/om/clusters/pbmSummaries',
      '/v1/om/storageKeys?cluster_id=c-alpha',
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

  it('starts a new S3 storage with typed keys while they are offered', async () => {
    fixture = { keysListed: true };
    renderDialog();
    await screen.findByText('Storage: not set');

    expect(
      screen
        .getAllByRole('radio')
        .map((radio) => [
          radio.getAttribute('value'),
          (radio as HTMLInputElement).checked,
        ])
    ).toEqual([
      ['pmm', true],
      ['host', false],
    ]);
    expect(saveButton()).toBeDisabled();
    const text = screen.getByTestId('om-backup-typed-keys');
    expect(text).toHaveTextContent('needs systemd 247 or newer');
    expect(text).toHaveTextContent('Use one key for each cluster');
    expect(screen.queryByTestId('om-backup-host-keys')).toBeNull();
    expect(screen.queryByTestId('om-backup-key-change')).toBeNull();
    fireEvent.click(
      screen.getByLabelText('Keys on the hosts or an instance role')
    );
    expect(screen.getByTestId('om-backup-host-keys')).toBeInTheDocument();
    expect(screen.queryByTestId('om-backup-typed-keys')).toBeNull();
  });

  it('leaves a stored storage on the keys of its hosts while typed keys are offered', async () => {
    fixture = { keysListed: true, storage: OWN_S3 };
    renderDialog();
    expect(
      await screen.findByLabelText('Keys on the hosts or an instance role')
    ).toBeChecked();
    expect(saveButton()).toBeDisabled();
  });

  it.each([
    ['OM_SETTING_SOURCE_PROJECT', 'the project'],
    ['OM_SETTING_SOURCE_GLOBAL', 'all clusters'],
  ] as const)(
    'warns that a key typed at %s is on the hosts of every cluster that uses it',
    async (source, reach) => {
      fixture = {
        keysListed: true,
        keysAt: source,
        storage: {
          value: { ...S3_STORAGE, credential_source: 'pmm' },
          source,
        },
      };
      renderDialog();
      const warning = await screen.findByTestId('om-backup-shared-key');
      expect(warning).toHaveTextContent(`This key is typed for ${reach},`);
      expect(warning).toHaveTextContent('Use one key for each cluster');
      fireEvent.click(
        screen.getByRole('button', { name: 'Override for this cluster' })
      );
      expect(screen.queryByTestId('om-backup-shared-key')).toBeNull();
      expect(screen.getByTestId('om-backup-typed-keys')).toHaveTextContent(
        'Use one key for each cluster'
      );
    }
  );

  it("offers to apply the settings again for a key in PBM's configuration only once they are applied", async () => {
    fixture = { storage: OWN_S3 };
    serve = ({ url }) =>
      url.includes('/storageKeys')
        ? new Response(JSON.stringify({ keys_in_pbm_config: true }), {
            status: 200,
          })
        : null;
    const { unmount } = renderDialog('operations', {
      state: 'pending_apply',
      operation_id: '',
      reason: '',
    });
    await screen.findByTestId('om-keys-in-pbm-config');
    expect(screen.queryByRole('button', { name: 'Configure' })).toBeNull();
    unmount();
    renderDialog('operations', {
      state: 'applied',
      operation_id: '',
      reason: '',
    });
    await screen.findByTestId('om-keys-in-pbm-config');
    expect(screen.getByRole('button', { name: 'Configure' })).toBeEnabled();
  });

  it('says where keys on the hosts go, and only for an S3 storage', async () => {
    renderDialog();
    await screen.findByText('Storage: not set');

    expect(screen.getByTestId('om-backup-host-keys')).toHaveTextContent(
      "Keys on the hosts go in /etc/pbm-agent/storage.env on each data-bearing member, as AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY, in a regular file (not a link) owned by root with mode 0600, in a directory (not a link) owned by root that only root can write. PMM's pbm-agent setup loads this file and never writes or removes it. Restart pbm-agent on each member after changing the file."
    );
    await chooseType('S3-compatible');
    expect(screen.getByTestId('om-backup-host-keys')).toBeInTheDocument();
    await chooseType('Filesystem');
    expect(screen.queryByTestId('om-backup-host-keys')).toBeNull();
  });

  it('says a filesystem path is one shared directory that must exist, be writable by pbm-agent and readable across members, and is checked', async () => {
    renderDialog();
    await screen.findByText('Storage: not set');

    await chooseType('Filesystem');
    expect(screen.getByLabelText('Path')).toHaveAccessibleDescription(
      'One directory shared by every data-bearing member at this same path, such as an NFS mount. It must already exist on each member, and pbm-agent must run there as a user that can write it, with the same numeric uid and gid on every member so each can read and write what the others create (or let the storage server map all users to one). PMM checks this before it applies the settings, and never creates the directory.'
    );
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
      expect(screen.queryByTestId('om-backup-host-keys')).toBeNull();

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
    expect(screen.getByTestId('om-backup-key-change')).toHaveTextContent(
      'one member at a time and restarts pbm-agent there, never MongoDB. Keep the old key until PMM says that you can revoke it.'
    );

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

  it('shows in full why PMM cannot check a filesystem storage on every member, keeping what the admin entered', async () => {
    const message =
      'PMM did not install PBM on node03:27017, so it cannot check that a backup agent there sees the shared directory a filesystem storage needs; if that server has left the replica set, remove its service from PMM, otherwise uninstall PBM from this cluster through PMM, remove any pbm-agent there that PMM did not install, and install PBM again; then try again';
    refusal = {
      status: 400,
      code: 9,
      message,
      path: '/settings/backupStorage',
    };
    renderDialog();
    await screen.findByText('Storage: not set');

    await chooseType('Filesystem');
    type('Path', '/mnt/pbm');
    fireEvent.click(saveButton());

    const alert = (await screen.findByText(message)).closest(
      '[role="alert"]'
    ) as HTMLElement;
    expect(alert).toHaveTextContent(`Could not save the storage: ${message}`);
    expect(
      screen.getByRole('combobox', { name: 'Storage type' })
    ).toHaveTextContent('Filesystem');
    expect(screen.getByLabelText('Path')).toHaveValue('/mnt/pbm');
    expect(saveButton()).toBeEnabled();
    expect(screen.queryByText('Saved.')).toBeNull();
    expect(puts().map((call) => call.url)).toEqual([
      '/v1/om/settings/backupStorage',
    ]);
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

  it('shows the saved storage though the settings were read again after the switch', async () => {
    fixture = { storage: OWN_S3 };
    renderDialog();
    fireEvent.click(
      await screen.findByRole('switch', { name: 'Back up this cluster' })
    );
    type('Bucket', 'moved');
    const releaseStorage = holdRequests('PUT', '/settings/backupStorage');
    fireEvent.click(saveButton());
    await waitFor(() => expect(puts()).toHaveLength(2));
    await act(() => queryClient.invalidateQueries());

    const releaseGet = holdRequests('GET');
    releaseStorage();
    await screen.findByText('Saved.');
    expect(screen.getByLabelText('Bucket')).toHaveValue('moved');
    expect(saveButton()).toBeDisabled();
    releaseGet();
  });

  it('says the switch was saved when the storage was refused, and sends only the storage next', async () => {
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
    expect(
      screen.getByText('The backup switch was saved.')
    ).toBeInTheDocument();

    refusal = null;
    calls = [];
    fireEvent.click(saveButton());
    await screen.findByText('Saved.');
    expect(puts().map((call) => call.url)).toEqual([
      '/v1/om/settings/backupStorage',
    ]);
    expect(screen.queryByText('The backup switch was saved.')).toBeNull();
  });

  describe('while a Save of the switch and typed keys is on its way', () => {
    const fillIn = async (withSwitch = true) => {
      fixture = { keysListed: true };
      const onClose = vi.fn();
      const view = renderDialog('operations', undefined, onClose);
      await screen.findByText('Storage: not set');
      if (withSwitch) {
        fireEvent.click(
          screen.getByRole('switch', { name: 'Back up this cluster' })
        );
      }
      type('Region', 'us-east-1');
      type('Bucket', 'pmm-backups');
      fireEvent.click(screen.getByLabelText('Keys typed into PMM'));
      type('Access key ID', ACCESS_KEY);
      type('Secret access key', SECRET_KEY);
      return { ...view, onClose };
    };
    const save = async (heldPath: string) => {
      const view = await fillIn();
      const release = holdRequests('PUT', heldPath);
      fireEvent.click(saveButton());
      await waitFor(() => expect(puts().at(-1)?.url).toContain(heldPath));
      return { ...view, release };
    };
    const cached = () =>
      JSON.stringify(
        queryClient
          .getMutationCache()
          .getAll()
          .map((mutation) => mutation.state)
      );

    it.each(['/settings', '/settings/backupStorage'])(
      'ignores Escape and the backdrop until %s answers',
      async (path) => {
        const { onClose, release } = await save(path);
        const leave = () => {
          fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
          const container = document.querySelector('.MuiDialog-container');
          if (!container) {
            throw new Error('no dialog container');
          }
          fireEvent.mouseDown(container);
          fireEvent.click(container);
        };
        await waitFor(() =>
          expect(screen.getByRole('button', { name: 'Close' })).toBeDisabled()
        );
        leave();
        expect(onClose).not.toHaveBeenCalled();

        release();
        await screen.findByText('Saved.');
        leave();
        expect(onClose).toHaveBeenCalledTimes(2);
      }
    );

    it('sends no storage and keeps no keys when it is unmounted before the switch answers', async () => {
      const { unmount, release } = await save('/settings');
      unmount();
      release();
      await waitFor(() => expect(queryClient.isMutating()).toBe(0));
      await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
      expect(puts().map((call) => call.url)).toEqual(['/v1/om/settings']);
      expect(cached()).not.toContain(SECRET_KEY);
    });

    it('keeps no keys when it is unmounted before the storage answers', async () => {
      const { unmount, release } = await save('/settings/backupStorage');
      expect(cached()).toContain(SECRET_KEY);
      unmount();
      release();
      await waitFor(() => expect(cached()).not.toContain(SECRET_KEY));
    });

    /** A server that never answers a PUT to `path`; `expire` runs out the write's time limit. */
    const neverAnswer = (path: string) => {
      const limit = new AbortController();
      const timeout = vi
        .spyOn(AbortSignal, 'timeout')
        .mockReturnValue(limit.signal);
      vi.stubGlobal('fetch', (url: string, init?: RequestInit) => {
        const answer = fakeFetch(url, init);
        return init?.method === 'PUT' && url.endsWith(path)
          ? new Promise((_resolve, reject) => {
              init.signal?.addEventListener('abort', () =>
                reject(init.signal?.reason)
              );
            })
          : answer;
      });
      return {
        timeout,
        expire: () =>
          act(async () =>
            limit.abort(new DOMException('timed out', 'TimeoutError'))
          ),
      };
    };
    const reads = () =>
      calls.filter((call) => call.url.includes('/adminSettings')).length;
    const closeButton = () => screen.getByRole('button', { name: 'Close' });

    it('says the switch is not known to be saved once PMM does not answer, and sends no storage', async () => {
      const { timeout, expire } = neverAnswer('/settings');
      const { onClose, release } = await save('/settings');
      // The write arrives; only its answer is lost.
      release();
      await waitFor(() => expect(closeButton()).toBeDisabled());
      expect(timeout).toHaveBeenCalledWith(90_000);
      const before = reads();
      await expire();

      await waitFor(() => expect(closeButton()).toBeEnabled());
      const error = screen.getByTestId('om-error');
      expect(error).toHaveTextContent(
        /PMM did not answer.*It is not known whether the backup switch was saved/
      );
      expect(error).toHaveTextContent('The storage was not sent.');
      expect(error).not.toHaveTextContent('Could not');
      await waitFor(() => expect(reads()).toBeGreaterThan(before));
      await waitFor(() =>
        expect(
          screen.getByRole('switch', { name: 'Back up this cluster' })
        ).toBeChecked()
      );
      expect(puts().map((call) => call.url)).toEqual(['/v1/om/settings']);
      expect(cached()).not.toContain(SECRET_KEY);
      fireEvent.click(closeButton());
      expect(onClose).toHaveBeenCalledTimes(1);
    });

    it('says the storage is not known to be saved once PMM does not answer, and keeps no keys once closed', async () => {
      const { expire } = neverAnswer('/settings/backupStorage');
      const { unmount } = await save('/settings/backupStorage');
      await waitFor(() => expect(closeButton()).toBeDisabled());
      const before = reads();
      await expire();

      await waitFor(() => expect(closeButton()).toBeEnabled());
      expect(screen.getByTestId('om-error')).toHaveTextContent(
        /PMM did not answer.*It is not known whether the storage was saved/
      );
      await waitFor(() => expect(reads()).toBeGreaterThan(before));
      unmount();
      await waitFor(() => expect(cached()).not.toContain(SECRET_KEY));
    });

    it("takes the proxy's own timeout as no answer", async () => {
      refusal = { status: 504, message: 'timeout', path: '/settings' };
      const { release } = await save('/settings');
      release();
      expect(await screen.findByTestId('om-error')).toHaveTextContent(
        'PMM did not answer'
      );
    });

    it.each([
      ['the switch and the storage', true],
      ['the storage alone', false],
    ])(
      'fails at once offline for %s, and sends nothing once the network returns',
      async (_what, withSwitch) => {
        const { unmount } = await fillIn(withSwitch);
        vi.stubGlobal('fetch', (url: string, init?: RequestInit) =>
          onlineManager.isOnline()
            ? fakeFetch(url, init)
            : Promise.reject(new TypeError('Failed to fetch'))
        );
        onlineManager.setOnline(false);
        try {
          fireEvent.click(saveButton());
          expect(await screen.findByText('Failed to fetch')).toBeVisible();
          await waitFor(() => expect(closeButton()).toBeEnabled());
          unmount();
        } finally {
          onlineManager.setOnline(true);
        }
        await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
        expect(puts()).toEqual([]);
        expect(cached()).not.toContain(SECRET_KEY);
      }
    );
  });

  it('keeps the form when the settings cannot be read again during a Save', async () => {
    renderDialog();
    fireEvent.click(
      await screen.findByRole('switch', { name: 'Back up this cluster' })
    );
    type('Region', 'us-east-1');
    type('Bucket', 'pmm-backups');
    const release = holdRequests('PUT', '/settings');
    fireEvent.click(saveButton());
    await waitFor(() => expect(puts()).toHaveLength(1));
    serve = ({ method, url }) =>
      method === 'GET' && url.includes('/adminSettings')
        ? json({ message: 'reads are down' }, 500)
        : null;
    await act(() => queryClient.invalidateQueries());
    await waitFor(() =>
      expect(
        queryClient
          .getQueryCache()
          .findAll({ queryKey: [ADMIN_SETTINGS_KEY] })
          .map((query) => query.state.status)
      ).toEqual(['error'])
    );
    expect(screen.getByLabelText('Bucket')).toHaveValue('pmm-backups');

    release();
    await screen.findByText('Saved.');
    expect(puts()).toHaveLength(2);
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

  it('follows the backup summary when PBM is installed or uninstalled while the dialog is open', async () => {
    fixture = {
      storage: { value: S3_STORAGE, source: 'OM_SETTING_SOURCE_GLOBAL' },
    };
    renderDialog('');
    expect(
      await screen.findByText('Install PBM to choose its storage.')
    ).toBeInTheDocument();
    expect(screen.getByLabelText('Bucket')).toBeDisabled();

    summaryOwner = 'operations';
    await act(() => queryClient.invalidateQueries({ queryKey: PBM_KEY }));
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Override for this cluster' })
      ).toBeInTheDocument()
    );
    expect(screen.queryByText('Install PBM to choose its storage.')).toBeNull();

    summaryOwner = '';
    await act(() => queryClient.invalidateQueries({ queryKey: PBM_KEY }));
    expect(
      await screen.findByText('Install PBM to choose its storage.')
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Override for this cluster' })
    ).toBeNull();
  });
});

const OPEN_CONFIGURE = '0b7c1f6e-3d2a-4c5b-9e8f-1a2b3c4d5e6f';

const json = (value: unknown, status = 200) =>
  new Response(JSON.stringify(value), { status });

const configureOp = (
  status: string,
  overrides: Record<string, unknown> = {}
) => ({
  id: 'op-cfg',
  kind: 'pbm.configure',
  kind_version: 1,
  cluster_id: 'c-alpha',
  status,
  version: 3,
  params_revision: 1,
  trigger: 'user',
  created_at: '2026-12-23T10:00:00Z',
  residual_hosts: [],
  ...overrides,
});

const runStep = (step: string, status: string) => ({
  id: `${step}-rs`,
  target_kind: 'replica_set',
  target_id: 'rs-1',
  phase: 'run',
  step,
  attempt: 1,
  status,
  epoch: 1,
});

const CONFIGURE_PLAN = {
  operation_id: 'op-cfg',
  cluster_id: 'c-alpha',
  configured_before: true,
  current_unknown: false,
  changes: [
    {
      path: 'storage.s3.bucket',
      old_value: '"own"',
      new_value: '"moved"',
      secret_state: '',
    },
  ],
  impact: [
    'PBM stores the new configuration and then checks the storage from every backup agent.',
  ],
  pbm_version: '2.17.0',
  stale: false,
};

const ROTATED_MEMBER = {
  member_id: 'm-1',
  host: 'node-a',
  state: 'MEMBER_STORAGE_KEY_STATE_IN_PLACE',
  replaced_key_left: true,
  host_key_file_ignored: false,
};

/** A configure the server opens on a cluster save, at the stage the test moves it to. */
const serveConfigure = () => {
  const state = { stage: 'awaiting_confirmation' };
  serve = ({ method, url }) => {
    if (method === 'PUT' && url.endsWith('/settings/backupStorage')) {
      return json({
        settings: settingsFor(fixture, { admin: true }),
        operation_id: 'op-cfg',
      });
    }
    if (method === 'POST' && url.endsWith('/clusters/c-alpha:configurePbm')) {
      return json({ operation_id: 'op-cfg' });
    }
    if (method === 'GET' && url.endsWith('/backupConfigurePlans/op-cfg')) {
      return json(CONFIGURE_PLAN);
    }
    if (method === 'POST' && url.endsWith('/operations/op-cfg:confirm')) {
      state.stage = 'running';
      return json({ operation: configureOp('running', { version: 4 }) });
    }
    if (method === 'POST' && url.endsWith('/operations/op-cfg:cancel')) {
      state.stage = 'cancelled';
      return json({ operation: configureOp('cancelled', { version: 4 }) });
    }
    if (method === 'GET' && url.endsWith('/operations/op-cfg')) {
      switch (state.stage) {
        case 'running':
          return json({
            operation: configureOp('running', { version: 4 }),
            steps: [
              runStep('pbm_verify', 'succeeded'),
              runStep('pbm_config_apply', 'running'),
            ],
          });
        case 'succeeded':
          return json({
            operation: configureOp('succeeded', { version: 6 }),
            steps: [
              runStep('pbm_verify', 'succeeded'),
              runStep('pbm_config_apply', 'succeeded'),
              runStep('refresh_backup_state', 'succeeded'),
            ],
          });
        default:
          return json({ operation: configureOp(state.stage), steps: [] });
      }
    }
    return null;
  };
  return state;
};

const OWN_S3 = {
  value: {
    type: 's3',
    s3: { region: 'us-east-1', bucket: 'own' },
    credential_source: 'host',
  },
  source: 'OM_SETTING_SOURCE_CLUSTER' as const,
};

describe('BackupSettingsDialog for an admin, with a configure', () => {
  it('opens the change for approval when a cluster save becomes a configure, then follows it to success', async () => {
    fixture = { storage: OWN_S3 };
    const configure = serveConfigure();
    renderDialog();
    await screen.findByTestId('om-backup-storage-caption');

    type('Bucket', 'moved');
    fireEvent.click(saveButton());

    expect(
      await screen.findByText('Configure PBM on alpha')
    ).toBeInTheDocument();
    const diff = await screen.findByTestId('om-pbm-configure-diff');
    expect(within(diff).getByText('Bucket')).toBeInTheDocument();
    expect(within(diff).getByText('own')).toBeInTheDocument();
    expect(within(diff).getByText('moved')).toBeInTheDocument();
    expect(screen.queryByText('Saved.')).toBeNull();
    expect(puts()[0].body).toEqual({
      cluster_id: 'c-alpha',
      storage: {
        type: 'BACKUP_STORAGE_TYPE_S3',
        s3: { region: 'us-east-1', bucket: 'moved' },
        credential_source: 'BACKUP_CREDENTIAL_SOURCE_HOST',
      },
    });

    const approve = screen.getByRole('button', { name: 'Approve and apply' });
    await waitFor(() => expect(approve).toBeEnabled());
    fireEvent.click(approve);

    expect(await screen.findByText('1 of 3 steps done.')).toBeInTheDocument();
    expect(
      calls.find((call) => call.url.endsWith('/operations/op-cfg:confirm'))
        ?.body
    ).toEqual({ version: 3 });
    expect(
      screen.getByLabelText('Applying the configuration: Running')
    ).toBeInTheDocument();

    configure.stage = 'succeeded';
    await act(() => queryClient.invalidateQueries());
    expect(
      await screen.findByText('PBM on alpha now uses this storage.')
    ).toBeInTheDocument();
    expect(screen.getByText('3 of 3 steps done.')).toBeInTheDocument();
  });

  it('sends no storage once the switch is refused, and says so', async () => {
    fixture = { storage: OWN_S3 };
    serveConfigure();
    refusal = { status: 400, message: 'switch refused', path: '/settings' };
    renderDialog();
    fireEvent.click(
      await screen.findByRole('switch', { name: 'Back up this cluster' })
    );
    type('Bucket', 'moved');
    fireEvent.click(saveButton());

    expect(await screen.findByText('switch refused')).toBeInTheDocument();
    expect(
      screen.getByText('The storage was not saved either.')
    ).toBeInTheDocument();
    await waitFor(() => expect(saveButton()).toBeEnabled());
    expect(puts().map((call) => call.url)).toEqual(['/v1/om/settings']);
    expect(screen.getByLabelText('Bucket')).toHaveValue('moved');

    refusal = null;
    fireEvent.click(saveButton());
    expect(
      await screen.findByText('Configure PBM on alpha')
    ).toBeInTheDocument();
    expect(fixture.enabled?.value).toBe(true);
  });

  it('says nothing of the storage when only the switch was refused', async () => {
    refusal = { status: 400, message: 'switch refused', path: '/settings' };
    renderDialog();
    fireEvent.click(
      await screen.findByRole('switch', { name: 'Back up this cluster' })
    );
    fireEvent.click(saveButton());
    expect(await screen.findByText(/switch refused/)).toBeInTheDocument();
    expect(screen.queryByText('The storage was not saved either.')).toBeNull();
  });

  it('opens the change for approval when a cluster storage reverts to the inherited one', async () => {
    fixture = { storage: OWN_S3 };
    serveConfigure();
    renderDialog();

    fireEvent.click(
      await screen.findByRole('button', { name: 'Revert to inherited' })
    );

    expect(
      await screen.findByTestId('om-pbm-configure-diff')
    ).toBeInTheDocument();
    expect(puts()[0].body).toEqual({
      cluster_id: 'c-alpha',
      inherit_storage: true,
    });
  });

  it('cancels the change and goes back to the settings as they stand', async () => {
    fixture = { storage: OWN_S3 };
    serveConfigure();
    renderDialog();
    await screen.findByTestId('om-backup-storage-caption');
    type('Bucket', 'moved');
    fireEvent.click(saveButton());
    await screen.findByTestId('om-pbm-configure-diff');

    fireEvent.click(screen.getByRole('button', { name: 'Cancel change' }));

    expect(
      await screen.findByText('Backup settings for alpha')
    ).toBeInTheDocument();
    expect(
      calls.find((call) => call.url.endsWith('/operations/op-cfg:cancel'))?.body
    ).toEqual({ version: 3 });
    expect(await screen.findByLabelText('Bucket')).toHaveValue('own');
  });

  it("shows the server's refusal, re-reads which configure holds the cluster, and opens it", async () => {
    fixture = { storage: OWN_S3 };
    serve = ({ method, url }) => {
      if (method === 'PUT') {
        summaryConfigure = { state: 'failed', operation_id: OPEN_CONFIGURE };
        return json(
          {
            code: 9,
            message: `cluster c-alpha is busy with pbm.configure operation ${OPEN_CONFIGURE}`,
          },
          400
        );
      }
      if (method === 'GET' && url.endsWith(`/operations/${OPEN_CONFIGURE}`)) {
        return json({
          operation: configureOp('failed', {
            id: OPEN_CONFIGURE,
            error_code: 'failed',
            error_detail:
              'the backup settings changed after this was approved; abandon this operation, then configure PBM again',
          }),
          steps: [runStep('pbm_config_apply', 'failed')],
        });
      }
      return null;
    };
    renderDialog();
    await screen.findByTestId('om-backup-storage-caption');
    expect(screen.queryByTestId('om-pbm-configure-notice')).toBeNull();

    type('Bucket', 'moved');
    fireEvent.click(saveButton());

    expect(
      await screen.findByText(
        `cluster c-alpha is busy with pbm.configure operation ${OPEN_CONFIGURE}`
      )
    ).toBeInTheDocument();
    expect(
      await screen.findByTestId('om-pbm-configure-notice')
    ).toHaveTextContent(
      "Configuring PBM with this cluster's backup settings did not finish. Resume it, or abandon it before saving another change."
    );
    expect(
      calls.filter((call) => call.url.endsWith('/clusters/pbmSummaries'))
    ).toHaveLength(2);
    fireEvent.click(screen.getByRole('button', { name: 'Show the operation' }));

    expect(await screen.findByTestId('om-pbm-failure-cause')).toHaveTextContent(
      'Cause: the backup settings changed after this was approved; abandon this operation, then configure PBM again'
    );
    expect(screen.getByRole('button', { name: 'Abandon' })).toBeInTheDocument();
    expect(
      await screen.findByRole('button', { name: 'Resume' })
    ).toBeInTheDocument();
  });

  it('tells to abandon a configure whose storage PMM cannot check, not to resume it', async () => {
    const detail =
      'no step of this configure reaches node03, so PMM cannot check that a backup agent there sees the shared storage directory; abandon this operation, then stop the backup agent there or remove that member from the replica set, and configure PBM again';
    fixture = { storage: OWN_S3 };
    renderDialog('operations', {
      state: 'failed',
      operation_id: OPEN_CONFIGURE,
      reason: 'storage_members_unchecked',
      detail,
    });

    const notice = await screen.findByTestId('om-pbm-configure-notice');
    expect(notice).toHaveTextContent(
      `Configuring PBM with this cluster's backup settings did not finish. Abandon it, then configure PBM again.${detail}`
    );
    expect(notice).not.toHaveTextContent(/Resume/);
  });

  it('offers no operation on a refusal while no configure is open', async () => {
    fixture = { storage: OWN_S3 };
    refusal = {
      status: 400,
      message: 'cluster c-alpha is busy with operation op-backup',
    };
    renderDialog('operations', { state: 'pending_apply', operation_id: '' });
    await screen.findByTestId('om-backup-storage-caption');

    type('Bucket', 'moved');
    fireEvent.click(saveButton());

    expect(
      await screen.findByText(
        'cluster c-alpha is busy with operation op-backup'
      )
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Show the operation' })
    ).toBeNull();
  });

  it('applies settings PBM does not have yet', async () => {
    fixture = { storage: OWN_S3 };
    serveConfigure();
    renderDialog('operations', { state: 'pending_apply', operation_id: '' });

    expect(
      await screen.findByTestId('om-pbm-configure-notice')
    ).toHaveTextContent(
      'PBM on this cluster does not have these settings yet.'
    );
    fireEvent.click(screen.getByRole('button', { name: 'Apply' }));

    expect(
      await screen.findByTestId('om-pbm-configure-diff')
    ).toBeInTheDocument();
    expect(
      calls.filter((call) => call.url.endsWith(':configurePbm'))
    ).toHaveLength(1);
  });

  it('starts a clean-up of replaced keys as a configure of its own', async () => {
    fixture = { storage: OWN_S3 };
    serveConfigure();
    const configures = serve;
    serve = (call) =>
      call.url.includes('/storageKeys?')
        ? json({ can_clean_up: true, members: [ROTATED_MEMBER] })
        : (configures?.(call) ?? null);
    renderDialog('operations', { state: 'applied', operation_id: '' });

    fireEvent.click(
      await screen.findByRole('button', { name: 'Clean up replaced keys' })
    );
    await screen.findByTestId('om-pbm-configure-diff');
    expect(
      calls
        .filter((call) => call.url.endsWith(':configurePbm'))
        .map((call) => call.body)
    ).toEqual([{ clean_up_storage_keys: true }]);
  });

  it.each([
    [
      'storage_key_missing',
      'Some members of this cluster do not have the storage key.',
    ],
    [
      'storage_key_not_running',
      'pbm-agent does not use the storage key on every member.',
    ],
  ])(
    'offers to configure applied settings again for %s',
    async (reason, text) => {
      fixture = { storage: OWN_S3 };
      renderDialog('operations', {
        state: 'applied',
        operation_id: '',
        reason,
        detail: 'the reason from the server',
      });

      const notice = await screen.findByTestId('om-pbm-configure-notice');
      expect(notice).toHaveTextContent(text);
      expect(notice).toHaveTextContent('the reason from the server');
      expect(screen.getByRole('button', { name: 'Configure' })).toBeEnabled();
    }
  );

  it('offers to apply the settings again while it is not known which ones PBM has', async () => {
    fixture = { storage: OWN_S3 };
    renderDialog('operations', {
      state: 'pending_apply',
      operation_id: '',
      reason: 'config_unknown',
      detail: 'an earlier change may have reached PBM',
    });

    const notice = await screen.findByTestId('om-pbm-configure-notice');
    expect(notice).toHaveTextContent(
      'PBM on this cluster may not have these settings.'
    );
    expect(screen.getByTestId('om-pbm-configure-reason')).toHaveTextContent(
      'an earlier change may have reached PBM'
    );
    expect(screen.getByRole('button', { name: 'Apply' })).toBeEnabled();
  });

  it('reopens a configure still checking from its notice', async () => {
    fixture = { storage: OWN_S3 };
    serveConfigure().stage = 'checking';
    renderDialog('operations', { state: 'checking', operation_id: 'op-cfg' });

    fireEvent.click(await screen.findByRole('button', { name: 'Show' }));

    expect(
      await screen.findByText('Checking the members…')
    ).toBeInTheDocument();
    expect(calls.some((call) => call.url.endsWith(':configurePbm'))).toBe(
      false
    );
  });

  it('names the members the check has not read', async () => {
    fixture = { storage: OWN_S3 };
    renderDialog('operations', {
      state: 'checking',
      operation_id: 'op-cfg',
      reason: 'members_unread',
      detail:
        'PMM has not read the members on node02 yet; check that their pmm-agents are connected',
    });

    const notice = await screen.findByTestId('om-pbm-configure-notice');
    expect(notice).toHaveClass('MuiAlert-standardWarning');
    expect(screen.getByTestId('om-pbm-configure-reason')).toHaveTextContent(
      'PMM has not read the members on node02 yet; check that their pmm-agents are connected'
    );
    expect(within(notice).getByRole('button', { name: 'Show' })).toBeEnabled();
  });

  it('names the hosts whose backup agents hold a running configure back', async () => {
    const detail =
      'PBM last reported that pbm-agent is not ok on node02:27017; check that mongod and pbm-agent run there or, if a host is gone for good, remove that host from the replica set';
    fixture = { storage: OWN_S3 };
    renderDialog('operations', {
      state: 'applying',
      operation_id: 'op-cfg',
      reason: 'agents_not_ok',
      detail,
    });

    const notice = await screen.findByTestId('om-pbm-configure-notice');
    expect(notice).toHaveClass('MuiAlert-standardWarning');
    expect(screen.getByTestId('om-pbm-configure-reason')).toHaveTextContent(
      detail
    );
  });

  it('says applied settings are not yet read on some members, as no failure', async () => {
    fixture = { storage: OWN_S3 };
    renderDialog('operations', {
      state: 'applied',
      operation_id: 'op-cfg',
      reason: 'members_unread',
      detail:
        'PBM was configured, but PMM could not read the members on node02; the next scan checks them',
    });

    const notice = await screen.findByTestId('om-pbm-configure-notice');
    expect(notice).toHaveClass('MuiAlert-standardInfo');
    expect(notice).toHaveTextContent(
      'PBM on this cluster has these settings, but PMM has not read them on every member yet.'
    );
    expect(screen.getByTestId('om-pbm-configure-reason')).toHaveTextContent(
      'PBM was configured, but PMM could not read the members on node02; the next scan checks them'
    );
    expect(within(notice).queryByRole('button')).toBeNull();
  });

  it('says nothing of settings applied and read on every member', async () => {
    fixture = { storage: OWN_S3 };
    renderDialog('operations', { state: 'applied', operation_id: 'op-cfg' });

    await screen.findByTestId('om-backup-storage-caption');
    expect(screen.queryByTestId('om-pbm-configure-notice')).toBeNull();
  });

  it('says a configure failed with no server text in its own words, never the bare code', async () => {
    fixture = { storage: OWN_S3 };
    renderDialog('operations', {
      state: 'failed',
      operation_id: 'op-cfg',
      reason: 'agent_sudo_limited',
      detail: '',
    });

    const notice = await screen.findByTestId('om-pbm-configure-notice');
    expect(notice).toHaveTextContent(
      "Configuring PBM with this cluster's backup settings did not finish."
    );
    expect(screen.queryByTestId('om-pbm-configure-reason')).toBeNull();
    expect(notice).not.toHaveTextContent('agent_sudo_limited');
  });

  it('says why the settings cannot be applied, and offers no Apply', async () => {
    fixture = { storage: OWN_S3 };
    renderDialog('operations', {
      state: 'cannot_apply',
      operation_id: '',
      reason: 'not_renderable',
      detail:
        'the storage path of cluster c-alpha cannot be built: {replset} holds characters a path cannot carry',
    });

    const notice = await screen.findByTestId('om-pbm-configure-notice');
    expect(notice).toHaveTextContent(
      "PMM cannot apply this cluster's backup settings to PBM."
    );
    expect(screen.getByTestId('om-pbm-configure-reason')).toHaveTextContent(
      '{replset} holds characters a path cannot carry'
    );
    expect(within(notice).queryByRole('button')).toBeNull();
  });

  it('reopens a change awaiting approval from its notice', async () => {
    fixture = { storage: OWN_S3 };
    serveConfigure();
    renderDialog('operations', {
      state: 'awaiting_approval',
      operation_id: 'op-cfg',
    });

    fireEvent.click(await screen.findByRole('button', { name: 'Review' }));

    expect(
      await screen.findByTestId('om-pbm-configure-diff')
    ).toBeInTheDocument();
    expect(calls.some((call) => call.url.endsWith(':configurePbm'))).toBe(
      false
    );
  });
});

describe('BackupSettingsDialog for a viewer or editor, with a configure', () => {
  beforeEach(asReadOnlyReader);

  it('says a change awaits approval, with nothing to approve it or configure with', async () => {
    serveConfigure();
    renderDialog('operations', {
      state: 'awaiting_approval',
      operation_id: 'op-cfg',
    });

    expect(
      await screen.findByTestId('om-pbm-configure-notice')
    ).toHaveTextContent(
      "A change to this cluster's backup settings awaits an admin's approval."
    );
    for (const name of ['Review', 'Approve and apply', 'Apply', 'Save']) {
      expect(screen.queryByRole('button', { name })).toBeNull();
    }
    expect(
      calls.some((call) => call.url.includes('backupConfigurePlans'))
    ).toBe(false);
  });

  it('shows the step grid of a configure that is applying', async () => {
    serveConfigure().stage = 'running';
    renderDialog('operations', { state: 'applying', operation_id: 'op-cfg' });

    expect(await screen.findByText('1 of 3 steps done.')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Show' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Resume' })).toBeNull();
  });
});
