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
	"fmt"
	"os"
	"time"

	"github.com/tink-crypto/tink-go/v2/keyset"

	"github.com/percona/pmm/managed/utils/secrets"
	"github.com/percona/pmm/utils/vault"
)

// KeyEnvVar is an environment variable that gives the encryption keyset, as a rule as a vault:<path>#<key> reference,
// instead of the key file, which is then not written.
const KeyEnvVar = "PMM_ENCRYPTION_KEY"

// VaultKeyProvider reads the keyset that KeyEnvVar gives, from Vault when it is a reference, and stores it there.
type VaultKeyProvider struct {
	given string
}

// NewVaultKeyProvider creates a VaultKeyProvider for the value of KeyEnvVar.
func NewVaultKeyProvider(given string) *VaultKeyProvider {
	return &VaultKeyProvider{given: given}
}

// DefaultKeyProvider returns the provider of the keyset that KeyEnvVar gives when it is set, and of the key
// file at DefaultKeyPath otherwise.
func DefaultKeyProvider() KeyProvider { //nolint:ireturn
	if given := os.Getenv(KeyEnvVar); given != "" {
		return NewVaultKeyProvider(given)
	}

	return NewFileKeyProvider(DefaultKeyPath())
}

// Load reads the keyset from Vault rather than from the cache, so that a keyset stored since is read.
func (p *VaultKeyProvider) Load() (*keyset.Handle, error) {
	value, err := secrets.Resolve(vault.ReadSince(context.Background(), time.Now()), p.given)
	if err != nil {
		return nil, fmt.Errorf("cannot read the encryption keyset given by %s: %w", KeyEnvVar, err)
	}

	return parseKeyset(value, "the keyset given by "+KeyEnvVar)
}

// Store writes the keyset to Vault, under the reference that KeyEnvVar gives.
func (p *VaultKeyProvider) Store(handle *keyset.Handle) error {
	if !vault.IsRef(p.given) {
		return fmt.Errorf("%s gives the encryption keyset itself: store it in Vault to change it", KeyEnvVar)
	}

	encoded, err := serializeHandle(handle)
	if err != nil {
		return err
	}

	return secrets.WriteRef(context.Background(), p.given, encoded)
}

// PrimaryKeyIDOf returns the ID of the primary key of a keyset in the key-file format.
func PrimaryKeyIDOf(encoded string) (uint32, error) {
	handle, err := parseKeyset(encoded, "the keyset")
	if err != nil {
		return 0, err
	}

	primary, err := handle.Primary()
	if err != nil {
		return 0, fmt.Errorf("failed to determine primary encryption key: %w", err)
	}

	return primary.KeyID(), nil
}
