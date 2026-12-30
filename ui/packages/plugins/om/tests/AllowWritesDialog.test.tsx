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
import { QueryClientProvider } from '@tanstack/react-query';
import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AllowWritesDialog } from '../src/components/AllowWritesDialog';
import { MarkRepairedDialog } from '../src/components/MarkRepairedDialog';
import type { OmOperation } from '../src/types';
import {
  CLUSTER,
  anOperation,
  newClient,
  renderWithClient,
  resetServer,
  server,
} from './backupServer';

beforeEach(resetServer);
afterEach(() => vi.unstubAllGlobals());

const TRIGGER = `POST /clusters/${CLUSTER}:allowWrites`;
const press = (name: string) =>
  fireEvent.click(screen.getByRole('button', { name }));

const lift = (overrides: Partial<OmOperation> = {}) =>
  anOperation({
    id: 'lift',
    kind: 'cluster.allow_writes',
    status: 'awaiting_confirmation',
    version: 2,
    ...overrides,
  });

const open = (operation = lift(), answer = {}) => {
  server.onWrite = (write) => {
    if (write.endsWith(':allowWrites')) {
      server.operations = [operation];
    }
    return { operation_id: 'lift', restore_may_be_writing: false, ...answer };
  };
  const onClose = vi.fn();
  render(
    <StrictMode>
      <QueryClientProvider client={newClient()}>
        <AllowWritesDialog
          clusterId={CLUSTER}
          clusterName="orders"
          onClose={onClose}
        />
      </QueryClientProvider>
    </StrictMode>
  );
  return onClose;
};

