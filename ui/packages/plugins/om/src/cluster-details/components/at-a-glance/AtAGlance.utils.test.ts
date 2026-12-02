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

import { describe, expect, it } from 'vitest';
import { formatMillis } from './AtAGlance.utils';

describe('formatMillis', () => {
  it('rounds to whole milliseconds, keeping a decimal below 10 ms', () => {
    expect(formatMillis(31.2)).toBe('31 ms');
    expect(formatMillis(6.14)).toBe('6.1 ms');
    expect(formatMillis(0.185)).toBe('0.2 ms');
    expect(formatMillis(undefined)).toBeUndefined();
  });
});
