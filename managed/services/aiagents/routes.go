// Copyright (C) 2023 Percona LLC
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program. If not, see <https://www.gnu.org/licenses/>.

package aiagents

import "net/http"

// extraRoutes are the API parts that live in other files: RCA, discovery, identities, the token endpoint, evals.
func (s *Service) extraRoutes() []route {
	return []route{
		{http.MethodGet, "evals", func(w http.ResponseWriter, _ *http.Request, _ []string) {
			writeJSON(w, http.StatusOK, map[string]any{"sql": []any{}, "recall": nil, "status": map[string]any{}})
		}},
	}
}

// identityOf is the workload identity an agent last used, for the agents table.
func (s *Service) identityOf(string) any { return nil }
