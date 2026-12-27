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

import { onlineManager } from '@tanstack/react-query';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BackupPoliciesPage } from '../src/BackupPoliciesPage';
import { formatAbsoluteTime } from '@pmm-extensions/framework';
import { exactTime } from '../src/format';
import { asReadOnlyReader } from './auth';
import { aPolicy, renderWithClient, resetServer, server } from './backupServer';

beforeEach(() => {
  resetServer();
  server.answers['/backupPolicies'] = { policies: [aPolicy()] };
});
afterEach(() => {
  onlineManager.setOnline(true);
  vi.unstubAllGlobals();
});

const POLICY = '/backupPolicies/policy-1';
const PREVIEW = `POST ${POLICY}:previewUpdate`;

/** Confirms a deletion once its button takes a click. */
const confirmDeletion = async (name: string) => {
  const confirm = await screen.findByRole('button', { name });
  await waitFor(() => expect(confirm).toBeEnabled());
  fireEvent.click(confirm);
};

const open = async () => {
  renderWithClient(
    <MemoryRouter>
      <BackupPoliciesPage />
    </MemoryRouter>
  );
  await screen.findByText('nightly');
};
const button = (name: string) => screen.getByRole('button', { name });
const click = (name: string) => fireEvent.click(button(name));
const fill = (label: string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });

