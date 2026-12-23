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

import { useSearchParams } from 'react-router-dom';
import { MEMBERS_VIEW_PARAM } from '../../ClusterDetails.constants';
import type { MemberView } from '../../ClusterDetails.types';

export const useMemberView = () => {
  const [params, setParams] = useSearchParams();
  const view: MemberView =
    params.get(MEMBERS_VIEW_PARAM) === 'infrastructure'
      ? 'infrastructure'
      : 'database';
  const setView = (next: MemberView) => {
    const nextParams = new URLSearchParams(params);
    if (next === 'database') {
      nextParams.delete(MEMBERS_VIEW_PARAM);
    } else {
      nextParams.set(MEMBERS_VIEW_PARAM, next);
    }
    setParams(nextParams, { replace: true });
  };
  return [view, setView] as const;
};
