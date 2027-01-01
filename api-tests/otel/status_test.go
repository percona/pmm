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

package otel

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/grafana/grafana-openapi-client-go/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	pmmapitests "github.com/percona/pmm/api-tests"
	otelClient "github.com/percona/pmm/api/otel/v1/json/client"
	"github.com/percona/pmm/api/otel/v1/json/client/otel_service"
	serverClient "github.com/percona/pmm/api/server/v1/json/client"
	server "github.com/percona/pmm/api/server/v1/json/client/server_service"
)

func getStatus(t require.TestingT) *otel_service.GetStatusOKBody {
	res, err := otelClient.Default.OtelService.GetStatus(&otel_service.GetStatusParams{Context: pmmapitests.Context})
	require.NoError(t, err)
	return res.Payload
}

// setCollectorEnabled turns OTEL on or off and restores the setting after the test.
func setCollectorEnabled(t *testing.T, enabled bool) {
	t.Helper()

	set := func(enabled bool) {
		_, err := serverClient.Default.ServerService.ChangeSettings(&server.ChangeSettingsParams{
			Body:    server.ChangeSettingsBody{Otel: &server.ChangeSettingsParamsBodyOtel{CollectorEnabled: &enabled}},
			Context: pmmapitests.Context,
		})
		require.NoError(t, err)
	}
	initial := getStatus(t).CollectorEnabled
	t.Cleanup(func() { set(initial) })
	set(enabled)
}

func TestStatus(t *testing.T) {
	settings, err := serverClient.Default.ServerService.GetSettings(&server.GetSettingsParams{Context: pmmapitests.Context})
	require.NoError(t, err)

	status := getStatus(t)
	assert.Equal(t, settings.Payload.Settings.Otel.CollectorEnabled, status.CollectorEnabled)
	assert.Empty(t, status.LastError)
}

func TestPurge(t *testing.T) {
	// A running collector could store more logs right after the purge.
	setCollectorEnabled(t, false)
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		assert.False(c, getStatus(c).CollectorRunning)
	}, time.Minute, time.Second)

	_, err := otelClient.Default.OtelService.Purge(&otel_service.PurgeParams{Body: map[string]any{}, Context: pmmapitests.Context})
	require.NoError(t, err)

	status := getStatus(t)
	assert.Equal(t, "0", status.DiskBytes)
	assert.False(t, status.CollectorEnabled)
	assert.Empty(t, status.LastError)
}

func TestTestMasking(t *testing.T) {
	test := func(body otel_service.TestMaskingBody) (string, error) {
		res, err := otelClient.Default.OtelService.TestMasking(&otel_service.TestMaskingParams{Body: body, Context: pmmapitests.Context})
		if err != nil {
			return "", err
		}
		return res.Payload.Text, nil
	}
	getSettings := func() *server.GetSettingsOKBodySettingsOtel {
		res, err := serverClient.Default.ServerService.GetSettings(&server.GetSettingsParams{Context: pmmapitests.Context})
		require.NoError(t, err)
		return res.Payload.Settings.Otel
	}
	before := getSettings()

	masked, err := test(otel_service.TestMaskingBody{Text: "login password=hunter2"})
	require.NoError(t, err)
	assert.Equal(t, "login password=[REDACTED]", masked)

	masked, err = test(otel_service.TestMaskingBody{
		Text:         "seen EMP-123456",
		MaskPatterns: &otel_service.TestMaskingParamsBodyMaskPatterns{Values: []string{`EMP-\d{6}$`}},
	})
	require.NoError(t, err)
	assert.Equal(t, "seen [REDACTED]", masked)
	assert.Equal(t, before, getSettings())

	_, err = test(otel_service.TestMaskingBody{
		Text:         "a",
		MaskPatterns: &otel_service.TestMaskingParamsBodyMaskPatterns{Values: []string{"EMP-("}},
	})
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.InvalidArgument, "Invalid argument: otel mask rules: pattern 'EMP-(': missing closing ).")

	_, err = test(otel_service.TestMaskingBody{Text: strings.Repeat("a", 64<<10+1)})
	pmmapitests.AssertAPIErrorf(t, err, 400, codes.InvalidArgument, "invalid TestMaskingRequest.Text: value length must be at most 65536 bytes")
}

func TestViewerIsRefused(t *testing.T) {
	login := pmmapitests.TestString(t, "otel-viewer")
	password := pmmapitests.TestString(t, "password")
	admin := pmmapitests.GetGrafanaClient(t).AdminUsers
	user, err := admin.AdminCreateUser(&models.AdminCreateUserForm{Login: login, Password: models.Password(password)})
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := admin.AdminDeleteUser(user.Payload.ID)
		assert.NoError(t, err)
	})

	viewerURL := *pmmapitests.BaseURL
	viewerURL.User = url.UserPassword(login, password)
	viewer := otelClient.New(pmmapitests.Transport(&viewerURL, pmmapitests.ServerInsecureTLS), nil).OtelService

	_, err = viewer.GetStatus(&otel_service.GetStatusParams{Context: pmmapitests.Context})
	pmmapitests.AssertAPIErrorf(t, err, 403, codes.PermissionDenied, "Access denied")
	_, err = viewer.Purge(&otel_service.PurgeParams{Body: map[string]any{}, Context: pmmapitests.Context})
	pmmapitests.AssertAPIErrorf(t, err, 403, codes.PermissionDenied, "Access denied")
	_, err = viewer.TestMasking(&otel_service.TestMaskingParams{Context: pmmapitests.Context})
	pmmapitests.AssertAPIErrorf(t, err, 403, codes.PermissionDenied, "Access denied")
}
