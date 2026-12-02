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
	"context"
	"fmt"
	"net/http"

	"github.com/percona/pmm/managed/services/grafana"
)

const (
	// FolderUID is the UID of the folder that holds every personal Home.
	FolderUID = "pmm-personal-homes"
	// FolderTitle is the title of the folder that holds every personal Home.
	FolderTitle = "Personal homes"
)

// HomeUID returns the UID of the personal Home of the Grafana user.
func HomeUID(userID int) string { //nolint:revive
	return fmt.Sprintf("pmm-home-u%d", userID)
}

type ensureResponse struct {
	UID string `json:"uid"`
	URL string `json:"url"`
}

func (s *Service) handleEnsure(w http.ResponseWriter, r *http.Request) {
	d, err := s.ensure(r.Context(), r.Header)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	uid, _ := d.Model["uid"].(string)
	writeJSON(w, http.StatusOK, ensureResponse{UID: uid, URL: "/graph/d/" + uid})
}

// ensure creates the personal Home of the caller if it is missing, keeps an existing one as is,
// and makes it the home dashboard of the caller.
func (s *Service) ensure(ctx context.Context, h http.Header) (*grafana.Dashboard, error) {
	user, err := s.grafana.CallerUser(ctx, h)
	if err != nil {
		return nil, fmt.Errorf("get the current user: %w", err)
	}

	err = s.grafana.CallerEnsureFolder(ctx, h, FolderUID, FolderTitle)
	if err != nil {
		return nil, fmt.Errorf("create the %s folder: %w", FolderTitle, err)
	}

	uid := HomeUID(user.ID)
	d, err := s.grafana.CallerDashboard(ctx, h, uid)
	if err != nil {
		return nil, fmt.Errorf("get the home dashboard: %w", err)
	}

	if d == nil {
		d, err = newHomeDashboard(uid, user.Login)
		if err != nil {
			return nil, err
		}
		err = s.grafana.CallerSaveDashboard(ctx, h, d, false)
		if err != nil {
			return nil, fmt.Errorf("save the home dashboard: %w", err)
		}
	}

	err = s.grafana.CallerSetHomeDashboard(ctx, h, uid)
	if err != nil {
		return nil, fmt.Errorf("set the home dashboard: %w", err)
	}

	return d, nil
}
