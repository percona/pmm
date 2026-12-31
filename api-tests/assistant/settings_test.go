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

package assistant

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	pmmapitests "github.com/percona/pmm/api-tests"
	assistantService "github.com/percona/pmm/api/assistant/v1beta1/json/client/assistant_service"
)

const baseURL = "http://127.0.0.1:1/v1"

func TestSettings(t *testing.T) {
	admin := newClient(pmmapitests.BaseURL)
	change := func(body assistantService.ChangeSettingsBody) (*assistantService.ChangeSettingsOKBodySettings, error) {
		res, err := admin.ChangeSettings(&assistantService.ChangeSettingsParams{Body: body, Context: pmmapitests.Context})
		if err != nil {
			return nil, err
		}
		return res.Payload.Settings, nil
	}

	before, err := admin.GetSettings(&assistantService.GetSettingsParams{Context: pmmapitests.Context})
	require.NoError(t, err)
	original := before.Payload.Settings
	if original.APIKeySet {
		t.Skip("The server has a model API key, which this test could not restore.")
	}
	t.Cleanup(func() {
		_, err := change(assistantService.ChangeSettingsBody{
			Enabled: &original.Enabled, BaseURL: &original.BaseURL, Model: &original.Model,
			ReasoningEffort: &original.ReasoningEffort, APIKey: new(""),
		})
		assert.NoError(t, err)
	})

	viewerURL := newViewer(t, "assistant-viewer")
	viewer := newClient(viewerURL)

	settings, err := change(assistantService.ChangeSettingsBody{
		Enabled: new(true), BaseURL: new(baseURL + "/"), Model: new("m1"), ReasoningEffort: new("low"), APIKey: new("fake-key"),
	})
	require.NoError(t, err)
	assert.Equal(t, &assistantService.ChangeSettingsOKBodySettings{
		Enabled: true, BaseURL: baseURL, Model: "m1", ReasoningEffort: "low", APIKeySet: true,
		TicketURLTemplate: original.TicketURLTemplate, DailyTokenLimit: original.DailyTokenLimit,
		EnforceDailyTokenLimit: original.EnforceDailyTokenLimit,
	}, settings)

	t.Run("viewer reads only what the chat needs and changes nothing", func(t *testing.T) {
		res, err := viewer.GetSettings(&assistantService.GetSettingsParams{Context: pmmapitests.Context})
		require.NoError(t, err)
		assert.Equal(t, &assistantService.GetSettingsOKBodySettings{
			Enabled: true, Model: "m1", TicketURLTemplate: original.TicketURLTemplate, DailyTokenLimit: original.DailyTokenLimit,
			EnforceDailyTokenLimit: original.EnforceDailyTokenLimit,
		}, res.Payload.Settings)

		_, err = viewer.ChangeSettings(&assistantService.ChangeSettingsParams{
			Body: assistantService.ChangeSettingsBody{Enabled: new(false)}, Context: pmmapitests.Context,
		})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusForbidden, codes.PermissionDenied, "Access denied")
		_, err = viewer.TestConnection(&assistantService.TestConnectionParams{Context: pmmapitests.Context})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusForbidden, codes.PermissionDenied, "Access denied")
	})

	t.Run("another origin removes the key", func(t *testing.T) {
		settings, err := change(assistantService.ChangeSettingsBody{BaseURL: new("http://127.0.0.1:2/v1")})
		require.NoError(t, err)
		assert.False(t, settings.APIKeySet)
	})

	t.Run("connection test tells why it failed", func(t *testing.T) {
		res, err := admin.TestConnection(&assistantService.TestConnectionParams{Body: map[string]any{}, Context: pmmapitests.Context})
		require.NoError(t, err)
		assert.False(t, res.Payload.OK)
		assert.Equal(t, "Could not reach the model provider: dial tcp 127.0.0.1:2: connect: connection refused.", res.Payload.Reason)
	})

	t.Run("invalid values", func(t *testing.T) {
		_, err := change(assistantService.ChangeSettingsBody{BaseURL: new("ftp://127.0.0.1")})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusBadRequest, codes.InvalidArgument,
			"Invalid argument: the base URL must be an http or https URL.")
		_, err = change(assistantService.ChangeSettingsBody{Model: new("")})
		pmmapitests.AssertAPIErrorf(t, err, http.StatusBadRequest, codes.InvalidArgument,
			"Invalid argument: the PMM Assistant needs a base URL and a model to be on.")
	})

	t.Run("relay refuses requests while the assistant is off", func(t *testing.T) {
		_, err := change(assistantService.ChangeSettingsBody{Enabled: new(false)})
		require.NoError(t, err)

		relayURL := *viewerURL
		relayURL.Path = "/v1/assistant/chat/completions"
		req, err := http.NewRequestWithContext(pmmapitests.Context, http.MethodPost, relayURL.String(),
			strings.NewReader(`{"messages":[{"role":"user","content":"hi"}]}`))
		require.NoError(t, err)
		resp, err := pmmapitests.HTTPClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, http.StatusPreconditionFailed, resp.StatusCode)
		assert.JSONEq(t, `{"error":{"message":"The PMM Assistant is not set up. A PMM administrator can turn it on in the settings."}}`, string(body))
	})
}

