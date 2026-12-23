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

package encryption

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/utils/secrets"
	"github.com/percona/pmm/utils/vault"
)

type keyStore map[string]string

func (s keyStore) Get(_ context.Context, path, key string) (string, error) {
	v, ok := s[path+"#"+key]
	if !ok {
		return "", errors.New("no such secret")
	}
	return v, nil
}

func (s keyStore) WriteRef(_ context.Context, ref, value string) error {
	r, err := vault.ParseRef(ref)
	if err != nil {
		return err
	}
	s[r.Path+"#"+r.Key] = value
	return nil
}

// Not parallel: it sets the process-wide Vault client and the environment.
func TestVaultKeyProvider(t *testing.T) {
	const (
		ref      = "vault:secret/data/pmm/server#encryption_key"
		storeKey = "secret/data/pmm/server#encryption_key"
	)
	ad := []byte("agents.password")

	keyPath := filepath.Join(t.TempDir(), "pmm-encryption.key")
	t.Setenv(CustomEncryptionKeyPathEnvVar, keyPath)
	t.Cleanup(func() { secrets.Configure(nil, 0) })

	t.Run("LoadAndRotate", func(t *testing.T) {
		key, err := GenerateKeyset()
		require.NoError(t, err)
		store := keyStore{storeKey: key + "\n"}
		secrets.Configure(store, time.Minute)

		p := NewVaultKeyProvider(ref)
		cipher, err := LoadCipher(p)
		require.NoError(t, err, "a trailing newline is not part of the keyset")
		oldKeyID, err := PrimaryKeyIDOf(key)
		require.NoError(t, err)
		assert.Equal(t, oldKeyID, cipher.PrimaryKeyID())
		encrypted, err := cipher.Encrypt("s3cr3t", ad)
		require.NoError(t, err)

		newKeyID, err := AddNewPrimaryKey(p)
		require.NoError(t, err)
		inVault, err := PrimaryKeyIDOf(store[storeKey])
		require.NoError(t, err)
		assert.Equal(t, newKeyID, inVault, "the rotated keyset is stored in Vault")

		rotated, err := LoadCipher(p)
		require.NoError(t, err)
		assert.Equal(t, newKeyID, rotated.PrimaryKeyID())
		decrypted, err := rotated.Decrypt(encrypted, ad)
		require.NoError(t, err, "the previous key stays in the keyset")
		assert.Equal(t, "s3cr3t", decrypted)

		_, err = os.Stat(keyPath)
		require.ErrorIs(t, err, os.ErrNotExist, "no key file is written")
	})

	t.Run("InvalidKeyset", func(t *testing.T) {
		secrets.Configure(keyStore{storeKey: "not a keyset"}, time.Minute)

		_, err := NewVaultKeyProvider(ref).Load()
		require.ErrorIs(t, err, ErrInvalidKeyset)
		assert.ErrorContains(t, err, "the keyset given by PMM_ENCRYPTION_KEY")
	})

	t.Run("NotInVault", func(t *testing.T) {
		secrets.Configure(keyStore{}, time.Minute)

		_, err := NewVaultKeyProvider(ref).Load()
		require.EqualError(t, err, "cannot read the encryption keyset given by PMM_ENCRYPTION_KEY: "+
			"cannot read vault:secret/data/pmm/server#encryption_key from Vault: no such secret")
	})

	t.Run("KeysetGivenAsValue", func(t *testing.T) {
		secrets.Configure(nil, 0)
		key, err := GenerateKeyset()
		require.NoError(t, err)

		p := NewVaultKeyProvider(key)
		_, err = LoadCipher(p)
		require.NoError(t, err)
		_, err = AddNewPrimaryKey(p)
		require.EqualError(t, err, "PMM_ENCRYPTION_KEY gives the encryption keyset itself: store it in Vault to change it")
	})

	t.Run("DefaultKeyProvider", func(t *testing.T) {
		t.Setenv(KeyEnvVar, "")
		assert.Equal(t, NewFileKeyProvider(keyPath), DefaultKeyProvider())

		t.Setenv(KeyEnvVar, ref)
		assert.Equal(t, NewVaultKeyProvider(ref), DefaultKeyProvider())
	})
}

func TestPrimaryKeyIDOf(t *testing.T) {
	t.Parallel()

	_, err := PrimaryKeyIDOf("")
	require.EqualError(t, err, "invalid encryption keyset: the keyset is empty")
}
