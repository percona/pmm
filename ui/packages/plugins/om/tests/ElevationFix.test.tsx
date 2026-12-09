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
import {
  ElevationFix,
  needsElevationFix,
  safeAgentUser,
  sudoersCommand,
} from '../src/components/ElevationFix';

describe('needsElevationFix', () => {
  it('flags only the elevations that cannot manage a mongod', () => {
    expect(needsElevationFix('AGENT_ELEVATION_NONE')).toBe(true);
    expect(needsElevationFix('AGENT_ELEVATION_SUDO_LIMITED')).toBe(true);
    expect(needsElevationFix('AGENT_ELEVATION_NO_NEW_PRIVILEGES')).toBe(true);
    expect(needsElevationFix('AGENT_ELEVATION_ROOT')).toBe(false);
    expect(needsElevationFix('AGENT_ELEVATION_SUDO_ALL')).toBe(false);
    expect(needsElevationFix('AGENT_ELEVATION_UNSPECIFIED')).toBe(false);
    expect(needsElevationFix(null)).toBe(false);
    expect(needsElevationFix(undefined)).toBe(false);
  });
});

describe('ElevationFix', () => {
  it('names the agent user and shows the sudoers drop-in for it', () => {
    render(
      <ElevationFix host="node00" user="pmm" elevation="AGENT_ELEVATION_NONE" />
    );

    expect(
      screen.getByText(/Run this on node00 as an administrator/)
    ).toBeInTheDocument();
    expect(screen.getByRole('textbox')).toHaveValue(sudoersCommand('pmm'));
    expect(screen.queryByText(/NoNewPrivileges/)).toBeNull();
  });

  it('falls back to pmm-agent when the scan measured no user', () => {
    render(<ElevationFix host="node00" elevation="AGENT_ELEVATION_NONE" />);

    expect(screen.getByRole('textbox')).toHaveValue(
      sudoersCommand('pmm-agent')
    );
  });

  it('adds the NoNewPrivileges note when that is the block', () => {
    render(
      <ElevationFix
        host="node00"
        user="svc"
        elevation="AGENT_ELEVATION_NO_NEW_PRIVILEGES"
      />
    );

    expect(screen.getByText(/NoNewPrivileges/)).toBeInTheDocument();
  });

  it('never pastes an unsafe measured username into the root command', () => {
    render(
      <ElevationFix
        host="node00"
        user={'evil\nEOF\nrm -rf /'}
        elevation="AGENT_ELEVATION_NONE"
      />
    );

    const value = (screen.getByRole('textbox') as HTMLTextAreaElement).value;
    expect(value).toBe(sudoersCommand('pmm-agent'));
    expect(value).not.toContain('rm -rf');
  });
});

describe('safeAgentUser', () => {
  it('passes a plain username through', () => {
    expect(safeAgentUser('mongod')).toBe('mongod');
    expect(safeAgentUser('pmm-agent')).toBe('pmm-agent');
    expect(safeAgentUser('_svc$')).toBe('_svc$');
  });

  it('refuses a value that could break out of the sudoers heredoc', () => {
    expect(safeAgentUser('user\nEOF')).toBe('pmm-agent');
    expect(safeAgentUser('pmm ALL=(ALL) NOPASSWD: ALL')).toBe('pmm-agent');
    expect(safeAgentUser('-leading')).toBe('pmm-agent');
    expect(safeAgentUser(null)).toBe('pmm-agent');
    expect(safeAgentUser(undefined)).toBe('pmm-agent');
  });
});
