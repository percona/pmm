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

import { formatCompactNumber } from '../../../format';
import type { ClusterWorkload } from '../../ClusterDetails.types';

export const ifRead = <T>(value: T | undefined, format: (value: T) => string) =>
  value === undefined ? undefined : format(value);

export const examinedPerReturned = ({
  examinedPerSecond: examined,
  returnedPerSecond: returned,
}: ClusterWorkload) => {
  if (examined === undefined || returned === undefined) {
    return undefined;
  }
  return returned > 0 ? `${formatCompactNumber(examined / returned)} : 1` : '–';
};
