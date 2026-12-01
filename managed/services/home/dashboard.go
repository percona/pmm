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

package home

import (
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/percona/pmm/managed/services/grafana"
)

//go:embed home_dashboard.json
var homeDashboardJSON []byte

// newHomeDashboard returns the initial Home dashboard of a user.
func newHomeDashboard(uid, login string) (*grafana.Dashboard, error) {
	var model map[string]any
	err := json.Unmarshal(homeDashboardJSON, &model)
	if err != nil {
		return nil, fmt.Errorf("parse the home dashboard model: %w", err)
	}

	model["uid"] = uid
	model["title"] = "Home: " + login
	return &grafana.Dashboard{Model: model, FolderUID: FolderUID}, nil
}
