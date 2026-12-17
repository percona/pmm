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

import type { ReactNode } from 'react';
import Paper from '@mui/material/Paper';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { StatusIcon, type StatusIconSeverity } from '@percona/peak-ui';
import { Unavailable } from '../../../components/Unavailable';
import type { MetricsStatus } from '../../ClusterDetails.types';
import { missingReason } from '../../ClusterDetails.utils';

export type TileStatus = Extract<StatusIconSeverity, 'success' | 'error'>;

const STATUS_LABEL: Record<TileStatus, string> = {
  success: 'OK',
  error: 'Critical',
};

export const GlanceTile = ({
  title,
  value,
  details = [],
  status,
  metricsStatus = 'ready',
}: {
  title: string;
  /** Absent when there is no reading. */
  value?: ReactNode;
  /** Falsy entries are left out. */
  details?: ReactNode[];
  status?: TileStatus;
  /** For a tile read from metrics rather than from the snapshot. */
  metricsStatus?: MetricsStatus;
}) => {
  const pending = metricsStatus === 'pending';
  return (
    <Paper
      variant="outlined"
      sx={{ p: 2, minWidth: 0 }}
      data-testid="om-glance-tile"
    >
      <Stack direction="row" justifyContent="space-between" gap={1}>
        <Typography variant="overline" color="text.secondary" lineHeight={1.4}>
          {title}
        </Typography>
        {status && !pending && value != null && (
          <StatusIcon
            size="small"
            severity={status}
            titleAccess={STATUS_LABEL[status]}
            data-testid={`om-glance-status-${status}`}
          />
        )}
      </Stack>
      <Typography variant="h5" component="p" sx={{ my: 0.5 }}>
        {pending ? (
          <Skeleton width={80} />
        ) : (
          (value ?? <Unavailable reason={missingReason(metricsStatus)} />)
        )}
      </Typography>
      {/* A failed read keeps the details of readings that loaded, not the claims about missing ones. */}
      {!pending &&
        (metricsStatus === 'ready' || value != null) &&
        details.filter(Boolean).map((detail, index) => (
          <Typography key={index} variant="body2" color="text.secondary">
            {detail}
          </Typography>
        ))}
    </Paper>
  );
};
