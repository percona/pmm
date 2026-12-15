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

import type { ReactNode } from 'react';
import Stack from '@mui/material/Stack';
import type { SxProps, Theme } from '@mui/material/styles';
import Typography from '@mui/material/Typography';

/** A section's title with a short note beside it, such as its time window. */
export const SectionHeader = ({
  title,
  caption,
  titleId,
  sx = { mb: 2 },
}: {
  title: ReactNode;
  caption?: ReactNode;
  /** Makes the title a focus target for links that jump to the section. */
  titleId?: string;
  /** Replaces the default bottom margin, as in a row beside other controls. */
  sx?: SxProps<Theme>;
}) => (
  <Stack
    direction="row"
    alignItems="baseline"
    columnGap={1.5}
    flexWrap="wrap"
    sx={sx}
  >
    <Typography
      variant="h6"
      component="h2"
      id={titleId}
      tabIndex={titleId ? -1 : undefined}
    >
      {title}
    </Typography>
    {caption && (
      <Typography variant="body2" color="text.secondary">
        {caption}
      </Typography>
    )}
  </Stack>
);
