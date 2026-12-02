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

import { formatCompactDuration } from '../../../format';

export const formatLag = (seconds: number | null) =>
  formatCompactDuration(seconds ?? 0) || '0s';

/** `24 ms`, with a decimal below 10 ms so a fast read doesn't round to `0 ms`. */
export const formatMillis = (ms: number | undefined) =>
  ms === undefined
    ? undefined
    : `${ms < 10 ? Number(ms.toFixed(1)) : Math.round(ms)} ms`;
