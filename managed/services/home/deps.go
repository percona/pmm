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
	"net/http"

	"github.com/percona/pmm/managed/services/grafana"
	"github.com/percona/pmm/managed/services/mcp"
)

// pmmMCP lists the problems that need attention and runs the queries of new panels.
type pmmMCP interface {
	Problems(ctx context.Context, h http.Header) (mcp.ProblemsResult, error)
	PreviewQuery(ctx context.Context, h http.Header, expr string) (mcp.QueryPreview, error)
}

// grafanaAPI calls Grafana as the user who made the request.
type grafanaAPI interface {
	CallerUser(ctx context.Context, h http.Header) (*grafana.User, error)
	CallerEnsureFolder(ctx context.Context, h http.Header, uid, title string) error
	CallerDashboard(ctx context.Context, h http.Header, uid string) (*grafana.Dashboard, error)
	CallerSaveDashboard(ctx context.Context, h http.Header, d *grafana.Dashboard, overwrite bool) error
	CallerSetHomeDashboard(ctx context.Context, h http.Header, uid string) error
}
