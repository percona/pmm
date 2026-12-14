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

import type { EventCategory } from '../../../cluster-events';
import type { OmGetBootstrapRunResponse } from '../../../types';

/** The categories the card counts: it reads no alerts or backups. */
export const CATEGORY_ORDER = [
  'operation',
  'stateChange',
] as const satisfies EventCategory[];

/** pmm-managed's maximum; the card says when a busy week has more. */
export const INSTALL_RUN_LIMIT = 100;

export const NO_INSTALLS: OmGetBootstrapRunResponse[] = [];
