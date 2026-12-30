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

import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { BackupBadge } from '../src/components/BackupBadge';
import type { OmPbmState, OmPbmSummary } from '../src/types';

const summary = (over: Partial<OmPbmSummary> = {}): OmPbmSummary => ({
  cluster_id: 'c1',
  state: 'read',
  reason: '',
  storage_type: 's3',
  backup_count: 0,
  stale: false,
  ...over,
});

describe('BackupBadge', () => {
  it('renders nothing for a monitored cluster with no summary', () => {
    const { container } = render(<BackupBadge summary={undefined} />);
    expect(container).toBeEmptyDOMElement();
  });

  it.each([
    ['read', 'Configured'],
    ['not_configured', 'Not configured'],
    ['unreadable', 'Unreadable'],
    ['not_installed', 'No agent'],
    ['unknown', 'Unknown'],
  ] as const)('labels %s state as "%s"', (state, label) => {
    render(<BackupBadge summary={summary({ state: state as OmPbmState })} />);
    expect(screen.getByTestId('om-pbm-state')).toHaveTextContent(label);
  });

  it('reads an unknown state as Unknown rather than a raw value', () => {
    render(
      <BackupBadge summary={summary({ state: 'frobnicated' as OmPbmState })} />
    );
    expect(screen.getByTestId('om-pbm-state')).toHaveTextContent('Unknown');
  });

  it.each([
    ['checking', 'Checking', 'MuiChip-colorDefault'],
    ['awaiting_approval', 'Awaiting approval', 'MuiChip-colorDefault'],
    ['applying', 'Applying', 'MuiChip-colorInfo'],
    ['failed', 'Configure failed', 'MuiChip-colorError'],
    ['cannot_apply', 'Cannot apply', 'MuiChip-colorError'],
  ] as const)('adds a "%s" configure state as "%s"', (state, label, color) => {
    render(
      <BackupBadge
        summary={summary({ configure: { state, operation_id: 'op-1' } })}
      />
    );
    const chip = screen.getByTestId('om-pbm-configure');
    expect(chip).toHaveTextContent(label);
    expect(chip).toHaveClass(color);
    expect(screen.getByTestId('om-pbm-state')).toHaveTextContent('Configured');
  });

  it('says that the settings are not applied instead of "Configured"', () => {
    render(
      <BackupBadge
        summary={summary({
          configure: { state: 'pending_apply', operation_id: '' },
        })}
      />
    );
    const chip = screen.getByTestId('om-pbm-configure');
    expect(chip).toHaveTextContent('Settings not applied');
    expect(chip).toHaveClass('MuiChip-colorWarning');
    expect(screen.queryByTestId('om-pbm-state')).toBeNull();
  });

  it.each([
    ['pbm_key_file_too_open', 'Check failed', 'MuiChip-colorError'],
    ['pbm_agent_missing', 'Check failed', 'MuiChip-colorError'],
    ['agent_sudo_limited', 'Check failed', 'MuiChip-colorError'],
    ['agents_not_ready', 'Check failed', 'MuiChip-colorError'],
    ['agent_not_running', 'Check failed', 'MuiChip-colorError'],
    ['agent_context_unsupported', 'Check failed', 'MuiChip-colorError'],
    ['storage_dir_missing', 'Check failed', 'MuiChip-colorError'],
    ['storage_dir_not_writable', 'Check failed', 'MuiChip-colorError'],
    ['storage_marker_exists', 'Check failed', 'MuiChip-colorError'],
    ['storage_not_shared', 'Check failed', 'MuiChip-colorError'],
    ['storage_not_readable', 'Check failed', 'MuiChip-colorError'],
    ['storage_owner_mismatch', 'Check failed', 'MuiChip-colorError'],
    ['storage_check_timed_out', 'Check failed', 'MuiChip-colorError'],
    ['storage_check_failed', 'Check failed', 'MuiChip-colorError'],
    ['storage_check_mixed', 'Check failed', 'MuiChip-colorError'],
    ['storage_agent_unmatched', 'Check failed', 'MuiChip-colorError'],
    ['storage_members_unchecked', 'Cannot check storage', 'MuiChip-colorError'],
    [
      'storage_directory_not_sealed',
      'Cannot check storage',
      'MuiChip-colorError',
    ],
    ['pbm_busy', 'Apply failed', 'MuiChip-colorError'],
    ['config_refused', 'Apply failed', 'MuiChip-colorError'],
    ['settings_changed', 'Apply failed', 'MuiChip-colorError'],
    ['storage_unreachable', 'Storage error', 'MuiChip-colorError'],
    ['state_not_refreshed', 'Not verified', 'MuiChip-colorWarning'],
    ['agents_not_ok', 'Not verified', 'MuiChip-colorWarning'],
    ['resync_not_finished', 'Not verified', 'MuiChip-colorWarning'],
    ['resync_refused', 'Not verified', 'MuiChip-colorWarning'],
    ['resync_unknown', 'Not verified', 'MuiChip-colorWarning'],
    ['config_not_applied', 'Config differs', 'MuiChip-colorError'],
    ['target_unavailable', 'Configure failed', 'MuiChip-colorError'],
    ['operation_timed_out', 'Configure failed', 'MuiChip-colorError'],
    ['blocked', 'Configure failed', 'MuiChip-colorError'],
    ['from_a_newer_server', 'Configure failed', 'MuiChip-colorError'],
    ['toString', 'Configure failed', 'MuiChip-colorError'],
  ] as const)(
    'names a configure failed for %s as "%s"',
    (reason, label, color) => {
      render(
        <BackupBadge
          summary={summary({
            configure: { state: 'failed', operation_id: 'op-1', reason },
          })}
        />
      );
      const chip = screen.getByTestId('om-pbm-configure');
      expect(chip).toHaveTextContent(label);
      expect(chip).toHaveClass(color);
    }
  );

  it('gives why a configure failed on hover, as the server words it', async () => {
    const detail =
      'PBM could not initialize the storage (the bucket may be missing or not writable); fix the storage, then resume';
    render(
      <BackupBadge
        summary={summary({
          configure: {
            state: 'failed',
            operation_id: 'op-1',
            reason: 'storage_unreachable',
            detail,
          },
        })}
      />
    );
    fireEvent.mouseOver(screen.getByTestId('om-pbm-configure'));
    expect(await screen.findByText(detail)).toBeInTheDocument();
  });

  it("gives a failed shared-directory check the server's text on hover, and the check chip's words without it", async () => {
    const detail =
      "on node02, pbm-agent's user does not find the storage directory (it is missing, is not a directory, or a parent directory bars that user); create or mount it there, then resume; on node03, pbm-agent is not running as its service sets (the unit is not active and running, its main process is not /usr/bin/pbm-agent or could not be read, or that process runs with other users, groups, umask or capabilities than the unit and the account database give, as after a change without a restart), so the storage directory could not be checked; starting or restarting pbm-agent on that member may fix it, then resume";
    const { rerender } = render(
      <BackupBadge
        summary={summary({
          configure: {
            state: 'failed',
            operation_id: 'op-1',
            reason: 'storage_check_mixed',
            detail,
          },
        })}
      />
    );
    const chip = screen.getByTestId('om-pbm-configure');
    expect(chip).toHaveTextContent('Check failed');
    expect(chip).not.toHaveTextContent('Apply failed');
    fireEvent.mouseOver(chip);
    expect(await screen.findByText(detail)).toBeInTheDocument();
    fireEvent.mouseOut(chip);

    rerender(
      <BackupBadge
        summary={summary({
          configure: {
            state: 'failed',
            operation_id: 'op-1',
            reason: 'storage_not_shared',
            detail: '',
          },
        })}
      />
    );
    fireEvent.mouseOver(screen.getByTestId('om-pbm-configure'));
    expect(
      await screen.findByText(
        'A check before the apply failed: fix it, then resume or abandon it from the Backup actions.'
      )
    ).toBeInTheDocument();
    expect(screen.queryByText(/storage_not_shared/)).toBeNull();
  });

  it("tells to abandon a configure whose storage PMM cannot check, in the server's text and without it", async () => {
    const detail =
      'no step of this configure reaches node03, so PMM cannot check that a backup agent there sees the shared storage directory; abandon this operation, then stop the backup agent there or remove that member from the replica set, and configure PBM again';
    const { rerender } = render(
      <BackupBadge
        summary={summary({
          configure: {
            state: 'failed',
            operation_id: 'op-1',
            reason: 'storage_members_unchecked',
            detail,
          },
        })}
      />
    );
    const chip = screen.getByTestId('om-pbm-configure');
    expect(chip).toHaveTextContent('Cannot check storage');
    fireEvent.mouseOver(chip);
    expect(await screen.findByText(detail)).toBeInTheDocument();
    fireEvent.mouseOut(chip);

    rerender(
      <BackupBadge
        summary={summary({
          configure: {
            state: 'failed',
            operation_id: 'op-1',
            reason: 'storage_directory_not_sealed',
            detail: '',
          },
        })}
      />
    );
    fireEvent.mouseOver(screen.getByTestId('om-pbm-configure'));
    expect(
      await screen.findByText(
        'PMM cannot check the shared storage directory for this configure: abandon it from the Backup actions, then configure PBM again.'
      )
    ).toBeInTheDocument();
    expect(screen.queryByText(/resume/i)).toBeNull();
  });

  it('marks a check that has not read every member, naming them on hover', async () => {
    const detail =
      'PMM has not read the members on rocky-node02 yet; check that their pmm-agents are connected';
    render(
      <BackupBadge
        summary={summary({
          configure: {
            state: 'checking',
            operation_id: 'op-1',
            reason: 'members_unread',
            detail,
          },
        })}
      />
    );
    const chip = screen.getByTestId('om-pbm-configure');
    expect(chip).toHaveTextContent('Checking');
    expect(chip).toHaveClass('MuiChip-colorWarning');
    fireEvent.mouseOver(chip);
    expect(await screen.findByText(detail)).toBeInTheDocument();
  });

  it.each([
    ['storage_key_missing', 'Storage key missing'],
    ['storage_key_not_running', 'Storage key not used'],
  ])('warns of %s beside applied settings', (reason, label) => {
    render(
      <BackupBadge
        summary={summary({
          configure: { state: 'applied', operation_id: '', reason },
        })}
      />
    );
    expect(screen.getByTestId('om-pbm-configure')).toHaveTextContent(label);
  });

  it('shows applied settings some members have not been read with as not yet read, not as a failure', async () => {
    const detail =
      'PBM was configured, but PMM could not read the members on rocky-node02; the next scan checks them';
    render(
      <BackupBadge
        summary={summary({
          configure: {
            state: 'applied',
            operation_id: 'op-1',
            reason: 'members_unread',
            detail,
          },
        })}
      />
    );
    const chip = screen.getByTestId('om-pbm-configure');
    expect(chip).toHaveTextContent('Not yet read');
    expect(chip).toHaveClass('MuiChip-colorInfo');
    expect(screen.getByTestId('om-pbm-state')).toHaveTextContent('Configured');
    fireEvent.mouseOver(chip);
    expect(await screen.findByText(detail)).toBeInTheDocument();
  });

  it("gives a failure with no server text the chip's own words on hover, never the bare code", async () => {
    render(
      <BackupBadge
        summary={summary({
          configure: {
            state: 'failed',
            operation_id: 'op-1',
            reason: 'agent_sudo_limited',
            detail: '',
          },
        })}
      />
    );
    const chip = screen.getByTestId('om-pbm-configure');
    expect(chip).toHaveTextContent('Check failed');
    fireEvent.mouseOver(chip);
    expect(
      await screen.findByText(
        'A check before the apply failed: fix it, then resume or abandon it from the Backup actions.'
      )
    ).toBeInTheDocument();
    expect(screen.queryByText(/agent_sudo_limited/)).toBeNull();
  });

  it('gives the reason the settings cannot be applied on hover', async () => {
    render(
      <BackupBadge
        summary={summary({
          configure: {
            state: 'cannot_apply',
            operation_id: '',
            reason: 'typed_keys_closed',
            detail: 'typed storage keys are not available yet',
          },
        })}
      />
    );
    fireEvent.mouseOver(screen.getByTestId('om-pbm-configure'));
    expect(
      await screen.findByText('typed storage keys are not available yet')
    ).toBeInTheDocument();
  });

  it.each(['applied', 'none', 'from_a_newer_server'])(
    'adds no chip for the %s configure state, nor without one',
    (state) => {
      render(
        <BackupBadge
          summary={summary({ configure: { state, operation_id: '' } })}
        />
      );
      expect(screen.queryByTestId('om-pbm-configure')).toBeNull();
      render(<BackupBadge summary={summary({ configure: null })} />);
      expect(screen.queryByTestId('om-pbm-configure')).toBeNull();
    }
  );

  it('marks a stale read', () => {
    render(<BackupBadge summary={summary({ stale: true })} />);
    expect(screen.getByTestId('om-pbm-stale')).toHaveTextContent('Stale');
    expect(screen.getByTestId('om-pbm-stale').parentElement).toHaveStyle({
      flexWrap: 'wrap',
    });
  });

  it('shows no stale marker on a fresh read', () => {
    render(<BackupBadge summary={summary({ stale: false })} />);
    expect(screen.queryByTestId('om-pbm-stale')).toBeNull();
  });
});
