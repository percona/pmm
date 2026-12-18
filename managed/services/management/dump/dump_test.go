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

package dump

import (
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"

	dumpv1beta1 "github.com/percona/pmm/api/dump/v1beta1"
	servicesdump "github.com/percona/pmm/managed/services/dump"
)

func TestStartDumpCredentials(t *testing.T) {
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("admin:secret"))
	cookie := "grafana_session_expiry=1; pmm_session=session-id"

	for _, tc := range []struct {
		name     string
		metadata map[string]string
		expected *servicesdump.Params
	}{
		{
			name:     "basic auth",
			metadata: map[string]string{"grpcgateway-authorization": basic},
			expected: &servicesdump.Params{User: "admin", Password: "secret"},
		},
		{
			name:     "bearer token",
			metadata: map[string]string{"grpcgateway-authorization": "Bearer token"},
			expected: &servicesdump.Params{Token: "token"},
		},
		{
			name:     "session cookie",
			metadata: map[string]string{"grpcgateway-cookie": cookie},
			expected: &servicesdump.Params{Cookie: "session-id"},
		},
		{
			name:     "basic auth and session cookie",
			metadata: map[string]string{"grpcgateway-authorization": basic, "grpcgateway-cookie": cookie},
			expected: &servicesdump.Params{User: "admin", Password: "secret"},
		},
		{
			name:     "bearer token and session cookie",
			metadata: map[string]string{"grpcgateway-authorization": "Bearer token", "grpcgateway-cookie": cookie},
			expected: &servicesdump.Params{Token: "token"},
		},
		{
			name:     "unsupported authorization scheme and session cookie",
			metadata: map[string]string{"grpcgateway-authorization": "Digest response", "grpcgateway-cookie": cookie},
			expected: &servicesdump.Params{Cookie: "session-id"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dumpService := newMockDumpService(t)
			dumpService.On("StartDump", tc.expected).Return("dump-id", nil).Once()
			s := New(nil, nil, dumpService)
			ctx := metadata.NewIncomingContext(t.Context(), metadata.New(tc.metadata))

			resp, err := s.StartDump(ctx, &dumpv1beta1.StartDumpRequest{})
			require.NoError(t, err)
			require.Equal(t, "dump-id", resp.DumpId)
		})
	}
}
