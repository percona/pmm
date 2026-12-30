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

import { Alert, createTheme, ThemeProvider } from '@mui/material';
import { getThemeOptions } from '@percona/peak-ui';
import { render, screen } from '@testing-library/react';
import { expect, it } from 'vitest';
import { CommandField } from '../src/components/CommandField';

it('has the color of the text around it in a dark alert', () => {
  render(
    <ThemeProvider theme={createTheme(getThemeOptions('pmm')('dark'))}>
      <Alert severity="warning">
        Do it without PMM:
        <CommandField command="db.adminCommand({})" />
      </Alert>
    </ThemeProvider>
  );
  const { color } = getComputedStyle(screen.getByText('Do it without PMM:'));
  expect(color).toMatch(/^rgb/);
  expect(getComputedStyle(screen.getByRole('textbox')).color).toBe(color);
  expect(getComputedStyle(screen.getByRole('button')).color).toBe(color);
});
