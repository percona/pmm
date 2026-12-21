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
import { Alert, Stack, Tooltip, Typography } from '@mui/material';
import WarningAmberIcon from '@mui/icons-material/WarningAmber';
import { clusterBlockedHosts, ElevationFix } from './ElevationFix';
import { useOmInventoryHosts } from '../inventoryHooks';
import type {
  OmOperation,
  OmPbmConnectionForm,
  OmPbmMemberHost,
} from '../types';

/** The op error code an install fails its check with when a member already runs a backup agent PMM did not install. */
export const PBM_AGENT_PRESENT = 'pbm_agent_present';

/** Where the agent's password is kept on a host whose systemd cannot encrypt it. */
const AT_REST_DETAIL: Record<OmPbmConnectionForm, string> = {
  encrypted: '',
  load_credential: 'it is kept in a file only root can read',
  group_file: 'it is kept in a file root and the mongod group can read',
};

const AtRestLines = ({ members }: { members: OmPbmMemberHost[] }) => (
  <>
    {members.map((member) => (
      <Typography key={member.member_id} variant="body2">
        <strong>{member.host}</strong>: the PBM password cannot be encrypted at
        rest on this host;{' '}
        {AT_REST_DETAIL[member.connection_form ?? 'encrypted'] ||
          'it is kept in a protected file'}
        .
      </Typography>
    ))}
  </>
);

/** Names each member whose systemd is too old to encrypt the backup agent's password, and where the password is kept instead. */
export const PbmAtRestWarning = ({ members }: { members: OmPbmMemberHost[] }) =>
  members.length ? (
    <Alert severity="warning" data-testid="om-pbm-at-rest-warning">
      <AtRestLines members={members} />
    </Alert>
  ) : null;

/** The at-rest warning as an icon for a table cell, its detail in the tooltip. */
export const PbmAtRestIcon = ({ members }: { members: OmPbmMemberHost[] }) =>
  members.length ? (
    <Tooltip title={<AtRestLines members={members} />}>
      <WarningAmberIcon
        color="warning"
        fontSize="small"
        aria-label="The PBM password cannot be encrypted at rest on some hosts"
        data-testid="om-pbm-at-rest-icon"
      />
    </Tooltip>
  ) : null;

/** Why a failed backup-agent operation failed, naming the member its failed step ran on. */
export const PbmFailureCause = ({ operation }: { operation: OmOperation }) =>
  operation.error_detail ? (
    <Typography
      variant="body2"
      sx={{ mt: 1 }}
      data-testid="om-pbm-failure-cause"
    >
      {operation.error_member_host ? (
        <>
          Failed on <strong>{operation.error_member_host}</strong>:{' '}
        </>
      ) : (
        'Cause: '
      )}
      {operation.error_detail}
    </Typography>
  ) : null;

/** Why a backup-agent operation's check blocked on elevation, with each blocked member's sudoers fix. */
export const PbmElevationBlocked = ({ clusterId }: { clusterId: string }) => {
  const hosts = useOmInventoryHosts();
  const blockedHosts = clusterBlockedHosts(hosts.data, clusterId);
  return (
    <Stack spacing={1.5}>
      <Alert severity="warning">
        PMM installs and removes Percona Backup for MongoDB as root through each
        member&apos;s pmm-agent, and{' '}
        {blockedHosts.length > 0
          ? 'the agents below cannot become root. Grant them the sudo access shown, then re-check.'
          : 'one of them cannot become root. Open the member on the Nodes page to see what it needs, grant it, then re-check.'}
      </Alert>
      {blockedHosts.map((host) => (
        <ElevationFix
          key={host.node_id}
          host={host.name}
          user={host.agent_user}
          elevation={host.agent_elevation}
        />
      ))}
    </Stack>
  );
};
