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

type Rect = Pick<DOMRect, 'left' | 'right' | 'top' | 'bottom' | 'width'>;

export interface Connector {
  d: string;
  from: [number, number];
  to: [number, number];
}

/** How far inside a server its connector ends, as a share of the server's width. */
const ROW_ANCHOR_INSET = 12 / 150;

const middle = (rect: Rect) => (rect.top + rect.bottom) / 2;

/**
 * Dashed elbows from each tile's inner edge to the server in its row, the left column
 * to the servers' left ends and the right column to their right ends; relative to `origin`.
 */
export const glanceConnectors = (
  origin: Rect,
  rack: Rect,
  rows: Rect[],
  left: Rect[],
  right: Rect[]
): Connector[] => {
  const connect = (
    tile: Rect,
    row: Rect,
    fromX: number,
    toX: number,
    rackX: number
  ): Connector => {
    const from: [number, number] = [
      fromX - origin.left,
      middle(tile) - origin.top,
    ];
    const to: [number, number] = [toX - origin.left, middle(row) - origin.top];
    const elbowX = (fromX + rackX) / 2 - origin.left;
    return {
      d: `M${from[0]} ${from[1]} H${elbowX} V${to[1]} H${to[0]}`,
      from,
      to,
    };
  };
  const inset = (row: Rect) => row.width * ROW_ANCHOR_INSET;
  return [
    ...left
      .slice(0, rows.length)
      .map((tile, i) =>
        connect(
          tile,
          rows[i],
          tile.right,
          rows[i].left + inset(rows[i]),
          rack.left
        )
      ),
    ...right
      .slice(0, rows.length)
      .map((tile, i) =>
        connect(
          tile,
          rows[i],
          tile.left,
          rows[i].right - inset(rows[i]),
          rack.right
        )
      ),
  ];
};
