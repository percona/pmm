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
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
