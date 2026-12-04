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

package mcp

import (
	"context"
	"errors"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/percona/pmm/managed/services/home/view"
)

// pinViewRequest is the body of POST /v1/home/views.
type pinViewRequest struct {
	Spec      view.View `json:"spec"`
	CheckData bool      `json:"check_data"`
}

// pinViewResult is the result of pmm_pin_view and of POST /v1/home/views.
type pinViewResult struct {
	ID      string `json:"id" jsonschema:"Id of the pinned answer on the caller's Home."`
	HomeURL string `json:"home_url" jsonschema:"Relative link to the caller's Home."`

	title string
	link  string
}

func (r pinViewResult) render() string {
	return "Pinned \"" + r.title + "\" to your Home. " + link("Open the Home", r.link)
}

func (s *Service) registerHomeTool(server *mcp.Server) {
	addTool(s, server, &mcp.Tool{
		Name:  "pmm_pin_view",
		Title: "Pin an answer to my PMM Home",
		Description: "Pin one answer to the caller's personal PMM Home. " +
			"An answer has a title (plain text, up to 80 characters), an optional time range (5m to 24h) and 1 to 8 blocks: " +
			"text, timeseries, stat, bars, top_queries, query or problems. " +
			"Check metric names with pmm_list_metrics or pmm_catalog before writing MetricsQL; charts use metrics only. " +
			"To compare with the past, add a second query with offset 1h. " +
			"A query that returns no data is an error: fix the query and try again. " +
			"The Home keeps up to 30 answers; when it is full, the caller has to unpin one first. " +
			"The result has the id of the answer and the link to the Home.",
		Annotations: &mcp.ToolAnnotations{
			Title:           "Pin an answer to my PMM Home",
			ReadOnlyHint:    false,
			DestructiveHint: new(false),
			IdempotentHint:  false,
			OpenWorldHint:   new(false),
		},
	}, s.pinView)
}

func (s *Service) pinView(ctx context.Context, req *mcp.CallToolRequest, in view.View) (pinViewResult, error) {
	auth := callerAuthFromHeader(req.Extra.Header)
	release, err := s.startMetricCall(auth)
	if err != nil {
		return pinViewResult{}, err
	}
	defer release()

	res, err := s.api.PinHomeView(ctx, auth, pinViewRequest{Spec: in, CheckData: true})
	if err != nil {
		se, ok := errors.AsType[*statusError](err)
		if ok && (se.status == http.StatusBadRequest || se.status == http.StatusConflict || se.status == http.StatusUnprocessableEntity) {
			return pinViewResult{}, newToolError(codeInvalidInput, "%s", se.message)
		}
		return pinViewResult{}, err
	}
	res.title = in.Title
	res.link = s.publicBaseURL(ctx, req.Extra.Header) + "pmm-ui/home"
	return *res, nil
}
