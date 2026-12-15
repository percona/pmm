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
import { glanceConnectors } from './AtAGlance.utils';

const rect = (left: number, top: number, width: number, height: number) => ({
  left,
  top,
  width,
  right: left + width,
  bottom: top + height,
});

describe('glanceConnectors', () => {
  const origin = rect(100, 50, 900, 400);
  const rack = rect(450, 80, 166, 234);
  const rows = [rect(458, 96, 150, 58), rect(458, 168, 150, 58)];

  it('joins each tile to the server in its row, at the side it faces', () => {
    const [left, right] = glanceConnectors(
      origin,
      rack,
      rows,
      [rect(100, 50, 300, 100)],
      [rect(660, 150, 300, 100)]
    );

    expect(left).toEqual({
      d: 'M300 50 H325 V75 H370',
      from: [300, 50],
      to: [370, 75],
    });
    expect(right).toEqual({
      d: 'M560 150 H538 V75 H496',
      from: [560, 150],
      to: [496, 75],
    });
  });

  it('leaves out tiles below the last server', () => {
    const tiles = [0, 1, 2].map((i) => rect(100, 50 + i * 120, 300, 100));
    expect(glanceConnectors(origin, rack, rows, tiles, [])).toHaveLength(2);
  });
});
