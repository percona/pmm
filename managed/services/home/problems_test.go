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
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/services/mcp"
)

func TestProblemsHandler(t *testing.T) {
	t.Parallel()

	m := newMockPmmMCP(t)
	s := New(Params{MCP: m, L: logrus.NewEntry(logrus.New())})
	h := http.Header{}
	h.Set("Authorization", "Basic abc")
	m.On("Problems", mock.Anything, h).Return(mcp.ProblemsResult{
		Problems: []mcp.Problem{{Severity: "critical", Service: "mysql-prod-01", What: "Replication lag 340 s", Source: "alert"}},
	}, nil).Once()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/home/problems", nil)
	req.Header = h
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"problems":[{"severity":"critical","service":"mysql-prod-01","what":"Replication lag 340 s","source":"alert"}]}`, rec.Body.String())
}

func TestProblemsHandlerFailure(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		clientGone bool
		err        error
		body       string
		level      logrus.Level
	}{
		"server failure": {
			err:   errors.New("dial tcp 127.0.0.1:8080: connection refused"),
			body:  `{"error":"The Home request failed."}`,
			level: logrus.WarnLevel,
		},
		"client gone": {
			clientGone: true,
			err:        context.Canceled,
			level:      logrus.DebugLevel,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			logger, hook := logtest.NewNullLogger()
			logger.SetLevel(logrus.DebugLevel)
			m := newMockPmmMCP(t)
			s := New(Params{MCP: m, L: logrus.NewEntry(logger)})
			h := http.Header{}
			m.On("Problems", mock.Anything, h).Return(mcp.ProblemsResult{}, tc.err).Once()

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.clientGone {
				cancel()
			}
			req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/v1/home/problems", nil)
			req.Header = h
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, req)

			if tc.body == "" {
				assert.Empty(t, rec.Body.String())
			} else {
				assert.Equal(t, http.StatusInternalServerError, rec.Code)
				assert.JSONEq(t, tc.body, rec.Body.String())
			}
			require.Len(t, hook.AllEntries(), 1)
			assert.Equal(t, tc.level, hook.LastEntry().Level)
			assert.Equal(t, tc.err, hook.LastEntry().Data[logrus.ErrorKey])
		})
	}
}
