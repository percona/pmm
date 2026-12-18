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

import { Link as RouterLink } from 'react-router-dom';
import Link from '@mui/material/Link';
import { QueryStatsIcon } from '@percona/peak-ui';
import type { OmClusterRow } from '../../../types';
import { qanPath } from '../../ClusterDetails.utils';

/** Opens Query Analytics on the cluster's members. */
export const QanLink = ({
  cluster,
  label,
}: {
  cluster: OmClusterRow;
  label: string;
}) => (
  <Link
    component={RouterLink}
    to={qanPath(cluster)}
    underline="hover"
    variant="body2"
    sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.5 }}
  >
    {label}
    <QueryStatsIcon fontSize="small" />
  </Link>
);
