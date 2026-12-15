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

package models

import (
	"database/sql/driver"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/utils/encryption"
)

func TestAdreSecrets(t *testing.T) {
	previous, _ := encryption.DefaultCipher()
	cipher, err := encryption.CreateCipher(encryption.NewFileKeyProvider(filepath.Join(t.TempDir(), "encryption.key")))
	require.NoError(t, err)
	encryption.SetDefaultCipher(cipher)
	t.Cleanup(func() { encryption.SetDefaultCipher(previous) })

	t.Run("RoundTrip", func(t *testing.T) {
		enc, err := encryptSecrets("adre_provisioning", []string{"slack_bot_token", "slack_app_token"}, "xoxb-1", "")
		require.NoError(t, err)
		require.Len(t, enc, 2)
		assert.NotEqual(t, "xoxb-1", enc[0])
		assert.Empty(t, enc[1])
		assert.Equal(t, "xoxb-1", decryptField("adre_provisioning.slack_bot_token", enc[0]))
		assert.Empty(t, decryptField("adre_provisioning.slack_app_token", enc[1]))
	})

	t.Run("BoundToColumn", func(t *testing.T) {
		enc, err := encryptSecret("adre_models.api_key", "sk-1")
		require.NoError(t, err)
		assert.Empty(t, decryptField("adre_provisioning.holmes_api_key", enc))
	})

	t.Run("PlaintextReadsAsIs", func(t *testing.T) {
		assert.Equal(t, "written-before-encryption", decryptField("adre_models.api_key", "written-before-encryption"))
	})
}

func newTestCipher(t *testing.T) *encryption.Cipher {
	t.Helper()
	c, err := encryption.CreateCipher(encryption.NewFileKeyProvider(filepath.Join(t.TempDir(), "encryption.key")))
	require.NoError(t, err)
	return c
}

// adreLegacyCiphertext is a secret as PMM stored it before the envelope format: Tink ciphertext bound to no column.
func adreLegacyCiphertext(t *testing.T, c *encryption.Cipher, plaintext string) string {
	t.Helper()
	stored, err := c.Encrypt(plaintext, nil)
	require.NoError(t, err)
	return strings.TrimPrefix(stored, encryption.EnvelopePrefix)
}

func TestRebindAdreSecret(t *testing.T) {
	c := newTestCipher(t)
	const column = "adre_models.api_key"
	current, err := c.Encrypt("sk-current", []byte(column))
	require.NoError(t, err)

	for _, tc := range []struct {
		name, stored, want string
		changed            bool
	}{
		{name: "Legacy", stored: adreLegacyCiphertext(t, c, "sk-legacy"), want: "sk-legacy", changed: true},
		{name: "Plaintext", stored: "sk-plain", want: "sk-plain", changed: true},
		{name: "Current", stored: current},
		{name: "Empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, changed, err := rebindAdreSecret(c, column, tc.stored)
			require.NoError(t, err)
			require.Equal(t, tc.changed, changed)
			if !changed {
				return
			}
			insp, err := c.Inspect(got, []byte(column))
			require.NoError(t, err)
			assert.True(t, insp.Bound)
			plaintext, err := c.Decrypt(got, []byte(column))
			require.NoError(t, err)
			assert.Equal(t, tc.want, plaintext)
		})
	}

	t.Run("OtherColumn", func(t *testing.T) {
		other, err := c.Encrypt("sk-other", []byte("adre_provisioning.holmes_api_key"))
		require.NoError(t, err)
		_, changed, err := rebindAdreSecret(c, column, other)
		require.Error(t, err)
		assert.False(t, changed)
	})

	t.Run("LegacyRefused", func(t *testing.T) {
		_, changed, err := rebindAdreSecret(c.RefusingUnboundLegacy(), column, adreLegacyCiphertext(t, c, "sk-legacy"))
		require.ErrorIs(t, err, encryption.ErrUnboundLegacy)
		assert.False(t, changed)
	})
}

// decryptsTo matches a stored secret that is bound to column and decrypts to plaintext.
type decryptsTo struct {
	c         *encryption.Cipher
	column    string
	plaintext string
}

func (d decryptsTo) Match(v driver.Value) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	insp, err := d.c.Inspect(s, []byte(d.column))
	if err != nil || !insp.Bound {
		return false
	}
	plaintext, err := d.c.Decrypt(s, []byte(d.column))
	return err == nil && plaintext == d.plaintext
}

