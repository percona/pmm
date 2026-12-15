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

import Box from '@mui/material/Box';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';

export interface SplitSegment {
  key: string;
  count: number;
  color: string;
  label: string;
}

/** A total split into parts, as a bar and its legend; empty parts are left out. */
export const SplitBar = ({ segments }: { segments: SplitSegment[] }) => {
  const shown = segments.filter((segment) => segment.count > 0);
  if (shown.length === 0) {
    return null;
  }
  return (
    <Stack gap={0.75}>
      <Stack direction="row" gap={0.375} sx={{ height: 6 }} aria-hidden>
        {shown.map((segment) => (
          <Box
            key={segment.key}
            sx={{
              flexGrow: segment.count,
              minWidth: 6,
              borderRadius: 0.5,
              bgcolor: segment.color,
            }}
          />
        ))}
      </Stack>
      <Stack direction="row" flexWrap="wrap" columnGap={1.5} rowGap={0.5}>
        {shown.map((segment) => (
          <Stack
            key={segment.key}
            direction="row"
            alignItems="center"
            gap={0.75}
          >
            <Box
              sx={{
                width: 8,
                height: 8,
                borderRadius: 0.25,
                bgcolor: segment.color,
              }}
            />
            <Typography variant="caption" color="text.secondary">
              {segment.label}
            </Typography>
          </Stack>
        ))}
      </Stack>
    </Stack>
  );
};
