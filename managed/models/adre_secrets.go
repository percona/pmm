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
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/sirupsen/logrus"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/utils/encryption"
)

// adreProvisioningSecretColumns are the adre_provisioning columns that hold secrets.
var adreProvisioningSecretColumns = []string{
	"holmes_api_key", "pmm_sa_token", "servicenow_api_key", "servicenow_client_token", "slack_bot_token", "slack_app_token",
	"alert_webhook_secret",
}

// reencryptAdreSecrets rewrites the Assistant's stored secrets that are not encrypted with the primary key and bound
// to their column, and returns how many it rewrote; a secret it cannot decrypt is kept and logged.
func reencryptAdreSecrets(q *reform.Querier, cipher *encryption.Cipher) (int, error) {
	modelKeys, err := reencryptAdreModelKeys(q, cipher)
	if err != nil {
		return 0, err
	}
	provisioning, err := reencryptAdreProvisioning(q, cipher)
	if err != nil {
		return 0, err
	}
	return modelKeys + provisioning, nil
}

func reencryptAdreModelKeys(q *reform.Querier, cipher *encryption.Cipher) (int, error) {
	rows, err := q.Query("SELECT name, api_key FROM adre_models WHERE api_key <> '' FOR UPDATE")
	if isUndefinedTable(err) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("failed to select adre_models: %w", err)
	}
	defer func() { _ = rows.Close() }()
	stored := make(map[string]string)
	var names []string
	for rows.Next() {
		var name, apiKey string
		err = rows.Scan(&name, &apiKey)
		if err != nil {
			return 0, fmt.Errorf("failed to scan adre_models: %w", err)
		}
		names = append(names, name)
		stored[name] = apiKey
	}
	err = rows.Err()
	if err != nil {
		return 0, fmt.Errorf("failed to read adre_models: %w", err)
	}

	var n int
	for _, name := range names {
		apiKey, changed, err := rebindAdreSecret(cipher, "adre_models.api_key", stored[name])
		if err != nil {
			logrus.Warnf("The API key of Assistant model '%s' cannot be decrypted; enter it again.", name)
			continue
		}
		if !changed {
			continue
		}
		_, err = q.Exec("UPDATE adre_models SET api_key = $1 WHERE name = $2", apiKey, name)
		if err != nil {
			return 0, fmt.Errorf("failed to update adre_models: %w", err)
		}
		n++
	}
	return n, nil
}

func reencryptAdreProvisioning(q *reform.Querier, cipher *encryption.Cipher) (int, error) {
	values := make([]string, len(adreProvisioningSecretColumns))
	dest := make([]any, len(values))
	for i := range values {
		dest[i] = &values[i]
	}
	err := q.QueryRow("SELECT " + strings.Join(adreProvisioningSecretColumns, ", ") +
		" FROM adre_provisioning WHERE id = TRUE FOR UPDATE").Scan(dest...)
	if isUndefinedTable(err) || errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("failed to select adre_provisioning: %w", err)
	}

	var set []string
	var args []any
	for i, column := range adreProvisioningSecretColumns {
		value, changed, err := rebindAdreSecret(cipher, "adre_provisioning."+column, values[i])
		if err != nil {
			logrus.Warnf("The Assistant secret %s cannot be decrypted; enter or provision it again.", column)
			continue
		}
		if changed {
			args = append(args, value)
			set = append(set, fmt.Sprintf("%s = $%d", column, len(args)))
		}
	}
	if len(set) == 0 {
		return 0, nil
	}
	_, err = q.Exec("UPDATE adre_provisioning SET "+strings.Join(set, ", ")+" WHERE id = TRUE", args...)
	if err != nil {
		return 0, fmt.Errorf("failed to update adre_provisioning: %w", err)
	}
	return len(set), nil
}

// rebindAdreSecret returns stored encrypted with the primary key and bound to column, and whether that differs
// from stored: plaintext, legacy ciphertext and envelopes of an older key are rewritten.
func rebindAdreSecret(cipher *encryption.Cipher, column, stored string) (string, bool, error) {
	if stored == "" {
		return "", false, nil
	}
	insp, err := cipher.Inspect(stored, []byte(column))
	if err != nil {
		return "", false, err
	}
	if insp.Bound && insp.ExtraLayers == 0 && !cipher.NeedsReencrypt(stored) {
		return stored, false, nil
	}
	plaintext, err := cipher.Decrypt(stored, []byte(column))
	if err != nil {
		return "", false, err
	}
	encrypted, err := cipher.Encrypt(plaintext, []byte(column))
	if err != nil {
		return "", false, err
	}
	return encrypted, true, nil
}