describe('AllowWritesDialog', () => {
  it('asks once, and lifts the block once an admin confirms', async () => {
    open();
    expect(
      await screen.findByText(/This does not repair the data/)
    ).toBeVisible();
    expect(screen.queryByText(/may still be writing/)).toBeNull();
    expect(server.writes).toEqual([TRIGGER]);
    press('Allow writes');
    await waitFor(() =>
      expect(server.writes).toEqual([TRIGGER, 'POST /operations/lift:confirm'])
    );
    expect(server.bodies.at(-1)).toEqual({ version: 2 });
  });

  it('warns while the restore may still be writing', async () => {
    open(lift(), { restore_may_be_writing: true });
    expect(
      await screen.findByText(/may still be writing.*Restart pbm-agent/)
    ).toBeVisible();
  });

  it('cancels when it is closed unconfirmed', async () => {
    const onClose = open();
    await screen.findByRole('button', { name: 'Allow writes' });
    press('Close');
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    await waitFor(() =>
      expect(server.writes).toEqual([TRIGGER, 'POST /operations/lift:cancel'])
    );
  });

  it('cancels also when it is closed before the answer', async () => {
    const onClose = open();
    const answers = server.onWrite;
    let release = () => {};
    server.onWrite = async (write, body) => {
      if (write === TRIGGER) {
        await new Promise<void>((resolve) => {
          release = resolve;
        });
      }
      return answers(write, body);
    };
    await waitFor(() => expect(server.writes).toEqual([TRIGGER]));
    expect(screen.queryByRole('button', { name: 'Allow writes' })).toBeNull();
    press('Close');
    expect(onClose).not.toHaveBeenCalled();
    release();
    await waitFor(() =>
      expect(server.writes).toEqual([TRIGGER, 'POST /operations/lift:cancel'])
    );
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it.each([['running'], ['succeeded']] as const)(
    'cancels nothing when it is closed while %s',
    async (status) => {
      const onClose = open(lift({ status }));
      await waitFor(() => expect(server.reads).toContain('/operations/lift'));
      press('Close');
      await waitFor(() => expect(onClose).toHaveBeenCalled());
      expect(server.writes).toEqual([TRIGGER]);
    }
  );

  it("shows the server's text when it fails, and tries again", async () => {
    open(
      lift({ status: 'abandoned', error_detail: 'run db.adminCommand(...)' })
    );
    expect(
      await screen.findByTestId('om-allow-writes-failed')
    ).toHaveTextContent('run db.adminCommand(...)');
    press('Try again');
    await waitFor(() => expect(server.writes).toEqual([TRIGGER, TRIGGER]));
  });

  it('can confirm the next lift after one that failed', async () => {
    open();
    await screen.findByRole('button', { name: 'Allow writes' });
    let lifts = 1;
    server.onWrite = (write) => {
      if (write.endsWith(':confirm')) {
        server.operations = [lift({ status: 'abandoned', version: 4 })];
        return {};
      }
      lifts += 1;
      server.operations = [lift({ id: `lift-${lifts}` })];
      return { operation_id: `lift-${lifts}`, restore_may_be_writing: false };
    };
    press('Allow writes');
    await screen.findByTestId('om-allow-writes-failed');
    press('Try again');
    const again = await screen.findByRole('button', { name: 'Allow writes' });
    await waitFor(() => expect(again).toBeEnabled());
    press('Close');
    await waitFor(() =>
      expect(server.writes.at(-1)).toBe('POST /operations/lift-2:cancel')
    );
  });

  it('leaves a lift that somebody else asked for, unless told to cancel it', async () => {
    server.operations = [lift()];
    const onClose = open();
    expect(
      await screen.findByText(/Closing this leaves it waiting/)
    ).toBeVisible();
    press('Close');
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(server.writes).toEqual([TRIGGER]);
  });

  it('does not guess who asked when it cannot read the open operations', async () => {
    server.failing['/operations'] = 'no answer';
    const onClose = open();
    expect(
      await screen.findByText(/does not know who asked/)
    ).toHaveTextContent('Closing this leaves it waiting for a confirmation.');
    expect(screen.queryByText(/Somebody already asked/)).toBeNull();
    expect(screen.getByRole('button', { name: 'Cancel it' })).toBeEnabled();
    press('Close');
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(server.writes).toEqual([TRIGGER]);
  });

  it('cancels a lift that somebody else asked for on request', async () => {
    server.operations = [lift()];
    const onClose = open();
    fireEvent.click(await screen.findByRole('button', { name: 'Cancel it' }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(server.writes).toEqual([TRIGGER, 'POST /operations/lift:cancel']);
  });

  it('says so when it cannot cancel, and tries again', async () => {
    server.failing['/operations/lift'] = 'no answer';
    const onClose = open();
    await screen.findByText('no answer');
    press('Close');
    expect(await screen.findByText(/may still wait/)).toBeVisible();
    expect(onClose).not.toHaveBeenCalled();
    delete server.failing['/operations/lift'];
    press('Try again');
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    expect(server.writes).toEqual([TRIGGER, 'POST /operations/lift:cancel']);
  });

  it('can always be left', async () => {
    server.failing['/operations/lift'] = 'no answer';
    const onClose = open();
    await screen.findByText('no answer');
    press('Close');
    fireEvent.click(
      await screen.findByRole('button', { name: 'Close anyway' })
    );
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('cancels one that is still being checked without waiting for it', async () => {
    const onClose = open(lift({ status: 'checking' }));
    await waitFor(() => expect(server.reads).toContain('/operations/lift'));
    press('Close');
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    expect(server.writes).toEqual([TRIGGER, 'POST /operations/lift:cancel']);
  });

  it('says why it was refused', async () => {
    server.failing[`/clusters/${CLUSTER}:allowWrites`] = 'a backup runs';
    const onClose = open();
    expect(await screen.findByText('a backup runs')).toBeVisible();
    press('Close');
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(server.writes).toEqual([TRIGGER]);
  });
});

describe('MarkRepairedDialog', () => {
  const PHRASE = 'REPAIRED orders 1a2b3c4d';
  const mark = (writesBlocked = false, mayStillRun = false) => {
    const onAllowWrites = vi.fn();
    renderWithClient(
      <MarkRepairedDialog
        clusterId={CLUSTER}
        clusterName="orders"
        phrase={PHRASE}
        writesBlocked={writesBlocked}
        mayStillRun={mayStillRun}
        onAllowWrites={onAllowWrites}
        onClose={vi.fn()}
      />
    );
    return onAllowWrites;
  };
  const type = (value: string) =>
    fireEvent.change(screen.getByRole('textbox'), { target: { value } });

  it('needs the phrase', async () => {
    mark();
    const submit = screen.getByRole('button', { name: 'Mark as repaired' });
    expect(submit).toBeDisabled();
    type(`${PHRASE} `);
    expect(submit).toBeDisabled();
    type(PHRASE);
    fireEvent.click(submit);
    expect(await screen.findByText(/is marked as repaired/)).toBeVisible();
    expect(server.writes).toEqual([`POST /clusters/${CLUSTER}:markRepaired`]);
    expect(server.bodies).toEqual([{ confirm_phrase: PHRASE }]);
    expect(screen.queryByRole('button', { name: 'Allow writes' })).toBeNull();
  });

  it.each([
    [false, /^If a restore was abandoned while it could still run, first/],
    [true, /^A restore was abandoned while it could still run\. First/],
  ])(
    'says to restart the agents before the mark, known to be needed %s',
    (mayStillRun, text) => {
      mark(false, mayStillRun);
      const restart = screen.getByTestId('om-repair-restart-agents');
      expect(restart).toHaveTextContent(text);
      expect(restart).toHaveTextContent(
        /restart pbm-agent on every member that holds data\.$/
      );
      expect(restart.matches('[role="alert"]')).toBe(mayStillRun);
    }
  );

  it('goes on to allow writes while they are blocked', async () => {
    const onAllowWrites = mark(true);
    type(PHRASE);
    press('Mark as repaired');
    expect(
      await screen.findByText(
        /write block is still on: applications cannot write/
      )
    ).toBeVisible();
    press('Allow writes');
    expect(onAllowWrites).toHaveBeenCalled();
  });

  it('shows a refusal and keeps the phrase', async () => {
    server.failing[`/clusters/${CLUSTER}:markRepaired`] = 'a restore is open';
    mark();
    type(PHRASE);
    press('Mark as repaired');
    expect(await screen.findByText('a restore is open')).toBeVisible();
    expect(screen.getByRole('textbox')).toHaveValue(PHRASE);
  });
});
