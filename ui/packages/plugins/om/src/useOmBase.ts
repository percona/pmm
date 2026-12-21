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

import { useLocation } from 'react-router-dom';
import {
  OM_LEGACY_REDIRECTS,
  OM_ROUTE_AUTOMATIONS,
  OM_ROUTE_CLUSTER,
  OM_ROUTE_INSTALL,
  OM_ROUTE_NODES,
  OM_ROUTE_PROJECTS,
  OM_ROUTE_SETTINGS,
} from './constants';

/**
 * The child routes `OmApp` declares, as patterns to strip off the mount path.
 *
 * Derived from the route constants rather than written out, because the literals this
 * replaced -- `topology`, `runs`, `clusters/:id` -- were the routes of an earlier shape
 * and matched nothing that ships. Deriving them means a renamed route cannot leave a
 * pattern behind.
 */
const CHILD_PATTERNS = [
  // Longest first: `nodes/install` has to strip before `nodes` gets a chance, or the
  // base comes back one segment too long on the install wizard.
  OM_ROUTE_INSTALL,
  OM_ROUTE_CLUSTER,
  OM_ROUTE_NODES,
  OM_ROUTE_AUTOMATIONS,
  OM_ROUTE_PROJECTS,
  OM_ROUTE_SETTINGS,
  // The retired routes still resolve a base, so a redirect lands somewhere real.
  ...Object.keys(OM_LEGACY_REDIRECTS),
].map((route) => new RegExp(`/${route.replace(/:\w+/g, '[^/]+')}$`));

/**
 * Recover OM's mount path from the current location.
 *
 * The shell mounts OM as a splat (`om/*`), so the plugin is never told
 * where it lives. Relative links are not a substitute: React Router resolves
 * `to=""` against the *current* route, so on `runs` it points back at `runs` —
 * which made the Clusters tab silently do nothing once you were on Discovery
 * runs. Deriving the base and linking absolutely is unambiguous from any route.
 *
 * Returns a path with no trailing slash, without the router basename — which is
 * exactly what `<Link to>` expects for an absolute target.
 */
export function omBase(pathname: string): string {
  const trimmed = pathname.replace(/\/+$/, '');
  for (const pattern of CHILD_PATTERNS) {
    if (pattern.test(trimmed)) {
      return trimmed.replace(pattern, '');
    }
  }
  return trimmed;
}

/** `omBase` bound to the current location. */
export function useOmBase(): string {
  return omBase(useLocation().pathname);
}
