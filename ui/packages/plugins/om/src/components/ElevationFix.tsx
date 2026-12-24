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
 */

import {
  Box,
  IconButton,
  InputAdornment,
  TextField,
  Typography,
} from '@mui/material';
import CheckIcon from '@mui/icons-material/Check';
import ContentCopyIcon from '@mui/icons-material/ContentCopy';
import { useCopyToClipboard } from '@pmm-extensions/framework';
import type {
  OmAgentElevation,
  OmInventoryHost,
  OmInventoryService,
} from '../types';

/** The measured elevations that cannot manage a mongod, so install and import block on them until fixed. */
export const ELEVATION_CANNOT_MANAGE: OmAgentElevation[] = [
  'AGENT_ELEVATION_SUDO_LIMITED',
  'AGENT_ELEVATION_NO_NEW_PRIVILEGES',
  'AGENT_ELEVATION_NONE',
];

/** The op error codes an elevation gate fails an operation with; each blames a member's pmm-agent. */
export const ELEVATION_ERROR_CODES = [
  'agent_cannot_elevate',
  'agent_sudo_limited',
  'agent_no_new_privileges',
];

/** Whether a measured elevation blocks automation, so the remediation below applies. */
export const needsElevationFix = (
  elevation?: OmAgentElevation | null
): boolean => elevation != null && ELEVATION_CANNOT_MANAGE.includes(elevation);

/** Whether a cluster service only votes, so a host that runs only it carries no agent to fix. */
const isArbiterService = (service: OmInventoryService): boolean =>
  (service.role ?? '').toUpperCase() === 'ARBITER';

/** The hosts of a cluster's data members whose pmm-agent cannot elevate, never the PMM Server node or an arbiter's. */
export const clusterBlockedHosts = (
  hosts: OmInventoryHost[] | undefined,
  clusterId: string
): OmInventoryHost[] =>
  (hosts ?? []).filter(
    (host) =>
      !host.is_pmm_server_node &&
      needsElevationFix(host.agent_elevation) &&
      host.services.some(
        (service) =>
          service.om_cluster_id === clusterId && !isArbiterService(service)
      )
  );

/** The one-line statement of an elevation block, for a chip tooltip or a wizard heading. */
export const ELEVATION_REASON =
  "This node's pmm-agent cannot gain the root access Operations needs to install and manage MongoDB.";

/** A username safe to place verbatim in the root sudoers command below; anything else is not pasted raw. */
const AGENT_USER = /^[a-zA-Z_][a-zA-Z0-9_-]*\$?$/;

/** The agent's measured username when it is a safe sudoers token, else the pmm-agent default. */
export const safeAgentUser = (user?: string | null): string =>
  user && user.length <= 32 && AGENT_USER.test(user) ? user : 'pmm-agent';

/** The root-run drop-in that grants a host's pmm-agent the sudo access Operations needs. */
export const sudoersCommand = (user: string) =>
  `sudo install -o root -g root -m 0440 /dev/stdin /etc/sudoers.d/pmm-agent <<'EOF'\n${safeAgentUser(user)} ALL=(root) NOPASSWD: ALL\nEOF\nsudo visudo -cf /etc/sudoers.d/pmm-agent`;

/** One host's remediation: who its pmm-agent runs as and the sudoers drop-in to run on it. */
export const ElevationFix = ({
  host,
  user,
  elevation,
}: {
  host: string;
  user?: string | null;
  elevation?: OmAgentElevation | null;
}) => {
  const clipboard = useCopyToClipboard();
  const agentUser = safeAgentUser(user);
  const command = sudoersCommand(agentUser);
  const label = clipboard.copied ? 'Copied' : 'Copy command';
  return (
    <Box sx={{ border: 1, borderColor: 'divider', borderRadius: 1, p: 1.5 }}>
      <Typography variant="subtitle2">{host}</Typography>
      <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
        Its pmm-agent runs as <strong>{agentUser}</strong> and cannot become
        root. Run this on {host} as an administrator:
      </Typography>
      <TextField
        value={command}
        multiline
        fullWidth
        size="small"
        slotProps={{
          htmlInput: {
            readOnly: true,
            sx: { fontFamily: 'monospace', fontSize: '0.8rem' },
          },
          input: {
            endAdornment: (
              <InputAdornment position="end">
                <IconButton
                  edge="end"
                  size="small"
                  aria-label={label}
                  title={label}
                  onClick={() => void clipboard.copy(command)}
                >
                  {clipboard.copied ? (
                    <CheckIcon color="success" />
                  ) : (
                    <ContentCopyIcon />
                  )}
                </IconButton>
              </InputAdornment>
            ),
          },
        }}
      />
      {elevation === 'AGENT_ELEVATION_NO_NEW_PRIVILEGES' && (
        <Typography
          variant="caption"
          color="text.secondary"
          sx={{ display: 'block', mt: 1 }}
        >
          This agent also runs under NoNewPrivileges; clear it in the pmm-agent
          systemd unit so sudo can take effect.
        </Typography>
      )}
    </Box>
  );
};
