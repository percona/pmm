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

import { Link as RouterLink } from 'react-router-dom';
import MenuItem from '@mui/material/MenuItem';
import { memberHost } from '../../../cluster-events';
import { RowOverflowMenu } from '../../../components/RowOverflowMenu';
import { serviceDashboardPath } from '../../../components/ServiceLink';
import type { OmService } from '../../../types';
import { availableMemberActions } from '../../ClusterDetails.actions';
import { Messages } from '../../ClusterDetails.messages';
import { memberRole } from '../../ClusterDetails.utils';

export const MemberActions = ({ service }: { service: OmService }) => (
  <RowOverflowMenu label={Messages.members.actions(memberHost(service))}>
    {(close) => [
      <MenuItem
        key="dashboards"
        component={RouterLink}
        to={serviceDashboardPath(service.service_name)}
        onClick={close}
      >
        {Messages.members.openDashboards}
      </MenuItem>,
      ...availableMemberActions(memberRole(service)).map((action) => (
        <MenuItem key={action.id} onClick={close}>
          {action.label}
        </MenuItem>
      )),
    ]}
  </RowOverflowMenu>
);
