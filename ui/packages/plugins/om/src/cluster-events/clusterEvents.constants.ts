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

import type { EventCategory } from './clusterEvents.types';

/** Theme colours for each category, shared by every view that shows events. */
export const CATEGORY_COLOR: Record<EventCategory, string> = {
  alert: 'text.secondary',
  operation: 'info.main',
  stateChange: 'warning.dark',
  backup: 'success.main',
};