describe('BackupPoliciesPage', () => {
  it('lists each policy with its rules and clusters', async () => {
    await open();
    expect(
      screen.getByText(
        /Every day at 02:00 \(Europe\/Warsaw\), keeps the last 7 backups/
      )
    ).toBeVisible();
    expect(screen.getByRole('cell', { name: 'orders' })).toBeVisible();
  });

  it('offers a reader no change', async () => {
    asReadOnlyReader();
    await open();
    expect(screen.queryByRole('button', { name: 'New policy' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Edit nightly' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Delete nightly' })).toBeNull();
  });

  it('creates a policy', async () => {
    await open();
    click('New policy');
    click('Save');
    expect(screen.getByText('Enter a name.')).toBeVisible();
    expect(server.writes).toEqual([]);

    fill('Policy name', ' weekly ');
    fill('Number of backups', '4');
    click('Save');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(server.writes).toEqual(['POST /backupPolicies']);
    expect(server.bodies[0]).toMatchObject({
      name: 'weekly',
      rules: [{ rule_id: '', name: 'daily', keep_last: 4 }],
    });
  });

  it('saves a change that deletes nothing at once, with its version', async () => {
    server.onWrite = (write) =>
      write === PREVIEW ? { total_backups: 0, digest: 'none' } : {};
    await open();
    click('Edit nightly');
    fill('Description', 'At night');
    click('Save');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(server.writes).toEqual([PREVIEW, `PUT ${POLICY}`]);
    const [preview, update] = server.bodies as [
      { update: object },
      Record<string, unknown>,
    ];
    expect(update).toMatchObject({
      version: '3',
      confirmed_digest: '',
      description: 'At night',
      rules: [{ rule_id: 'rule-1', keep_last: 7 }],
    });
    const { confirmed_digest: _digest, ...previewed } = update;
    expect(preview.update).toEqual(previewed);
  });

  it('names the backups a change deletes and sends what was confirmed', async () => {
    server.onWrite = (write) =>
      write === PREVIEW
        ? {
            total_backups: 5,
            digest: 'abc',
            clusters: [
              {
                cluster_id: 'c1',
                cluster_name: 'orders',
                backups: 4,
                backups_now: 3,
                oldest_at: '2026-12-01T02:00:00Z',
                newest_at: '2026-12-20T02:00:00Z',
              },
              {
                cluster_id: 'c2',
                cluster_name: 'users',
                backups: 1,
                backups_now: 0,
              },
            ],
          }
        : {};
    await open();
    click('Edit nightly');
    fill('Number of backups', '2');
    const save = button('Save');
    fireEvent.click(save);
    fireEvent.click(save);
    const notice = await screen.findByTestId('om-policy-deletions');
    expect(notice).toHaveTextContent(
      'PMM deletes 5 backups from the storage: 3 now, 2 after the next good backup. The newest good backup of a rule always stays.'
    );
    expect(notice).toHaveTextContent(
      `orders: 4 backups (3 now, 1 after the next good backup) from ${formatAbsoluteTime('2026-12-01T02:00:00Z')} to ${exactTime('2026-12-20T02:00:00Z')}`
    );
    expect(notice).toHaveTextContent(
      'users: 1 backup (after the next good backup)'
    );
    fireEvent.click(save);
    expect(server.writes).not.toContain(`PUT ${POLICY}`);

    await waitFor(() => expect(button('Keep them')).toBeEnabled());
    click('Keep them');
    await waitFor(() =>
      expect(screen.queryByTestId('om-policy-deletions')).toBeNull()
    );
    expect(server.writes).not.toContain(`PUT ${POLICY}`);
    fill('Number of backups', '3');
    click('Save');
    await confirmDeletion('Save and allow deletion of 5 backups');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(server.writes.at(-1)).toBe(`PUT ${POLICY}`);
    expect(server.bodies.at(-1)).toMatchObject({
      confirmed_digest: 'abc',
      rules: [{ keep_last: 3 }],
    });
  });

  it('asks again after PMM refused what was confirmed', async () => {
    server.onWrite = () => ({ total_backups: 5, digest: 'abc', clusters: [] });
    server.failing[POLICY] = 'this change deletes 6 backups';
    await open();
    click('Edit nightly');
    click('Save');
    await confirmDeletion('Save and allow deletion of 5 backups');
    expect(
      await screen.findByText('this change deletes 6 backups')
    ).toBeVisible();
    await waitFor(() =>
      expect(screen.queryByTestId('om-policy-deletions')).toBeNull()
    );
    expect(button('Save')).toBeEnabled();
  });

  it('says that nothing was saved when PMM did not answer the check', async () => {
    server.failing[PREVIEW.slice('POST '.length)] = 'gateway timeout';
    server.unanswered = [PREVIEW.slice('POST '.length)];
    await open();
    click('Edit nightly');
    click('Save');
    expect(
      await screen.findByText(
        'PMM did not answer, so nothing was saved. Try again.'
      )
    ).toBeVisible();
    expect(server.writes).toEqual([PREVIEW]);
  });

  it('says that the policy must be opened again after someone changed it', async () => {
    server.failing[`${POLICY}:previewUpdate`] = 'the backup policy changed';
    server.aborted = [`${POLICY}:previewUpdate`];
    await open();
    click('Edit nightly');
    click('Save');
    expect(
      await screen.findByText(
        'Someone changed the policy after you opened it, so your changes are not saved. Close this dialog, open the policy again and repeat them.'
      )
    ).toBeVisible();
  });

  it('sends a write at once, never later when the network is back', async () => {
    server.onWrite = () => ({ total_backups: 0, digest: 'none' });
    await open();
    onlineManager.setOnline(false);
    click('Edit nightly');
    click('Save');
    await waitFor(() =>
      expect(server.writes).toEqual([PREVIEW, `PUT ${POLICY}`])
    );
  });

  it('keeps what was entered on Esc, and closes an untouched form', async () => {
    await open();
    click('Edit nightly');
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    click('Edit nightly');
    fill('Description', 'At night');
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });
    expect(screen.getByLabelText('Description')).toHaveValue('At night');
    click('Cancel');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  it('adds and removes rules, but keeps one', async () => {
    await open();
    click('Edit nightly');
    expect(screen.queryByRole('button', { name: 'Remove rule' })).toBeNull();
    click('Add rule');
    fireEvent.click(
      within(screen.getByTestId('om-policy-rule-1')).getByRole('button', {
        name: 'Remove rule',
      })
    );
    expect(screen.queryByTestId('om-policy-rule-2')).toBeNull();
    expect(screen.getByLabelText('Rule name')).toHaveValue('');
  });

  it('does not delete a policy that a managed cluster uses', async () => {
    await open();
    click('Delete nightly');
    expect(screen.getByText(/use the policy: orders\./)).toBeVisible();
    expect(button('Delete policy')).toBeDisabled();
  });

  it('shows why PMM refuses to delete a policy without managed clusters', async () => {
    server.answers['/backupPolicies'] = {
      policies: [aPolicy({ clusters: [] })],
    };
    server.failing[POLICY] = 'the policy is used by 1 cluster';
    await open();
    click('Delete nightly');
    expect(
      screen.getByText(/a cluster that PMM does not manage names it/)
    ).toBeVisible();
    click('Delete policy');
    expect(
      await screen.findByText('the policy is used by 1 cluster')
    ).toBeVisible();
    delete server.failing[POLICY];
    click('Delete policy');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(server.writes.at(-1)).toBe(`DELETE ${POLICY}`);
  });
});