func TestReencryptAdreSecrets(t *testing.T) {
	const (
		modelsQuery       = "SELECT name, api_key FROM adre_models WHERE api_key <> '' FOR UPDATE"
		provisioningQuery = "SELECT holmes_api_key, pmm_sa_token, servicenow_api_key, servicenow_client_token, slack_bot_token, " +
			"slack_app_token, alert_webhook_secret FROM adre_provisioning WHERE id = TRUE FOR UPDATE"
	)
	provisioningColumns := []string{
		"holmes_api_key", "pmm_sa_token", "servicenow_api_key", "servicenow_client_token", "slack_bot_token",
		"slack_app_token", "alert_webhook_secret",
	}

	newMock := func(t *testing.T) (*reform.Querier, sqlmock.Sqlmock) {
		t.Helper()
		sqlDB, mock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() {
			require.NoError(t, mock.ExpectationsWereMet())
			_ = sqlDB.Close()
		})
		return reform.NewDB(sqlDB, postgresql.Dialect, nil).Querier, mock
	}

	t.Run("RewritesOldValuesOnly", func(t *testing.T) {
		c := newTestCipher(t)
		q, mock := newMock(t)
		currentModel, err := c.Encrypt("sk-2", []byte("adre_models.api_key"))
		require.NoError(t, err)
		currentSlack, err := c.Encrypt("xoxb-1", []byte("adre_provisioning.slack_bot_token"))
		require.NoError(t, err)
		otherKey := newTestCipher(t)
		lost, err := otherKey.Encrypt("sk-3", []byte("adre_models.api_key"))
		require.NoError(t, err)

		mock.ExpectQuery(regexp.QuoteMeta(modelsQuery)).WillReturnRows(sqlmock.NewRows([]string{"name", "api_key"}).
			AddRow("m1", adreLegacyCiphertext(t, c, "sk-1")).AddRow("m2", currentModel).AddRow("m3", lost))
		mock.ExpectExec(regexp.QuoteMeta("UPDATE adre_models SET api_key = $1 WHERE name = $2")).
			WithArgs(decryptsTo{c: c, column: "adre_models.api_key", plaintext: "sk-1"}, "m1").
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery(regexp.QuoteMeta(provisioningQuery)).WillReturnRows(sqlmock.NewRows(provisioningColumns).
			AddRow(adreLegacyCiphertext(t, c, "hk-1"), "glsa-plain", "", "", currentSlack, "", ""))
		mock.ExpectExec(regexp.QuoteMeta("UPDATE adre_provisioning SET holmes_api_key = $1, pmm_sa_token = $2 WHERE id = TRUE")).
			WithArgs(
				decryptsTo{c: c, column: "adre_provisioning.holmes_api_key", plaintext: "hk-1"},
				decryptsTo{c: c, column: "adre_provisioning.pmm_sa_token", plaintext: "glsa-plain"},
			).
			WillReturnResult(sqlmock.NewResult(0, 1))

		n, err := reencryptAdreSecrets(q, c)
		require.NoError(t, err)
		assert.Equal(t, 3, n)
	})

	t.Run("NothingToRewrite", func(t *testing.T) {
		c := newTestCipher(t)
		q, mock := newMock(t)
		mock.ExpectQuery(regexp.QuoteMeta(modelsQuery)).WillReturnRows(sqlmock.NewRows([]string{"name", "api_key"}))
		mock.ExpectQuery(regexp.QuoteMeta(provisioningQuery)).WillReturnRows(sqlmock.NewRows(provisioningColumns))

		n, err := reencryptAdreSecrets(q, c)
		require.NoError(t, err)
		assert.Equal(t, 0, n)
	})

	t.Run("TablesMissing", func(t *testing.T) {
		c := newTestCipher(t)
		q, mock := newMock(t)
		mock.ExpectQuery(regexp.QuoteMeta(modelsQuery)).WillReturnError(&pq.Error{Code: "42P01"})
		mock.ExpectQuery(regexp.QuoteMeta(provisioningQuery)).WillReturnError(&pq.Error{Code: "42P01"})

		n, err := reencryptAdreSecrets(q, c)
		require.NoError(t, err)
		assert.Equal(t, 0, n)
	})
}
