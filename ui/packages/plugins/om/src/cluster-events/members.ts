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

import type { OmClusterRow, OmInventoryService, OmService } from '../types';

/** The host the member runs on, as the design names it, else where it listens. */
export const memberHost = (service: OmService) =>
  service.host ||
  service.endpoint?.replace(/:\d+$/, '') ||
  service.service_name;

/** The inventory rows by service id, built once for {@link memberInventory}. */
export const inventoryById = (inventoryServices: OmInventoryService[]) =>
  new Map(
    inventoryServices.map((inventory) => [inventory.service_id, inventory])
  );

/** The inventory row of each member PMM Extensions has probed. */
export const memberInventory = (
  cluster: OmClusterRow,
  byId: Map<string, OmInventoryService>
) =>
  cluster.services.flatMap((service) => {
    const inventory = service.service_id && byId.get(service.service_id);
    return inventory ? [inventory] : [];
  });
