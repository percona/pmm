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
import { Alert, Button, Stack, Tooltip, Typography } from '@mui/material';
import WarningAmberIcon from '@mui/icons-material/WarningAmber';
import { DbText } from './DbText';
import { clusterBlockedHosts, ElevationFix } from './ElevationFix';
import {
  ownValue,
  PBM_REASON_CONFIG_UNKNOWN,
  PBM_REASON_AGENTS_NOT_OK,
  PBM_REASON_MEMBERS_UNREAD,
  pbmConfigureAbandonOnly,
} from '../constants';
import { useOmInventoryHosts } from '../inventoryHooks';
import { openConfigureOf, pbmConfigureReason } from '../pbmHooks';
import type {
  OmOperation,
  OmPbmConfigureState,
  OmPbmConfigureStateName,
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
      <DbText value={operation.error_detail} />
    </Typography>
  ) : null;

/** Why a backup-agent operation's check blocked on elevation, with each blocked member's sudoers fix. */
export const PbmElevationBlocked = ({
  clusterId,
  doing = 'installs and removes',
}: {
  clusterId: string;
  /** What PMM does to PBM as root, e.g. "configures". */
  doing?: string;
}) => {
  const hosts = useOmInventoryHosts();
  const blockedHosts = clusterBlockedHosts(hosts.data, clusterId);
  return (
    <Stack spacing={1.5}>
      <Alert severity="warning">
        PMM {doing} Percona Backup for MongoDB as root through each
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

/** What a cluster's settings dialog says of its configure state, what an admin who can act is told, and what its control opens. */
interface ConfigureNotice {
  severity: 'info' | 'warning';
  text: string;
  hint: string;
  action: string;
  opens: 'operation' | 'new' | null;
}

const CONFIGURE_NOTICE: Partial<
  Record<OmPbmConfigureStateName, ConfigureNotice>
> = {
  checking: {
    severity: 'info',
    text: "PMM is checking the members before a change to this cluster's backup settings can be approved.",
    hint: 'Approve or cancel it before saving another change.',
    action: 'Show',
    opens: 'operation',
  },
  awaiting_approval: {
    severity: 'info',
    text: "A change to this cluster's backup settings awaits an admin's approval.",
    hint: 'Approve or cancel it before saving another change.',
    action: 'Review',
    opens: 'operation',
  },
  applying: {
    severity: 'info',
    text: "PBM is taking this cluster's backup settings.",
    hint: 'Save another change once it ends.',
    action: 'Show',
    opens: 'operation',
  },
  failed: {
    severity: 'warning',
    text: "Configuring PBM with this cluster's backup settings did not finish.",
    hint: 'Resume it, or abandon it before saving another change.',
    action: 'Show',
    opens: 'operation',
  },
  pending_apply: {
    severity: 'warning',
    text: 'PBM on this cluster does not have these settings yet.',
    hint: '',
    action: 'Apply',
    opens: 'new',
  },
  cannot_apply: {
    severity: 'warning',
    text: "PMM cannot apply this cluster's backup settings to PBM.",
    hint: '',
    action: '',
    opens: null,
  },
};

const applyAgain = (text: string): ConfigureNotice => ({
  severity: 'warning',
  text,
  hint: '',
  action: 'Configure',
  opens: 'new',
});

/** What an applied configure state's reason says of the storage keys. */
const APPLIED_KEY_NOTICE: Partial<Record<string, ConfigureNotice>> = {
  storage_key_missing: applyAgain(
    'Some members of this cluster do not have the storage key.'
  ),
  storage_key_not_running: applyAgain(
    'pbm-agent does not use the storage key on every member.'
  ),
};

/** The notice for a configure state: applied says so only while PMM has not read every member since, or a key is not in place. */
const configureNotice = (
  configure: OmPbmConfigureState
): ConfigureNotice | undefined => {
  const unread = configure.reason === PBM_REASON_MEMBERS_UNREAD;
  if (configure.state === 'applied') {
    return unread
      ? {
          severity: 'info',
          text: 'PBM on this cluster has these settings, but PMM has not read them on every member yet.',
          hint: '',
          action: '',
          opens: null,
        }
      : ownValue(APPLIED_KEY_NOTICE, configure.reason ?? '');
  }
  const notice = ownValue(CONFIGURE_NOTICE, configure.state);
  if (
    notice &&
    configure.state === 'pending_apply' &&
    configure.reason === PBM_REASON_CONFIG_UNKNOWN
  ) {
    return {
      ...notice,
      text: 'PBM on this cluster may not have these settings.',
    };
  }
  if (
    notice &&
    configure.state === 'failed' &&
    pbmConfigureAbandonOnly(configure.reason)
  ) {
    return { ...notice, hint: 'Abandon it, then configure PBM again.' };
  }
  const waits =
    (configure.state === 'checking' && unread) ||
    (configure.state === 'applying' &&
      configure.reason === PBM_REASON_AGENTS_NOT_OK);
  return notice && waits ? { ...notice, severity: 'warning' } : notice;
};

/** How far a cluster's backup settings are applied, with the control that opens its configure when it has one. */
export const PbmConfigureNotice = ({
  configure,
  onAct,
}: {
  configure: OmPbmConfigureState | null | undefined;
  /** Opens a configure: the open one by its id, or a new one for null. */
  onAct?: (operationId: string | null) => void;
}) => {
  const notice = configure ? configureNotice(configure) : undefined;
  if (!configure || !notice) {
    return null;
  }
  const act = notice.opens && onAct;
  const reason = pbmConfigureReason(configure);
  return (
    <Alert
      severity={notice.severity}
      data-testid="om-pbm-configure-notice"
      action={
        act ? (
          <Button
            color="inherit"
            size="small"
            onClick={() =>
              act(
                notice.opens === 'operation' ? openConfigureOf(configure) : null
              )
            }
          >
            {notice.action}
          </Button>
        ) : undefined
      }
    >
      {notice.text}
      {act && notice.hint ? ` ${notice.hint}` : ''}
      {reason && (
        <Typography
          variant="body2"
          sx={{ mt: 0.5 }}
          data-testid="om-pbm-configure-reason"
        >
          {reason}
        </Typography>
      )}
    </Alert>
  );
};
