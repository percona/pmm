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

import { render, screen } from '@testing-library/react';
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
  it('reads a monitored cluster with no summary as Unknown', () => {
    render(<BackupBadge summary={undefined} />);
    expect(screen.getByTestId('om-pbm-state')).toHaveTextContent('Unknown');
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

  it('marks a stale read', () => {
    render(<BackupBadge summary={summary({ stale: true })} />);
    expect(screen.getByTestId('om-pbm-stale')).toHaveTextContent('Stale');
  });

  it('shows no stale marker on a fresh read', () => {
    render(<BackupBadge summary={summary({ stale: false })} />);
    expect(screen.queryByTestId('om-pbm-stale')).toBeNull();
  });
});
