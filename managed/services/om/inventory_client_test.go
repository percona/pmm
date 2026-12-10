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

package om

import (
	"io"
	"net/http"
	"strings"
	"testing"

	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/percona/pmm/managed/models"
)

const canaryPassword = "canary-7f3a9c"

// canaryValidationDetail is a 422 as FastAPI renders it, echoing the rejected request in input and ctx.
const canaryValidationDetail = `{"detail": [{
	"type": "value_error",
	"loc": ["body", "params", "password"],
	"msg": "Value error, rejected",
	"input": {"username": "dba", "password": "` + canaryPassword + `"},
	"ctx": {"error": "` + canaryPassword + `"},
	"url": "https://errors.pydantic.dev/2.11/v/value_error"
}]}`

func TestExtensionsErrorDetail(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status string
		body   string
		want   string
	}{
		{
			name:   "keeps only where a validation failure is and what it is",
			status: "422 Unprocessable Entity",
			body:   canaryValidationDetail,
			want:   `[{"loc":["body","params","password"],"msg":"Value error, rejected"}]`,
		},
		{
			name:   "keeps the app's own message",
			status: "409 Conflict",
			body:   `{"detail": "Run run-abc is already rolled_back"}`,
			want:   "Run run-abc is already rolled_back",
		},
		{
			name:   "falls back to the status when a structured detail has no location or message",
			status: "422 Unprocessable Entity",
			body:   `{"detail": [{"input": "` + canaryPassword + `"}, "` + canaryPassword + `"]}`,
			want:   "422 Unprocessable Entity",
		},
		{
			name:   "falls back to the status for a detail that is neither text nor a list",
			status: "400 Bad Request",
			body:   `{"detail": {"input": "` + canaryPassword + `"}}`,
			want:   "400 Bad Request",
		},
		{
			name:   "falls back to the status without a detail",
			status: "502 Bad Gateway",
			body:   `<html>bad gateway</html>`,
			want:   "502 Bad Gateway",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			resp := &http.Response{Status: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}

			assert.Equal(t, tc.want, extensionsErrorDetail(resp))
		})
	}

	t.Run("keeps the rejected value out of the error PMM returns", func(t *testing.T) {
		t.Parallel()

		resp := &http.Response{
			Status:     "422 Unprocessable Entity",
			StatusCode: http.StatusUnprocessableEntity,
			Body:       io.NopCloser(strings.NewReader(canaryValidationDetail)),
		}

		err := extensionsStatusError(resp, "test-token", false)

		assert.Equal(t, codes.InvalidArgument, status.Code(err))
		assert.JSONEq(t, `[{"loc":["body","params","password"],"msg":"Value error, rejected"}]`, status.Convert(err).Message())
	})
}

func TestDispatchValidationFailureKeepsParamsOutOfLogs(t *testing.T) {
	db := storeTestDB(t)
	require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
		RunID:           "run-abc",
		MongoDBUsername: bootstrapMongoDBUsername,
		MongoDBPassword: "monitoring-secret",
		KeyFile:         "keyfile-content",
		AdminUsername:   "dba",
		AdminPassword:   canaryPassword,
	}))
	stub := newSEPStubSeqCodes(t, []int{http.StatusUnprocessableEntity}, []string{canaryValidationDetail})
	logger, hook := logrustest.NewNullLogger()
	svc := (&Service{db: db, l: logger.WithField("test", t.Name())}).
		WithBootstrapSource(stub.server.URL, "test-token")

	svc.dispatchRunStep(asService(t.Context()), &extensionsBootstrapRun{ID: "run-abc"}, createAdminUserStep)

	require.Len(t, stub.calls, 1)
	assert.Contains(t, stub.calls[0].body, canaryPassword, "the dispatch must carry the canary for this test to mean anything")
	entries := hook.AllEntries()
	require.Len(t, entries, 1)
	assert.Contains(t, entries[0].Message, "failed to dispatch run-level step create_admin_user")
	assert.Contains(t, entries[0].Message, "Value error, rejected")
	assert.NotContains(t, entries[0].Message, canaryPassword)
}
