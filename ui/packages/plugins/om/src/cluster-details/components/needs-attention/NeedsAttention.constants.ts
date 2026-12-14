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

import { AttentionSeverity } from '../../ClusterDetails.types';

/** How many of each a reader sees here; the rest are a link away. */
export const SHOWN = 3;

export const ALERT_ICON: Record<
  AttentionSeverity,
  'error' | 'warning' | 'info'
> = {
  critical: 'error',
  warning: 'warning',
  info: 'info',
};

export const ALERTS_PAGE = '/alerting/status';
export const ADVISORS_PAGE = '/advisors/insights';
