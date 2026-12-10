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

import { Alert, AlertTitle } from '@mui/material';

/**
 * The install's developer-preview security posture, naming what it lacks, as Configure, Review and the completion card show it.
 */
export const SecurityPosture = ({
  title = 'Security in this developer preview',
}: {
  title?: string;
}) => (
  <Alert severity="info">
    <AlertTitle>{title}</AlertTitle>
    Members authenticate to each other with a shared keyFile, and client
    connections are <strong>not encrypted</strong> - TLS is off. LDAP, KMIP/KMS
    and encryption at rest are not available yet, and none of them can be
    configured here.
  </Alert>
);
