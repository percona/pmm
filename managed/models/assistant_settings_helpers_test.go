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

package models_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/encryption"
	"github.com/percona/pmm/managed/utils/testdb"
)

func TestAssistantSettings(t *testing.T) {
	t.Setenv(encryption.CustomEncryptionKeyPathEnvVar, filepath.Join(t.TempDir(), "encryption.key"))

	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
	})
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	change := func(params *models.ChangeAssistantSettingsParams) (*models.AssistantSettings, error) {
		var settings *models.AssistantSettings
		err := db.InTransaction(func(tx *reform.TX) error {
			var err error
			settings, err = models.ChangeAssistantSettings(tx, params)
			return err
		})
		return settings, err
	}
	// configured is what every subtest that calls reset starts from.
	configured := func() *models.AssistantSettings {
		return &models.AssistantSettings{
			ID: 1, Enabled: true, BaseURL: "https://api.example.com/v1", Model: "m1", ReasoningEffort: "low", APIKey: "fake-key",
			TicketURLTemplate: "https://tickets.example.com/new?title={title}", DailyTokenLimit: 1000, EnforceDailyTokenLimit: true,
		}
	}
	reset := func(t *testing.T) {
		t.Helper()
		require.NoError(t, db.Update(configured()))
	}

	t.Run("are off and empty in a new database", func(t *testing.T) {
		settings, err := models.FindAssistantSettings(db.Querier)
		require.NoError(t, err)
		assert.Equal(t, &models.AssistantSettings{ID: 1}, settings)
		assert.False(t, settings.IsConfigured())
	})

	t.Run("store the key encrypted", func(t *testing.T) {
		changed, err := change(&models.ChangeAssistantSettingsParams{
			Enabled:         new(true),
			BaseURL:         new(" https://api.example.com/v1/ "),
			Model:           new(" m1 "),
			ReasoningEffort: new("low"),
			APIKey:          new(" fake-key "),

			TicketURLTemplate:      new(" https://tickets.example.com/new?title={title} "),
			DailyTokenLimit:        new(int64(1000)),
			EnforceDailyTokenLimit: new(true),
		})
		require.NoError(t, err)
		assert.Equal(t, configured(), changed)
		found, err := models.FindAssistantSettings(db.Querier)
		require.NoError(t, err)
		assert.Equal(t, configured(), found)

		var raw string
		require.NoError(t, sqlDB.QueryRowContext(t.Context(), `SELECT api_key FROM assistant_settings`).Scan(&raw))
		assert.True(t, encryption.IsEncrypted(raw))
	})

	t.Run("keep the key when it is left out and remove it when it is empty", func(t *testing.T) {
		reset(t)
		settings, err := change(&models.ChangeAssistantSettingsParams{Model: new("m2")})
		require.NoError(t, err)
		assert.Equal(t, "m2", settings.Model)
		assert.Equal(t, "fake-key", settings.APIKey.Reveal())

		settings, err = change(&models.ChangeAssistantSettingsParams{APIKey: new("")})
		require.NoError(t, err)
		assert.Empty(t, settings.APIKey.Reveal())
	})

	t.Run("remove the key when the base URL moves to another origin", func(t *testing.T) {
		for baseURL, wantKey := range map[string]string{
			"https://api.example.com/v2":        "fake-key",
			"https://API.example.com:443/v1":    "fake-key",
			"http://api.example.com/v1":         "",
			"https://api.example.com:8443/v1":   "",
			"https://api.example.com.evil.test": "",
			"":                                  "",
		} {
			reset(t)
			settings, err := change(&models.ChangeAssistantSettingsParams{Enabled: new(false), BaseURL: &baseURL})
			require.NoError(t, err, baseURL)
			assert.Equal(t, wantKey, settings.APIKey.Reveal(), baseURL)
		}

		reset(t)
		settings, err := change(&models.ChangeAssistantSettingsParams{BaseURL: new("http://10.0.0.5:11434/v1"), APIKey: new("other-key")})
		require.NoError(t, err)
		assert.Equal(t, "other-key", settings.APIKey.Reveal())
	})

	t.Run("keep the address for tickets as it is written", func(t *testing.T) {
		reset(t)
		for _, template := range []string{
			"http://10.0.0.5:8080/{title}/new#text={text}&link={link}",
			"HTTPS://tickets.example.com/new?a=%20{title}&b=c d",
			"https://example.service-now.com/nav_to.do?uri=incident.do?sys_id=-1%26sysparm_query=short_description={title}^description={text}",
			"",
		} {
			settings, err := change(&models.ChangeAssistantSettingsParams{TicketURLTemplate: &template})
			require.NoError(t, err, template)
			assert.Equal(t, template, settings.TicketURLTemplate)
		}
	})

	t.Run("turn the token limit off", func(t *testing.T) {
		reset(t)
		settings, err := change(&models.ChangeAssistantSettingsParams{DailyTokenLimit: new(int64(0)), EnforceDailyTokenLimit: new(false)})
		require.NoError(t, err)
		assert.Zero(t, settings.DailyTokenLimit)
		assert.False(t, settings.EnforceDailyTokenLimit)
	})

	t.Run("refuse invalid values and keep the stored ones", func(t *testing.T) {
		reset(t)
		const (
			notURL    = "invalid argument: the base URL must be an http or https URL"
			extraPart = "invalid argument: the base URL can't have a user name, a password, a query or a fragment"
			keyChars  = "invalid argument: the API key can't have spaces or non-ASCII characters"
			notSetUp  = "invalid argument: the PMM Assistant needs a base URL and a model to be on"

			ticketURL   = "invalid argument: the address for tickets must be an http or https URL, with placeholders only after the host"
			ticketUser  = "invalid argument: the address for tickets can't have a user name or a password"
			ticketTitle = "invalid argument: the address for tickets needs the placeholder {title}"
		)
		for name, tt := range map[string]struct {
			params models.ChangeAssistantSettingsParams
			want   string
		}{
			"no scheme":           {models.ChangeAssistantSettingsParams{BaseURL: new("api.example.com/v1")}, notURL},
			"other scheme":        {models.ChangeAssistantSettingsParams{BaseURL: new("file:///etc/passwd")}, notURL},
			"no host":             {models.ChangeAssistantSettingsParams{BaseURL: new("https:///v1")}, notURL},
			"unparseable":         {models.ChangeAssistantSettingsParams{BaseURL: new("https://a b/v1")}, notURL},
			"user":                {models.ChangeAssistantSettingsParams{BaseURL: new("https://user@api.example.com/v1")}, extraPart},
			"query":               {models.ChangeAssistantSettingsParams{BaseURL: new("https://api.example.com/v1?a=b")}, extraPart},
			"empty query":         {models.ChangeAssistantSettingsParams{BaseURL: new("https://api.example.com/v1?")}, extraPart},
			"fragment":            {models.ChangeAssistantSettingsParams{BaseURL: new("https://api.example.com/v1#")}, extraPart},
			"line break in key":   {models.ChangeAssistantSettingsParams{APIKey: new("a\r\nX-Header: b")}, keyChars},
			"non-ASCII key":       {models.ChangeAssistantSettingsParams{APIKey: new("clé")}, keyChars},
			"on without a model":  {models.ChangeAssistantSettingsParams{Model: new(" ")}, notSetUp},
			"on without a server": {models.ChangeAssistantSettingsParams{BaseURL: new("")}, notSetUp},

			"tickets with a script":           {models.ChangeAssistantSettingsParams{TicketURLTemplate: new("javascript:alert({title})")}, ticketURL},
			"tickets with a placeholder only": {models.ChangeAssistantSettingsParams{TicketURLTemplate: new("{title}")}, ticketURL},
			"tickets without a scheme":        {models.ChangeAssistantSettingsParams{TicketURLTemplate: new("//example.com/{title}")}, ticketURL},
			"tickets without a host":          {models.ChangeAssistantSettingsParams{TicketURLTemplate: new("https:///new?t={title}")}, ticketURL},
			"placeholder as the scheme":       {models.ChangeAssistantSettingsParams{TicketURLTemplate: new("{title}://example.com/")}, ticketURL},
			"placeholder in the host":         {models.ChangeAssistantSettingsParams{TicketURLTemplate: new("https://{title}.example.com/")}, ticketURL},
			"placeholder after the host":      {models.ChangeAssistantSettingsParams{TicketURLTemplate: new("https://example.com{title}")}, ticketURL},
			"placeholder as the port":         {models.ChangeAssistantSettingsParams{TicketURLTemplate: new("https://example.com:{title}/")}, ticketURL},
			"placeholder as the user":         {models.ChangeAssistantSettingsParams{TicketURLTemplate: new("https://{title}@example.com/")}, ticketURL},
			"tickets with a user":             {models.ChangeAssistantSettingsParams{TicketURLTemplate: new("https://a:b@example.com/{title}")}, ticketUser},
			"tickets without a title":         {models.ChangeAssistantSettingsParams{TicketURLTemplate: new("https://example.com/?t={text}&l={link}")}, ticketTitle},
		} {
			_, err := change(&tt.params)
			require.EqualError(t, err, tt.want, name)
		}

		settings, err := models.FindAssistantSettings(db.Querier)
		require.NoError(t, err)
		assert.Equal(t, configured(), settings)
	})
}
