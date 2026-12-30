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

import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactElement } from 'react';
import {
  ClusterStorageKeys,
  UninstallStorageKeys,
  UnmanagedStorageKeys,
} from '../src/components/StorageKeyNotices';
import { exactTime } from '../src/format';
import type {
  OmListStorageKeysResponse,
  OmStorageKeyCluster,
  OmStorageKeyNotice,
} from '../src/types';
import { asAdminWhoCannotMutate, asReadOnlyReader } from './auth';

const KEY = '3f0e5f64-5717-4562-b3fc-2c963f66afa6';
const SINCE = '2026-12-01T10:00:00Z';

const cluster = (
  overrides: Partial<OmStorageKeyCluster> = {}
): OmStorageKeyCluster => ({
  cluster_id: 'c-1',
  name: 'orders',
  managed: true,
  hosts: [{ host: 'node-a' }, { host: 'node-b' }],
  ...overrides,
});

const notice = (
  overrides: Partial<OmStorageKeyNotice> = {}
): OmStorageKeyNotice => ({
  key_ref: KEY,
  scope: 'OM_SETTING_SOURCE_CLUSTER',
  project_name: '',
  status: 'STORAGE_KEY_STATUS_DO_NOT_REVOKE',
  in_use: false,
  clusters: [cluster()],
  ...overrides,
});

let answer: OmListStorageKeysResponse;
let refused: string | null;
let calls: string[];

const fakeFetch = vi.fn(async (url: string, init?: RequestInit) => {
  calls.push(
    [init?.method ?? 'GET', url.replace(/^.*\/v1\/om/, ''), init?.body]
      .filter(Boolean)
      .join(' ')
  );
  if (init?.method === 'POST' && refused) {
    return new Response(JSON.stringify({ code: 9, message: refused }), {
      status: 400,
    });
  }
  return new Response(JSON.stringify(init?.method === 'POST' ? {} : answer), {
    status: 200,
  });
});

const show = (element: ReactElement) =>
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      {element}
    </QueryClientProvider>
  );

