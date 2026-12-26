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

import { useQuery } from '@tanstack/react-query';
import { useAuth } from '@pmm-extensions/api';
import { request } from './api';
import type { OmBackupRisks } from './types';

const BACKUP_RISKS_KEY = ['om:backup-risks'];

/** The collections that make a backup doubtful, from `GET /v1/om/backupRisks/{id}`, which answers admins only. */
export function useBackupRisks(backupId: string | null) {
  const { canMutate } = useAuth();
  return useQuery<OmBackupRisks>({
    queryKey: [...BACKUP_RISKS_KEY, backupId],
    enabled: canMutate && Boolean(backupId),
    queryFn: () =>
      request<OmBackupRisks>(
        `/backupRisks/${encodeURIComponent(backupId ?? '')}`
      ),
  });
}
