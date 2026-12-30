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

import { Route, Routes } from 'react-router-dom';
import { useAuth } from '@pmm-extensions/api';
import { ReadOnlyNotice } from '@pmm-extensions/framework';
import {
  OM_LEGACY_REDIRECTS,
  OM_ROUTE_AUTOMATIONS,
  OM_ROUTE_BACKUP_POLICIES,
  OM_ROUTE_INSTALL,
  OM_ROUTE_NODES,
  OM_ROUTE_PROJECTS,
  OM_ROUTE_SETTINGS,
} from './constants';
import { AutomationsPage } from './AutomationsPage';
import { BackupPoliciesPage } from './BackupPoliciesPage';
import { BootstrapPage } from './BootstrapPage';
import { FleetPage } from './FleetPage';
import { LegacyRedirect } from './LegacyRedirect';
import { NodesPage } from './NodesPage';
import { ProjectsPage } from './ProjectsPage';
import { SettingsPage } from './SettingsPage';
import { ScanFeedbackProvider } from './ScanFeedback';

/** Operations' router, mounted at `operations/*`; its index is the fleet, and tables expand in place instead of having detail routes. */
export const OmApp = () => {
  const { canMutate } = useAuth();
  return (
    <ScanFeedbackProvider>
      <Routes>
        <Route index element={<FleetPage />} />
        <Route path={OM_ROUTE_NODES} element={<NodesPage />} />
        <Route
          path={OM_ROUTE_INSTALL}
          element={
            canMutate ? (
              <BootstrapPage />
            ) : (
              <ReadOnlyNotice action="install MongoDB" />
            )
          }
        />
        <Route path={OM_ROUTE_AUTOMATIONS} element={<AutomationsPage />} />
        <Route path={OM_ROUTE_PROJECTS} element={<ProjectsPage />} />
        <Route
          path={OM_ROUTE_BACKUP_POLICIES}
          element={<BackupPoliciesPage />}
        />
        <Route path={OM_ROUTE_SETTINGS} element={<SettingsPage />} />
        {Object.entries(OM_LEGACY_REDIRECTS).map(([from, to]) => (
          <Route key={from} path={from} element={<LegacyRedirect to={to} />} />
        ))}
      </Routes>
    </ScanFeedbackProvider>
  );
};
