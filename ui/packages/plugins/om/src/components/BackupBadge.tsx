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

import { Chip, Stack, Tooltip } from '@mui/material';
import {
  PBM_STATE_COLOR,
  PBM_STATE_LABEL,
  pbmConfigureChip,
} from '../constants';
import { pbmConfigureReason } from '../pbmHooks';
import type { OmPbmState, OmPbmSummary } from '../types';

const knownState = (state: OmPbmState): OmPbmState =>
  state in PBM_STATE_LABEL ? state : 'unknown';

/**
 * A managed cluster's backup state as a chip, with how far its backup settings are applied and a
 * Stale marker when the last read has aged out; a monitored cluster, which has no summary, shows nothing.
 */
export const BackupBadge = ({ summary }: { summary?: OmPbmSummary }) => {
  if (!summary) {
    return null;
  }
  const state = knownState(summary.state);
  const configure = summary.configure
    ? pbmConfigureChip(summary.configure)
    : undefined;
  // Settings PBM does not have yet make "Configured" untrue.
  const unapplied =
    state === 'read' && summary.configure?.state === 'pending_apply';
  const chip = (
    <Chip
      size="small"
      variant="outlined"
      label={PBM_STATE_LABEL[state]}
      color={PBM_STATE_COLOR[state]}
      data-testid="om-pbm-state"
    />
  );
  return (
    <Stack
      direction="row"
      alignItems="center"
      gap={0.75}
      sx={{ flexWrap: 'wrap', minWidth: 0 }}
    >
      {unapplied ? null : summary.reason && state === 'unreadable' ? (
        <Tooltip title={summary.reason}>{chip}</Tooltip>
      ) : (
        chip
      )}
      {configure ? (
        <Tooltip
          title={pbmConfigureReason(summary.configure) || configure.title}
        >
          <Chip
            size="small"
            variant="outlined"
            color={configure.color}
            label={configure.label}
            data-testid="om-pbm-configure"
          />
        </Tooltip>
      ) : null}
      {summary.stale ? (
        <Chip
          size="small"
          variant="outlined"
          color="warning"
          label="Stale"
          data-testid="om-pbm-stale"
        />
      ) : null}
    </Stack>
  );
};
