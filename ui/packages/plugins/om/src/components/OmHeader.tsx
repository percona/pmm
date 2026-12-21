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
import Typography from '@mui/material/Typography';
import { OmBreadcrumbs } from './OmBreadcrumbs';

/**
 * Breadcrumb, page title, subtitle, and a slot for page-level actions.
 *
 * Navigation between the pages lives in PMM's sidebar, under Operations, so this
 * renders no tabs.
 */
export const OmHeader = ({
  title,
  subtitle,
  actions,
}: {
  title: string;
  subtitle?: ReactNode;
  actions?: ReactNode;
}) => (
  <Stack gap={1}>
    <OmBreadcrumbs current={title} />
    <Stack
      direction="row"
      alignItems="flex-start"
      justifyContent="space-between"
      gap={2}
      flexWrap="wrap"
    >
      <Stack gap={1}>
        <Typography variant="h4" component="h1">
          {title}
        </Typography>
        {subtitle}
      </Stack>
      {actions}
    </Stack>
  </Stack>
);
