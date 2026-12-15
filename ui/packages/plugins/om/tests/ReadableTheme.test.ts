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

import { createTheme } from '@mui/material/styles';
import { describe, expect, it } from 'vitest';
import { pmmThemeOptions } from '@percona/peak-ui';
import { readableTheme } from '../src/components/ReadableTheme';

describe('readableTheme', () => {
  it('darkens light-mode secondary text to 80% of the primary ink', () => {
    const light = createTheme(pmmThemeOptions('light'));

    expect(readableTheme(light).palette.text.secondary).toBe(
      'rgba(40, 39, 39, 0.8)'
    );
  });

  it('leaves the dark theme as it is', () => {
    const dark = createTheme(pmmThemeOptions('dark'));

    expect(readableTheme(dark)).toBe(dark);
  });
});