// TestTicketAndLimitSettings leaves the settings of the model provider alone, so it also runs on a server with an API key.
func TestTicketAndLimitSettings(t *testing.T) {
	const template = "https://tickets.example.com/new?title={title}&text={text}&link={link}"
	admin := newClient(pmmapitests.BaseURL)
	change := func(body assistantService.ChangeSettingsBody) (*assistantService.ChangeSettingsOKBodySettings, error) {
		res, err := admin.ChangeSettings(&assistantService.ChangeSettingsParams{Body: body, Context: pmmapitests.Context})
		if err != nil {
			return nil, err
		}
		return res.Payload.Settings, nil
	}

	before, err := admin.GetSettings(&assistantService.GetSettingsParams{Context: pmmapitests.Context})
	require.NoError(t, err)
	original := before.Payload.Settings
	t.Cleanup(func() {
		_, err := change(assistantService.ChangeSettingsBody{
			TicketURLTemplate: &original.TicketURLTemplate, DailyTokenLimit: &original.DailyTokenLimit,
			EnforceDailyTokenLimit: &original.EnforceDailyTokenLimit,
		})
		assert.NoError(t, err)
	})
	viewer := newClient(newViewer(t, "assistant-limits"))

	// Nobody reaches this limit, so it stops no request of the server's users.
	settings, err := change(assistantService.ChangeSettingsBody{
		TicketURLTemplate: new(template), DailyTokenLimit: new("1000000000000"), EnforceDailyTokenLimit: new(true),
	})
	require.NoError(t, err)
	assert.Equal(t, &assistantService.ChangeSettingsOKBodySettings{
		Enabled: original.Enabled, BaseURL: original.BaseURL, Model: original.Model, ReasoningEffort: original.ReasoningEffort,
		APIKeySet: original.APIKeySet, TicketURLTemplate: template, DailyTokenLimit: "1000000000000", EnforceDailyTokenLimit: true,
	}, settings)

	t.Run("viewer", func(t *testing.T) {
		res, err := viewer.GetSettings(&assistantService.GetSettingsParams{Context: pmmapitests.Context})
		require.NoError(t, err)
		assert.Equal(t, &assistantService.GetSettingsOKBodySettings{
			Enabled: original.Enabled, Model: original.Model, TicketURLTemplate: template, DailyTokenLimit: "1000000000000",
			EnforceDailyTokenLimit: true,
		}, res.Payload.Settings)

		usage, err := viewer.GetMyUsage(&assistantService.GetMyUsageParams{Context: pmmapitests.Context})
		require.NoError(t, err)
		assert.Equal(t, &assistantService.GetMyUsageOKBody{TokensToday: "0", DailyTokenLimit: "1000000000000", Enforced: true}, usage.Payload)
	})

	t.Run("invalid address for tickets", func(t *testing.T) {
		for template, message := range map[string]string{
			"javascript:alert({title})":             "Invalid argument: the address for tickets must be an http or https URL, with placeholders only after the host.",
			"https://{title}.example.com/":          "Invalid argument: the address for tickets must be an http or https URL, with placeholders only after the host.",
			"https://user:pass@example.com/{title}": "Invalid argument: the address for tickets can't have a user name or a password.",
			"https://example.com/{text}":            "Invalid argument: the address for tickets needs the placeholder {title}.",
		} {
			_, err := change(assistantService.ChangeSettingsBody{TicketURLTemplate: &template})
			pmmapitests.AssertAPIErrorf(t, err, http.StatusBadRequest, codes.InvalidArgument, "%s", message)
		}
		res, err := admin.GetSettings(&assistantService.GetSettingsParams{Context: pmmapitests.Context})
		require.NoError(t, err)
		assert.Equal(t, template, res.Payload.Settings.TicketURLTemplate)
	})
}
