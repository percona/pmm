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

/** What `useAuth` answers in these tests: an admin, unless a test makes the reader read-only or a Viewer. */
export const auth = { canMutate: true, isEditor: true };

export const asReadOnlyReader = () => {
  auth.canMutate = false;
};

/** A Viewer: no mutations, and no advisor results. */
export const asViewer = () => {
  auth.canMutate = false;
  auth.isEditor = false;
};
