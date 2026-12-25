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

import type { ReactElement, ReactNode } from 'react';
import Box from '@mui/material/Box';

/** An icon and its text, as in a chip or a group header; text that does not fit ends in an ellipsis. */
export const IconLabel = ({
  icon,
  label,
}: {
  icon: ReactElement;
  label: ReactNode;
}) => (
  <Box
    component="span"
    sx={{
      display: 'inline-flex',
      alignItems: 'center',
      gap: 0.5,
      minWidth: 0,
      maxWidth: '100%',
      '& .MuiSvgIcon-root': {
        fontSize: 16,
        color: 'text.secondary',
        flexShrink: 0,
      },
    }}
  >
    {icon}
    <Box
      component="span"
      title={typeof label === 'string' ? label : undefined}
      sx={{
        minWidth: 0,
        overflow: 'hidden',
        textOverflow: 'ellipsis',
        whiteSpace: 'nowrap',
      }}
    >
      {label}
    </Box>
  </Box>
);
