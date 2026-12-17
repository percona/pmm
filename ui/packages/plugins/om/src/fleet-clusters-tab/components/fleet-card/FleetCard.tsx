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
import Divider from '@mui/material/Divider';
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { ReactNode } from 'react';

/** A summary card above the clusters table; cards in one row line up their actions. */
export const FleetCard = ({
  title,
  icon,
  testId,
  action,
  children,
}: {
  title: string;
  icon: ReactNode;
  testId: string;
  action?: ReactNode;
  children: ReactNode;
}) => (
  <Paper
    variant="outlined"
    sx={{ p: 2, flex: '1 1 320px', display: 'flex', flexDirection: 'column' }}
    data-testid={testId}
  >
    <Stack gap={1.5} sx={{ flexGrow: 1 }}>
      <Stack direction="row" justifyContent="space-between">
        <Typography variant="overline" color="text.secondary">
          {title}
        </Typography>
        {icon}
      </Stack>
      {children}
      {action && (
        <Stack gap={1.5} sx={{ mt: 'auto' }}>
          <Divider />
          <Box>{action}</Box>
        </Stack>
      )}
    </Stack>
  </Paper>
);

export const FleetCardLine = ({
  children,
  color = 'text.secondary',
}: {
  children: ReactNode;
  color?: string;
}) => (
  <Typography variant="body2" color={color}>
    {children}
  </Typography>
);
