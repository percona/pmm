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

import { fireEvent, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BackupRisksDialog } from '../src/components/BackupRisksDialog';
import { asReadOnlyReader } from './auth';
import { aBackup, renderWithClient, resetServer, server } from './backupServer';

beforeEach(resetServer);
afterEach(() => vi.unstubAllGlobals());

const PATH = '/backupRisks/b-1';
const open = () =>
  renderWithClient(<BackupRisksDialog backup={aBackup()} onClose={vi.fn()} />);

const LACKS = {
  names: [
    { namespaces_at_risk_known: true, namespaces_at_risk: ['shop.a'] },
    /may lack data of these collections/,
    'shop.a',
  ],
  none: [
    { namespaces_at_risk_known: true, namespaces_at_risk: [] },
    /No collection was renamed/,
    null,
  ],
  unknown: [
    { namespaces_at_risk_known: false, namespaces_at_risk: [] },
    /could not tell whether the backup lacks data/,
    null,
  ],
} as const;
const STOPS = {
  names: [
    { restore_may_stop_known: true, restore_may_stop: ['shop.b'] },
    /can stop the restore after the current data is deleted. Choose another/,
    'shop.b',
  ],
  none: [
    { restore_may_stop_known: true, restore_may_stop: [] },
    /found no collection that can stop/,
    null,
  ],
  unknown: [
    { restore_may_stop_known: false, restore_may_stop: [] },
    /could not tell whether a renamed or dropped collection/,
    null,
  ],
} as const;

type Known = keyof typeof LACKS;
const ALL: Known[] = ['names', 'none', 'unknown'];

describe('BackupRisksDialog', () => {
  it.each(ALL.flatMap((lack) => ALL.map((stop) => [lack, stop] as const)))(
    'shows each list on its own: %s and %s',
    async (lack, stop) => {
      server.answers[PATH] = { ...LACKS[lack][0], ...STOPS[stop][0] };
      open();
      for (const [testId, state, [, text, name]] of [
        ['om-risk-may-lack', lack, LACKS[lack]],
        ['om-risk-may-stop', stop, STOPS[stop]],
      ] as const) {
        const block = await screen.findByTestId(testId);
        expect(block).toHaveTextContent(text);
        expect(within(block).queryAllByRole('listitem')).toHaveLength(
          name ? 1 : 0
        );
        if (name) {
          expect(within(block).getByText(name)).toBeVisible();
        }
        // Not known is as much a warning as a name is.
        expect(block.getAttribute('role') === 'alert').toBe(state !== 'none');
      }
    }
  );

  it('says so when the lists cannot be read, and reads them again', async () => {
    server.failing[PATH] = 'no answer';
    open();
    expect(await screen.findByText('no answer')).toBeVisible();
    expect(screen.queryByTestId('om-risk-may-lack')).toBeNull();
    server.failing = {};
    server.answers[PATH] = { ...LACKS.names[0], ...STOPS.none[0] };
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('shop.a')).toBeVisible();
  });

  it('asks nothing for a reader who is no admin', () => {
    asReadOnlyReader();
    open();
    expect(server.reads).toEqual([]);
  });
});