beforeEach(() => {
  answer = {};
  refused = null;
  calls = [];
  vi.stubGlobal('fetch', fakeFetch);
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('ClusterStorageKeys', () => {
  it('says not to revoke the old key while hosts may use it, and since when one is not known', async () => {
    answer = {
      notices: [
        notice({
          clusters: [
            cluster({
              hosts: [
                { host: 'node-a' },
                { host: 'node-b', not_known_since: SINCE },
              ],
            }),
            cluster({ cluster_id: 'c-2', name: 'billing', managed: false }),
          ],
        }),
      ],
    };
    show(<ClusterStorageKeys clusterId="c-1" />);
    const alert = await screen.findByTestId('om-storage-key-notice');
    expect(alert).toHaveTextContent(
      'Do not revoke the old key yet: it is also on hosts PMM does not manage'
    );
    expect(alert).toHaveTextContent(
      `PMM's old key is or may still be in use on node-a, node-b (not known since ${exactTime(SINCE)}) of orders.`
    );
    expect(alert).toHaveTextContent(
      'billing is not managed by PMM and still has the old key on node-a, node-b. Its backups stop when you revoke the key. Give its hosts a key of their own first.'
    );
    expect(calls).toEqual(['GET /storageKeys?cluster_id=c-1']);
  });

  it('says when the old key can be revoked and records that it is replaced', async () => {
    answer = {
      notices: [notice({ status: 'STORAGE_KEY_STATUS_REVOKE', clusters: [] })],
    };
    show(<ClusterStorageKeys clusterId="c-1" />);
    expect(
      await screen.findByText('You can now revoke the old key')
    ).toBeInTheDocument();
    answer = {};
    const claim = { name: 'I have replaced this key at the provider' };
    fireEvent.click(screen.getByRole('button', claim));
    expect(
      screen.getByText(
        'Is the key revoked at the storage provider? Once PBM is uninstalled, PMM then lets you uninstall a cluster while the key files may still be on its hosts.'
      )
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    fireEvent.click(screen.getByRole('button', claim));
    expect(calls).toEqual(['GET /storageKeys?cluster_id=c-1']);
    fireEvent.click(screen.getByRole('button', { name: /^Yes/ }));
    await waitFor(() =>
      expect(screen.queryByTestId('om-storage-key-notice')).toBeNull()
    );
    expect(calls).toContain(`POST /storageKeys/${KEY}:confirmReplaced {}`);
  });

  it('says that a key typed more than once is still in use', async () => {
    answer = { notices: [notice({ same_key_in_use: true })] };
    show(<ClusterStorageKeys clusterId="c-1" />);
    const alert = await screen.findByTestId('om-storage-key-notice');
    expect(alert).toHaveTextContent('Do not revoke the old key yet');
    expect(alert).toHaveTextContent(
      'The same key was typed in PMM more than once and is still in use. Replace it everywhere before you revoke it.'
    );
    expect(screen.queryByRole('button', { name: /secret/ })).toBeNull();
  });

  it('takes the answer that only the secret of a key was changed', async () => {
    answer = {
      notices: [notice({ same_key_in_use: true, secret_can_change: true })],
    };
    show(<ClusterStorageKeys clusterId="c-1" />);
    fireEvent.click(
      await screen.findByRole('button', {
        name: 'Only its secret was changed there',
      })
    );
    expect(
      screen.getByText(/^Did the storage provider change the secret and keep/)
    ).toBeInTheDocument();
    fireEvent.click(
      screen.getByRole('button', { name: 'Yes, the old secret is dead' })
    );
    await waitFor(() =>
      expect(calls).toContain(
        `POST /storageKeys/${KEY}:confirmReplaced {"secret_changed":true}`
      )
    );
  });

  it('warns when PMM cannot tell whether the old key can be revoked', async () => {
    answer = {
      notices: [
        notice({ status: 'STORAGE_KEY_STATUS_CANNOT_TELL', clusters: [] }),
      ],
    };
    show(<ClusterStorageKeys clusterId="c-1" />);
    const alert = await screen.findByTestId('om-storage-key-notice');
    expect(alert).toHaveClass('MuiAlert-colorWarning');
    expect(alert).toHaveTextContent(
      'PMM cannot tell whether you can revoke the old key'
    );
    expect(alert).toHaveTextContent(
      'Check that at the storage provider before you revoke it.'
    );
    expect(screen.getByRole('button', { name: /I have/ })).toBeInTheDocument();
  });

  it('shows why the answer was refused', async () => {
    answer = { notices: [notice()] };
    refused = 'PMM still uses this storage key';
    show(<ClusterStorageKeys clusterId="c-1" />);
    fireEvent.click(await screen.findByRole('button', { name: /I have/ }));
    fireEvent.click(screen.getByRole('button', { name: /^Yes/ }));
    expect(await screen.findByText(refused)).toBeInTheDocument();
  });

  it.each([
    [false, true, 'Do not revoke the old key yet'],
    [true, true, 'Do not revoke the storage key yet'],
    [true, false, 'The storage key is also on hosts PMM does not manage'],
  ])(
    'titles a key in use %s on hosts of a cluster managed %s',
    async (in_use, managed, title) => {
      answer = {
        notices: [notice({ in_use, clusters: [cluster({ managed })] })],
      };
      show(<ClusterStorageKeys clusterId="c-1" />);
      expect(await screen.findByText(title)).toBeInTheDocument();
    }
  );

  it('reads the keys again on request after an error', async () => {
    fakeFetch.mockResolvedValueOnce(
      new Response(JSON.stringify({ code: 13, message: 'no answer' }), {
        status: 500,
      })
    );
    answer = { keys_in_pbm_config: true };
    show(<ClusterStorageKeys clusterId="c-1" />);
    expect(await screen.findByText('no answer')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(
      await screen.findByTestId('om-keys-in-pbm-config')
    ).toBeInTheDocument();
  });

  it('keeps an answered key as information, never as removed', async () => {
    answer = {
      notices: [notice({ answered_by: 'operator', answered_at: SINCE })],
    };
    show(<ClusterStorageKeys clusterId="c-1" />);
    const alert = await screen.findByTestId('om-storage-key-notice');
    expect(alert).toHaveTextContent('Marked as replaced');
    expect(alert).toHaveTextContent('may still be on the hosts');
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('shows the key on each member and offers a clean-up', async () => {
    answer = {
      members: [
        {
          member_id: 'm-1',
          host: 'node-a',
          state: 'MEMBER_STORAGE_KEY_STATE_IN_PLACE',
          replaced_key_left: true,
          host_key_file_ignored: true,
        },
      ],
      can_clean_up: true,
    };
    const onCleanUp = vi.fn();
    const { rerender } = show(
      <ClusterStorageKeys clusterId="c-1" onCleanUp={onCleanUp} />
    );
    expect(
      await screen.findByTestId('om-member-storage-keys')
    ).toHaveTextContent(
      'node-a has the storage key; a replaced key is left there.'
    );
    expect(screen.getByTestId('om-host-key-file-ignored')).toHaveTextContent(
      "There is also a /etc/pbm-agent/storage.env on node-a. PMM's key is used, and AWS keys in that file are ignored."
    );
    fireEvent.click(screen.getByRole('button', { name: /Clean up/ }));
    expect(onCleanUp).toHaveBeenCalledOnce();
    rerender(
      <QueryClientProvider client={new QueryClient()}>
        <ClusterStorageKeys clusterId="c-1" />
      </QueryClientProvider>
    );
    await screen.findByTestId('om-member-storage-keys');
    expect(screen.queryByRole('button', { name: /Clean up/ })).toBeNull();
  });

  it("tells an admin that PBM's configuration holds a key and offers to apply the settings again", async () => {
    answer = { keys_in_pbm_config: true };
    const onConfigure = vi.fn();
    const { unmount } = show(
      <ClusterStorageKeys clusterId="c-1" onConfigure={onConfigure} />
    );
    expect(
      await screen.findByTestId('om-keys-in-pbm-config')
    ).toHaveTextContent('holds a storage key');
    expect(screen.queryByTestId('om-host-key-file-ignored')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Configure' }));
    expect(onConfigure).toHaveBeenCalledOnce();
    unmount();
    show(<ClusterStorageKeys clusterId="c-1" />);
    await screen.findByTestId('om-keys-in-pbm-config');
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('offers no answer to an admin who cannot mutate and reads nothing for a viewer', async () => {
    answer = { notices: [notice()] };
    asAdminWhoCannotMutate();
    const { unmount } = show(<ClusterStorageKeys clusterId="c-1" />);
    await screen.findByTestId('om-storage-key-notice');
    expect(screen.queryByRole('button')).toBeNull();
    unmount();
    calls = [];
    asReadOnlyReader();
    show(<ClusterStorageKeys clusterId="c-1" />);
    expect(calls).toEqual([]);
  });
});

describe('UnmanagedStorageKeys', () => {
  it('asks what became of the keys that no host has any more', async () => {
    const gone = notice({ status: 'STORAGE_KEY_STATUS_REVOKE', clusters: [] });
    answer = {
      notices: [
        gone,
        notice({ key_ref: 'second', same_key_in_use: true }),
        notice({ key_ref: 'third', clusters: [cluster({ managed: false })] }),
      ],
    };
    const { unmount } = show(<UnmanagedStorageKeys />);
    const banner = await screen.findByRole('alert');
    expect(banner).toHaveTextContent(
      '1 backup storage key PMM placed may still be on hosts it does not manage. PMM no longer has 2 backup storage keys of clusters it does not manage. See whether to revoke them.'
    );
    expect(banner).toHaveClass('MuiAlert-colorWarning');
    unmount();
    answer = { notices: [gone] };
    show(<UnmanagedStorageKeys />);
    expect(await screen.findByRole('alert')).toHaveClass('MuiAlert-colorInfo');
  });

  it('asks only for keys on hosts of clusters PMM does not manage and lists them on request', async () => {
    const kept = cluster({
      managed: false,
      kept_by: 'operator',
      kept_at: SINCE,
    });
    answer = {
      notices: [
        notice({
          key_ref: 'answered',
          clusters: [kept],
          answered_by: 'operator',
        }),
        notice({
          scope: 'OM_SETTING_SOURCE_PROJECT',
          project_name: 'shop',
          status: 'STORAGE_KEY_STATUS_KEPT',
          in_use: true,
          clusters: [kept],
        }),
      ],
    };
    show(<UnmanagedStorageKeys />);
    expect(
      await screen.findByText(/^1 backup storage key PMM\s+placed may still/)
    ).toBeInTheDocument();
    expect(calls).toEqual(['GET /storageKeys?only_unmanaged=true']);
    fireEvent.click(screen.getByRole('button', { name: 'Show' }));
    const alert = screen.getByTestId('om-storage-key-notice');
    expect(alert).toHaveTextContent('stays on released hosts by choice');
    expect(alert).toHaveTextContent(
      `The key was kept on node-a, node-b when orders was released by operator on ${exactTime(SINCE)}.`
    );
    expect(alert).toHaveTextContent('typed for the project "shop"');
    expect(screen.queryByRole('button', { name: /I have/ })).toBeNull();
  });
});

describe('UninstallStorageKeys', () => {
  it('names the hosts of the cluster only', async () => {
    answer = {
      notices: [
        notice({
          clusters: [
            cluster({ managed: false }),
            cluster({ cluster_id: 'c-2', hosts: [{ host: 'node-z' }] }),
          ],
        }),
      ],
    };
    show(<UninstallStorageKeys clusterId="c-1" />);
    const alert = await screen.findByTestId('om-uninstall-storage-keys');
    expect(alert).toHaveTextContent('node-a, node-b');
    expect(alert).not.toHaveTextContent('node-z');
  });
});
