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

import { useLayoutEffect, useRef, useState } from 'react';
import Box from '@mui/material/Box';
import { useTheme } from '@mui/material/styles';
import { type Connector, glanceConnectors } from './AtAGlance.utils';

const measure = (root: HTMLElement): Connector[] => {
  const rack = root
    .querySelector('[data-diagram="rack"]')
    ?.getBoundingClientRect();
  if (!rack?.width) {
    return [];
  }
  const rects = (selector: string) =>
    [...root.querySelectorAll(selector)].map((el) =>
      el.getBoundingClientRect()
    );
  return glanceConnectors(
    root.getBoundingClientRect(),
    rack,
    rects('[data-diagram="row"]'),
    rects('[data-glance-side="left"] > *'),
    rects('[data-glance-side="right"] > *')
  );
};

const samePaths = (a: Connector[], b: Connector[]) =>
  a.length === b.length && a.every((c, i) => c.d === b[i].d);

/** Dashed lines from the `data-glance-side` tile columns to the drawing's servers, under the drawing. */
export const GlanceConnectors = () => {
  const theme = useTheme();
  const svg = useRef<SVGSVGElement>(null);
  const [connectors, setConnectors] = useState<Connector[]>([]);

  useLayoutEffect(() => {
    const root = svg.current?.parentElement;
    if (!root) {
      return undefined;
    }
    const update = () => {
      const next = measure(root);
      setConnectors((prev) => (samePaths(prev, next) ? prev : next));
    };
    update();
    if (typeof ResizeObserver === 'undefined') {
      return undefined;
    }
    const observer = new ResizeObserver(update);
    observer.observe(root);
    root
      .querySelectorAll('[data-glance-side]')
      .forEach((column) => observer.observe(column));
    return () => observer.disconnect();
  }, []);

  return (
    <Box
      component="svg"
      ref={svg}
      aria-hidden
      sx={{
        position: 'absolute',
        inset: 0,
        width: '100%',
        height: '100%',
        overflow: 'visible',
        pointerEvents: 'none',
      }}
    >
      {connectors.map(({ d, from, to }, i) => (
        <g key={i}>
          <path
            d={d}
            fill="none"
            stroke={theme.palette.text.disabled}
            strokeWidth={1.5}
            strokeDasharray="4 4"
          />
          <circle
            cx={from[0]}
            cy={from[1]}
            r={3.5}
            fill={theme.palette.text.secondary}
          />
          <circle
            cx={to[0]}
            cy={to[1]}
            r={3.5}
            fill={theme.palette.text.secondary}
          />
        </g>
      ))}
    </Box>
  );
};
