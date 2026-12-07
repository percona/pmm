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

export const Messages = {
  install: (version: string, status: string) =>
    `MongoDB ${version} install ${status.toLowerCase()}`,
  scanFailed: (count: number) =>
    count === 1
      ? 'Inventory scan failed'
      : `Inventory scan failed ${count} times in a row`,
  memberDown: 'Stopped reporting; last seen up',
  restarted: (version?: string | null) =>
    version ? `mongod restarted, running ${version}` : 'mongod restarted',
};
