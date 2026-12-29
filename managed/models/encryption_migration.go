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
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/lib/pq"
	"github.com/sirupsen/logrus"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/utils/encryption"
)

// initDefaultCipher loads the encryption keyset from the default path
// (PMM_ENCRYPTION_KEY_PATH or DefaultEncryptionKeyPath) and installs it as
// the process-wide cipher. It must run after the database connection is
// bootstrapped and before migrations. A missing keyset is generated only when
// the database holds no data encrypted with the missing key (see keyInUse);
// otherwise startup is refused to avoid making that data permanently
// unreadable. It returns whether a keyset was generated.
func initDefaultCipher(ctx context.Context, db *sql.DB, ha bool) (bool, error) {
	keyPath := encryption.DefaultKeyPath()
	provider := encryption.NewFileKeyProvider(keyPath)

	created := generatedKey.is(keyPath)
	cipher, err := encryption.LoadCipher(provider)
	if errors.Is(err, encryption.ErrKeysetNotFound) {
		var inUse bool
		inUse, err = keyInUse(ctx, db, ha)
		if err != nil {
			return false, err
		}
		if inUse {
			return false, missingKeyError(keyPath, ha)
		}
		cipher, err = encryption.CreateCipher(provider)
		created = err == nil
		if created {
			generatedKey.set(keyPath)
		}
	}
	if errors.Is(err, encryption.ErrInvalidKeyset) {
		// e.g. a key file PMM 3.x left empty: no retry can help
		return false, &keyError{msg: fmt.Sprintf("the encryption key at %s cannot be used (%s); restore the key file "+
			"from a backup or point %s at the right one", keyPath, err, encryption.CustomEncryptionKeyPathEnvVar), err: err}
	}
	if err != nil {
		return false, err
	}

	cipher = withLegacyBackupKey(cipher, keyPath)
	if acceptKeyLoss(cipher, keyPath, ha) {
		cipher = cipher.AcceptingKeyLoss()
	}
	// Legacy ciphertext found after the migration was copied, e.g. from an old backup; in HA, a leader of an
	// older PMM version goes on writing it until a rolling upgrade restarts it.
	migrated, err := databaseMigrated(ctx, db, cipher)
	if err != nil {
		return false, err
	}
	if migrated && !ha {
		cipher = cipher.RefusingUnboundLegacy()
	}
	encryption.SetDefaultCipher(cipher)

	return created, nil
}

// databaseMigrated reports whether the startup migration has bound the database's values to their columns: the
// database holds the key check or a bound envelope. Only the migration writes either, and the envelope takes the
// key, so removing the key check doesn't make a migrated database look unmigrated.
func databaseMigrated(ctx context.Context, db *sql.DB, cipher *encryption.Cipher) (bool, error) {
	hasKeyCheck, err := databaseHasKeyCheck(ctx, db)
	if err != nil || hasKeyCheck {
		return hasKeyCheck, err
	}

	q := reform.NewDB(db, postgresql.Dialect, nil).WithContext(ctx)
	for _, t := range secretTables {
		scan, err := scanSecrets(q, cipher, t)
		switch {
		case isUndefinedTable(err) || isUndefinedColumn(err):
			// the schema predates a secret column, so the migration hasn't run
			return false, nil
		case err != nil:
			return false, err
		case scan.bound:
			return true, nil
		}
	}

	return false, nil
}

// generatedKey is the key file this process generated, until the migration
// that sets the database up with it commits. The file is written before the
// migration runs, so a migration that fails and is retried finds it; the key
// is still the one generated for this database, see migrationParams.keyCreated.
var generatedKey generatedKeyPath

type generatedKeyPath struct {
	mu   sync.Mutex
	path string
}

func (g *generatedKeyPath) is(path string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()

	return g.path != "" && g.path == path
}

func (g *generatedKeyPath) set(path string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.path = path
}

// missingKeyError refuses to generate a key while the database holds data
// encrypted with the missing one. Accepting the loss takes a key to accept it
// for, so a standalone server is told to create one first.
func missingKeyError(keyPath string, ha bool) error {
	msg := fmt.Sprintf("encryption key not found at %s, but the database contains data encrypted with it; "+
		"restore the key file or point %s at it — generating a new key would make that data unreadable",
		keyPath, encryption.CustomEncryptionKeyPathEnvVar)
	if !ha {
		msg += fmt.Sprintf(". If the key is lost for good, create a new one with `pmm-encryption-rotation --generate-key > %s` "+
			"and restart: PMM Server then names the value of %s that accepts the loss", keyPath, encryption.AcceptKeyLossEnvVar)
	}

	return &keyError{msg: msg}
}

// acceptKeyLoss reports whether the administrator has accepted that the key
// the stored data was encrypted with is lost, by setting
// encryption.AcceptKeyLossEnvVar to the ID of the current key. Never in HA:
// the other nodes still hold the key, and accepting its loss on one node would
// rewrite the data they read.
func acceptKeyLoss(cipher *encryption.Cipher, keyPath string, ha bool) bool {
	value := os.Getenv(encryption.AcceptKeyLossEnvVar)
	keyID := keyIDValue(cipher)
	switch {
	case value == "":
		return false
	case ha:
		logrus.Errorf("%s is ignored in HA mode: every PMM Server node must use the same encryption key, "+
			"so copy %s from a node that works instead.", encryption.AcceptKeyLossEnvVar, keyPath)
		return false
	case value != keyID:
		logrus.Warnf("%s=%s is ignored: it does not name the encryption key at %s, whose ID is %s.",
			encryption.AcceptKeyLossEnvVar, value, keyPath, keyID)
		return false
	default:
		logrus.Warnf("%s names the encryption key at %s: stored values it cannot decrypt are treated as lost. "+
			"Unset it once PMM Server has started.", encryption.AcceptKeyLossEnvVar, keyPath)
		return true
	}
}

// keyIDValue returns the value of encryption.AcceptKeyLossEnvVar that accepts
// the loss for the cipher's key.
func keyIDValue(cipher *encryption.Cipher) string {
	return strconv.FormatUint(uint64(cipher.PrimaryKeyID()), 10)
}

// keyInUse reports whether the database holds data encrypted with a missing
// key: encrypted values, or in HA the key check of the node that set the
// database up, whose key every node must share. A standalone server that
// holds no encrypted values loses nothing with a new key.
func keyInUse(ctx context.Context, db *sql.DB, ha bool) (bool, error) {
	hasEncryptedData, err := DatabaseHasEncryptedData(ctx, db)
	if err != nil || hasEncryptedData || !ha {
		return hasEncryptedData, err
	}

	return databaseHasKeyCheck(ctx, db)
}

// withLegacyBackupKey adds the key PMM 3.x rotation left next to the key file
// as decrypt-only, so the migration can remove the layers it stacked on
// option fields (PMM-15188). The file is optional and never modified.
func withLegacyBackupKey(cipher *encryption.Cipher, keyPath string) *encryption.Cipher {
	backupPath := encryption.LegacyBackupKeyPath(keyPath)
	withBackup, err := cipher.WithLegacyKeys(encryption.NewFileKeyProvider(backupPath))
	switch {
	case errors.Is(err, encryption.ErrKeysetNotFound):
		return cipher
	case err != nil:
		logrus.Warnf("Ignoring the previous encryption key at %s: %s", backupPath, err)
		return cipher
	}
	logrus.Infof("Using the previous encryption key at %s to decrypt data encrypted before key rotation", backupPath)

	return withBackup
}

// DatabaseHasEncryptedData reports whether the database contains values that
// can only be read with the existing encryption key: envelope-format secrets,
// or legacy ciphertext recorded by the pre-envelope PMM 3.x bookkeeping. It
// is used to refuse startup when the key file is lost — generating a fresh
// key would make that data permanently unreadable. A database with no schema
// yet is reported as having no encrypted data.
func DatabaseHasEncryptedData(ctx context.Context, db *sql.DB) (bool, error) {
	// legacy bookkeeping from PMM 3.x before the envelope format
	var settingsJSON []byte
	err := db.QueryRowContext(ctx, "SELECT settings FROM settings").Scan(&settingsJSON)
	switch {
	case isUndefinedTable(err) || errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return false, fmt.Errorf("failed to probe settings for encrypted data: %w", err)
	default:
		columns, err := legacyEncryptedColumns(settingsJSON)
		if err != nil {
			return false, fmt.Errorf("failed to probe settings for encrypted data: %w", err)
		}
		if len(columns) != 0 {
			return true, nil
		}
	}

	for _, t := range secretTables {
		// a table the schema lacks yet, e.g. om_bootstrap_secrets, holds none;
		// a statement naming it would fail as a whole
		var tableExists, exists bool
		err = db.QueryRowContext(ctx, "SELECT to_regclass($1) IS NOT NULL", t.name).Scan(&tableExists)
		if err == nil && tableExists {
			err = db.QueryRowContext(ctx, encryptedDataProbe(t.name)).Scan(&exists)
		}
		if err != nil {
			return false, fmt.Errorf("failed to probe %s for encrypted data: %w", t.name, err)
		}
		if exists {
			return true, nil
		}
	}

	return false, nil
}

// encryptedDataProbe finds any envelope value in a table holding secrets. It
// runs before schema migrations, so it must not name columns that older
// schemas lack: every column of the row, including JSON blobs, is rendered as
// JSON, where an envelope value appears as a string starting with the prefix.
func encryptedDataProbe(table string) string {
	return "SELECT EXISTS (SELECT 1 FROM " + table + " t WHERE to_jsonb(t)::text LIKE '%\"" + encryption.EnvelopePrefix + "%')"
}

// legacyEncryptedColumns returns the agents columns that PMM 3.x recorded as
// encrypted in settings.encrypted_items (entries are "database.table.column").
// PMM 3.x encrypted values in those columns when writing agents, except that
// it wrote pmm-agent rows back decrypted on every pmm-agent connection; so
// values of other agent types there are ciphertext, see secretTable.
func legacyEncryptedColumns(settingsJSON []byte) (map[string]bool, error) {
	var s struct {
		EncryptedItems []string `json:"encrypted_items"`
	}
	err := json.Unmarshal(settingsJSON, &s)
	if err != nil {
		return nil, err
	}

	columns := make(map[string]bool, len(s.EncryptedItems))
	for _, item := range s.EncryptedItems {
		parts := strings.Split(item, ".")
		if len(parts) >= 2 && parts[len(parts)-2] == "agents" {
			columns[parts[len(parts)-1]] = true
		}
	}

	return columns, nil
}

// storedLegacyEncryptedColumns reads legacyEncryptedColumns from the settings
// row. The bookkeeping disappears from the row the first time settings are
// saved after the upgrade; by then the migration has already run.
func storedLegacyEncryptedColumns(q *reform.Querier) (map[string]bool, error) {
	var settingsJSON []byte
	err := q.QueryRow("SELECT settings FROM settings").Scan(&settingsJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read settings: %w", err)
	}

	return legacyEncryptedColumns(settingsJSON)
}

func isUndefinedTable(err error) bool {
	// undefined_table (see https://www.postgresql.org/docs/current/errcodes-appendix.html)
	var pErr *pq.Error
	return errors.As(err, &pErr) && pErr.Code == "42P01"
}

func isUndefinedColumn(err error) bool {
	// undefined_column (see https://www.postgresql.org/docs/current/errcodes-appendix.html)
	var pErr *pq.Error
	return errors.As(err, &pErr) && pErr.Code == "42703"
}

// MigrateEncryption rewrites rows whose stored secrets are not yet encrypted
// with the primary key in the envelope format. Reading through the model
// decrypts any supported format, so a plain reload-and-update converts
// plaintext (never encrypted), legacy ciphertext (pre-envelope) and stale-key
// envelopes alike. Rows already in the desired state are left untouched,
// which makes the migration idempotent and safe to run at every startup.
//
// The querier must belong to a transaction; outside one the locks below last
// for a single statement and protect nothing. An advisory lock serializes the
// migration across HA nodes, and each row is locked and only its secret
// columns are written, so concurrent changes to other columns by live nodes
// are kept.
//
// The key check in the settings (see keyCheckPlaintext) must decrypt with the
// key; it is written on the first start and follows key rotation.
func MigrateEncryption(q *reform.Querier) error {
	return migrateEncryption(q, migrationParams{})
}

// migrationParams describe the start migrateEncryption runs at.
type migrationParams struct {
	// keyCreated is set when the key was generated at this start because the
	// key file was missing and the database held no data encrypted with it
	keyCreated bool
	// ha is set on a node of an HA cluster
	ha bool
	// pmmServerDB is the database PMM Server connects to, set when it sets up
	// its own Agents (see setupPMMServerAgents): the Agents of its PostgreSQL
	// Service connect to it with the same credentials
	pmmServerDB *SetupDBParams
}

// acceptValue returns the value of encryption.AcceptKeyLossEnvVar a refusal
// to start offers: the ID of the key, unless its loss is accepted already or
// the node is in HA, see acceptKeyLoss.
func (p migrationParams) acceptValue(cipher *encryption.Cipher) string {
	if p.ha || cipher.AcceptsKeyLoss() {
		return ""
	}

	return keyIDValue(cipher)
}

// migrateEncryption is MigrateEncryption for the start described by params.
func migrateEncryption(q *reform.Querier, params migrationParams) error {
	cipher, err := encryption.DefaultCipher()
	if err != nil {
		return err
	}

	// re-entrant: migrateDB already holds it in the same transaction
	_, err = q.Exec("SELECT pg_advisory_xact_lock($1)", migrationLockID)
	if err != nil {
		return fmt.Errorf("failed to lock encryption migration: %w", err)
	}

	var undecryptable, lost, unknownKey []error
	writeCheck, keyMismatch, err := checkKey(q, cipher, params)
	if err != nil {
		return err
	}
	if keyMismatch {
		undecryptable = append(undecryptable, fmt.Errorf("settings encryption key check: %w", errKeyCheckMismatch))
	}

	scans := make([]*secretsScan, len(secretTables))
	var keyReadsData bool
	backup := make(map[string][]map[string]any)
	for i, t := range secretTables {
		scans[i], err = scanSecrets(q, cipher, t)
		if err != nil {
			return err
		}
		undecryptable = append(undecryptable, scans[i].undecryptable...)
		lost = append(lost, scans[i].lost...)
		unknownKey = append(unknownKey, scans[i].unknownKey...)
		keyReadsData = keyReadsData || scans[i].keyReadsData
		if len(scans[i].backup) != 0 {
			backup[t.name] = scans[i].backup
		}
	}
	// in HA, the other nodes may still hold the keys, see acceptKeyLoss
	u, l := resolveUnknownKeys(unknownKey, (keyReadsData && !params.ha) || cipher.AcceptsKeyLoss())
	undecryptable = append(undecryptable, u...)
	lost = append(lost, l...)
	if len(undecryptable) != 0 {
		var accept string
		if lossAcceptable(undecryptable) {
			accept = params.acceptValue(cipher)
		}
		err := errUndecryptable(undecryptable, accept)
		err.otherNodeKey = params.ha && len(u) != 0
		return err
	}

	if len(backup) != 0 {
		path, err := writeMigrationBackup(backup)
		if err != nil {
			return fmt.Errorf("refusing to migrate encrypted data without a backup: %w", err)
		}
		logrus.Infof("Stored the pre-migration values of rewritten rows in %s", path)
	}

	err = reencryptRows(q, scans)
	if err != nil {
		return err
	}
	lost, err = restorePMMServerAgents(q, lost, params.pmmServerDB)
	if err != nil {
		return err
	}
	if len(lost) != 0 {
		logrus.Warnf("%d stored credential(s) cannot be recovered: they are encrypted with a key that is not available, "+
			"either a lost key file or the inner layer added by key rotation in PMM before 3.9.1 (%s). "+
			"Their stored values are kept in the migration backup. "+
			"Re-enter the credentials of the affected services; if you still have that key, place it at %s and restart PMM Server.",
			len(lost), errors.Join(lost...), encryption.LegacyBackupKeyPath(encryption.DefaultKeyPath()))
	}

	if writeCheck {
		return writeKeyCheck(q, cipher)
	}

	return nil
}

// reencryptRows rewrites the rows the scans of secretTables found: reading a
// row through the model decrypts any supported format, and writing its secret
// columns back encrypts them with the primary key. Each row is locked, and
// only its secret columns are written.
func reencryptRows(q *reform.Querier, scans []*secretsScan) error {
	for i, t := range secretTables {
		for _, id := range scans[i].needs {
			record := t.newRecord()
			err := q.SelectOneTo(record, "WHERE "+t.idColumn+" = $1 FOR UPDATE", id)
			if errors.Is(err, reform.ErrNoRows) {
				continue // removed in the meantime
			}
			if err == nil {
				err = q.UpdateColumns(record, t.columnNames()...)
			}
			if err != nil {
				return fmt.Errorf("failed to re-encrypt %s %s: %w", t.label, id, err)
			}
		}
	}

	return nil
}

// pmmServerAgentColumns are the columns of the secrets setupPMMServerAgents
// stores for the Agents of PMM Server's own PostgreSQL Service.
var pmmServerAgentColumns = []string{"username", "password", "postgresql_options"}

// restorePMMServerAgents gives the Agents of PMM Server's own PostgreSQL
// Service whose secrets are lost the credentials PMM Server connects to its
// database with, which setupPMMServerAgents set them up with: unlike the
// credentials of a user's Service, nobody can re-enter them. Only the lost
// columns are restored, and only for a Service at the address of that
// database. It returns the lost secrets it did not restore. A nil db restores
// none.
func restorePMMServerAgents(q *reform.Querier, lost []error, db *SetupDBParams) ([]error, error) {
	if db == nil {
		return lost, nil
	}

	var ids []string
	lostColumns := make(map[string][]string)
	for _, err := range lost {
		var e *secretError
		if !errors.As(err, &e) || e.label != agentsSecretTable.label || !slices.Contains(pmmServerAgentColumns, e.column) {
			continue
		}
		if _, ok := lostColumns[e.id]; !ok {
			ids = append(ids, e.id)
		}
		// an options blob is reported once for each lost field
		if !slices.Contains(lostColumns[e.id], e.column) {
			lostColumns[e.id] = append(lostColumns[e.id], e.column)
		}
	}
	if len(ids) == 0 {
		return lost, nil
	}

	address, port, err := parsePGAddress(db.Address)
	if err != nil {
		return nil, err
	}
	credentials := &pmmServerCredentials{db: db}
	var restored []string
	for _, id := range ids {
		agent := &Agent{}
		err = q.SelectOneTo(agent, "WHERE agent_id = $1 AND pmm_agent_id = $2 AND service_id = "+
			"(SELECT service_id FROM services WHERE service_name = $3 AND address = $4 AND port = $5) FOR UPDATE",
			id, PMMServerAgentID, PMMServerPostgreSQLServiceName, address, port)
		if errors.Is(err, reform.ErrNoRows) {
			continue // the Agent of a user's Service
		}
		if err != nil {
			return nil, fmt.Errorf("failed to restore the credentials of agent %s: %w", id, err)
		}

		columns := lostColumns[id]
		err = credentials.set(agent, columns)
		if err != nil {
			return nil, err
		}
		err = q.UpdateColumns(agent, columns...)
		if err != nil {
			return nil, fmt.Errorf("failed to restore the credentials of agent %s: %w", id, err)
		}
		restored = append(restored, id)
		logrus.Warnf("Restored the lost %s of PMM Server's own PostgreSQL agent %s from the credentials PMM Server "+
			"connects to its database with; re-enter them if they were changed.", strings.Join(columns, ", "), id)
	}

	remaining := make([]error, 0, len(lost))
	for _, err := range lost {
		var e *secretError
		if errors.As(err, &e) && e.label == agentsSecretTable.label && slices.Contains(restored, e.id) &&
			slices.Contains(lostColumns[e.id], e.column) {
			continue
		}
		remaining = append(remaining, err)
	}

	return remaining, nil
}

// pmmServerCredentials are the credentials PMM Server connects to its database with. The TLS files are read
// on first use, as PMM Server's own connection tolerates files that no longer exist.
type pmmServerCredentials struct {
	db      *SetupDBParams
	options *PostgreSQLOptions
}

// set sets the given columns of agent, which are among pmmServerAgentColumns, to the credentials.
func (c *pmmServerCredentials) set(agent *Agent, columns []string) error {
	for _, column := range columns {
		switch column {
		case "username":
			agent.Username = EncryptedStringOrNil[AgentUsername](c.db.Username)
		case "password":
			agent.Password = EncryptedStringOrNil[AgentPassword](c.db.Password)
		case "postgresql_options":
			if c.options == nil {
				options, err := pmmServerPostgreSQLOptions(*c.db)
				if err != nil {
					return fmt.Errorf("failed to read the TLS files of PMM Server's database: %w", err)
				}
				c.options = &options
			}
			agent.PostgreSQLOptions.SSLCa = c.options.SSLCa
			agent.PostgreSQLOptions.SSLCert = c.options.SSLCert
			agent.PostgreSQLOptions.SSLKey = c.options.SSLKey
		}
	}

	return nil
}

// secretColumn is a column holding an encrypted secret: a scalar
// encrypted column type, or a JSON options blob with encrypt-tagged fields.
type secretColumn struct {
	name string
	// options returns a new options struct for the blob; nil for a scalar
	options func() any
}

// secretTable describes a table whose rows hold encrypted secrets.
type secretTable struct {
	name      string
	idColumn  string
	label     string
	newRecord func() reform.Record
	// mayHoldPlaintext is an SQL expression over the row: true when PMM 3.x
	// may have stored its secrets as plaintext even in columns it recorded as
	// encrypted (see legacyEncryptedColumns)
	mayHoldPlaintext string
	// alwaysEncrypted is set when PMM encrypted every value it stored in the
	// table: all its columns are strict (see inspector), whatever
	// settings.encrypted_items records
	alwaysEncrypted bool
	columns         []secretColumn
}

func (t secretTable) columnNames() []string {
	names := make([]string, len(t.columns))
	for i, c := range t.columns {
		names[i] = c.name
	}

	return names
}

func options[T any]() func() any { return func() any { return new(T) } }

var (
	agentsSecretTable = secretTable{
		name:             "agents",
		idColumn:         "agent_id",
		label:            "agent",
		newRecord:        func() reform.Record { return &Agent{} },
		mayHoldPlaintext: "agent_type = '" + string(PMMAgentType) + "'",
		columns: []secretColumn{
			{"username", nil},
			{"password", nil},
			{"agent_password", nil},
			{"aws_options", options[AWSOptions]()},
			{"azure_options", options[AzureOptions]()},
			{"mongo_options", options[MongoDBOptions]()},
			{"mysql_options", options[MySQLOptions]()},
			{"postgresql_options", options[PostgreSQLOptions]()},
			{"valkey_options", options[ValkeyOptions]()},
		},
	}
	locationsSecretTable = secretTable{
		name:      "backup_locations",
		idColumn:  "id",
		label:     "backup location",
		newRecord: func() reform.Record { return &BackupLocation{} },
		// PMM 3.x never encrypted S3 credentials
		mayHoldPlaintext: "TRUE",
		columns:          []secretColumn{{"s3_config", options[S3LocationConfig]()}},
	}
	omBootstrapSecretsSecretTable = secretTable{
		name:      "om_bootstrap_secrets",
		idColumn:  "run_id",
		label:     "OM bootstrap secret",
		newRecord: func() reform.Record { return &OmBootstrapSecret{} },
		// encrypted on every write since the table was added
		mayHoldPlaintext: "FALSE",
		alwaysEncrypted:  true,
		columns: []secretColumn{
			{"mongodb_username", nil},
			{"mongodb_password", nil},
			{"key_file", nil},
			{"admin_username", nil},
			{"admin_password", nil},
			{"automation_username", nil},
			{"automation_password", nil},
		},
	}
	omSecretsSecretTable = secretTable{
		name:      "om_secrets",
		idColumn:  "id",
		label:     "OM secret",
		newRecord: func() reform.Record { return &OmSecret{} },
		// encrypted on every write since the table was added
		mayHoldPlaintext: "FALSE",
		alwaysEncrypted:  true,
		columns: []secretColumn{
			{"payload", nil},
		},
	}
	omStorageKeyIDsSecretTable = secretTable{
		name:      "om_storage_key_ids",
		idColumn:  "key_ref",
		label:     "OM storage key id",
		newRecord: func() reform.Record { return &OmStorageKeyID{} },
		// encrypted on every write
		mayHoldPlaintext: "FALSE",
		alwaysEncrypted:  true,
		columns: []secretColumn{
			{"access_key_id", nil},
		},
	}
	secretTables = []secretTable{
		agentsSecretTable, locationsSecretTable, omBootstrapSecretsSecretTable, omSecretsSecretTable, omStorageKeyIDsSecretTable,
	}
)

// AgentsNeedingReencryption returns IDs of agents with at least one stored
// secret that is not encrypted with the primary key in the envelope format.
// It fails when a stored secret is ciphertext the cipher cannot decrypt (see
// errUndecryptable): rewriting such a row would store the ciphertext as if it
// were the secret.
func AgentsNeedingReencryption(q *reform.Querier, cipher *encryption.Cipher) ([]string, error) {
	return needingReencryption(q, cipher, agentsSecretTable)
}

// LocationsNeedingReencryption is AgentsNeedingReencryption for backup
// locations' S3 credentials.
func LocationsNeedingReencryption(q *reform.Querier, cipher *encryption.Cipher) ([]string, error) {
	return needingReencryption(q, cipher, locationsSecretTable)
}

// OmBootstrapSecretsNeedingReencryption is AgentsNeedingReencryption for the
// run IDs of OM bootstrap secrets.
func OmBootstrapSecretsNeedingReencryption(q *reform.Querier, cipher *encryption.Cipher) ([]string, error) {
	return needingReencryption(q, cipher, omBootstrapSecretsSecretTable)
}

// OmSecretsNeedingReencryption is AgentsNeedingReencryption for the ids of OM secrets.
func OmSecretsNeedingReencryption(q *reform.Querier, cipher *encryption.Cipher) ([]string, error) {
	return needingReencryption(q, cipher, omSecretsSecretTable)
}

// OmStorageKeyIDsNeedingReencryption is AgentsNeedingReencryption for the storage keys whose access key id OM keeps.
func OmStorageKeyIDsNeedingReencryption(q *reform.Querier, cipher *encryption.Cipher) ([]string, error) {
	return needingReencryption(q, cipher, omStorageKeyIDsSecretTable)
}

func needingReencryption(q *reform.Querier, cipher *encryption.Cipher, t secretTable) ([]string, error) {
	scan, err := scanSecrets(q, cipher, t)
	if err != nil {
		return nil, err
	}
	undecryptable, _ := resolveUnknownKeys(scan.unknownKey, scan.keyReadsData)
	undecryptable = append(undecryptable, scan.undecryptable...)
	if len(undecryptable) != 0 {
		return nil, errUndecryptable(undecryptable, "")
	}

	return scan.needs, nil
}

// resolveUnknownKeys decides about ciphertext of keys the keyset does not hold,
// found in columns PMM 3.x recorded as encrypted. If the keyset reads none of
// the stored ciphertext, the key file does not match the database: restoring
// the right one fixes everything, so these values are undecryptable. If it
// reads some, it is the key PMM 3.x silently generated after the original was
// lost; no key file reads everything then, so refusing to start would only
// take PMM Server down, and these values are reported as lost instead.
func resolveUnknownKeys(unknownKey []error, keyReadsData bool) ([]error, []error) {
	if keyReadsData {
		return nil, unknownKey
	}

	return unknownKey, nil
}

// errKeyCheckMismatch reports that the key check in the settings does not
// decrypt with the key, see checkKey.
var errKeyCheckMismatch = errors.New("the key this database was set up with is required")

// lossAcceptable reports whether setting encryption.AcceptKeyLossEnvVar
// resolves every problem: it accepts values of keys the keyset does not hold
// and replaces the key check, but corrupted values stay undecryptable.
func lossAcceptable(problems []error) bool {
	for _, p := range problems {
		if !errors.Is(p, encryption.ErrUnknownKey) && !errors.Is(p, encryption.ErrLegacyUnknownKey) && !errors.Is(p, errKeyCheckMismatch) {
			return false
		}
	}

	return true
}

// ErrEncryptionKeyMismatch is returned when the encryption key cannot decrypt
// the stored data, or is missing while the database holds data encrypted with
// it. Nothing is changed, and retrying does not help until the key the data
// was encrypted with is in place.
var ErrEncryptionKeyMismatch = errors.New("encryption key does not match the database")

// keyError is a refusal to start that only the right key file resolves.
type keyError struct {
	msg string
	// err is the cause, if any
	err error
}

func (e *keyError) Error() string {
	return e.msg
}

func (e *keyError) Unwrap() error {
	return e.err
}

// Is reports the error as ErrEncryptionKeyMismatch.
func (e *keyError) Is(target error) bool {
	return target == ErrEncryptionKeyMismatch
}

// errUndecryptable explains that the key does not match the stored data.
// Its causes can be matched with errors.Is, e.g. encryption.ErrLegacyUnknownKey.
// A non-empty acceptValue is the value of encryption.AcceptKeyLossEnvVar that
// accepts the loss of the key the data was encrypted with.
func errUndecryptable(problems []error, acceptValue string) *undecryptableError {
	return &undecryptableError{problems: problems, acceptValue: acceptValue}
}

type undecryptableError struct {
	problems    []error
	acceptValue string
	// otherNodeKey is set in HA for legacy ciphertext of keys the keyset does
	// not hold: HA nodes of older PMM versions could each use their own key
	otherNodeKey bool
}

func (e *undecryptableError) Error() string {
	const shown = 10
	list := make([]string, 0, shown)
	for _, p := range e.problems[:min(len(e.problems), shown)] {
		list = append(list, p.Error())
	}
	more := ""
	if len(e.problems) > shown {
		more = fmt.Sprintf(" and %d more", len(e.problems)-shown)
	}

	msg := fmt.Sprintf("the encryption key at %s cannot decrypt stored credentials (%s%s): "+
		"the key file does not match this database, or the values are corrupted; "+
		"if the key file was replaced, restore the original one (or point %s at it) and restart — no data was changed",
		encryption.DefaultKeyPath(), strings.Join(list, "; "), more, encryption.CustomEncryptionKeyPathEnvVar)
	if e.acceptValue != "" {
		msg += fmt.Sprintf(". If the key is lost for good, set %s=%s and restart: the values it cannot decrypt are kept "+
			"in a backup file and rewritten as lost; placing the lost key at %s later makes them readable again",
			encryption.AcceptKeyLossEnvVar, e.acceptValue, encryption.LegacyBackupKeyPath(encryption.DefaultKeyPath()))
	}
	if e.otherNodeKey {
		msg += fmt.Sprintf(". HA nodes of older PMM versions could each use their own encryption key: "+
			"place the key file of the node that wrote these values at %s and restart",
			encryption.LegacyBackupKeyPath(encryption.DefaultKeyPath()))
	}

	return msg
}

func (e *undecryptableError) Unwrap() []error {
	return e.problems
}

// Is reports the error as ErrEncryptionKeyMismatch.
func (e *undecryptableError) Is(target error) bool {
	return target == ErrEncryptionKeyMismatch
}

type secretsScan struct {
	// needs lists the IDs of rows to rewrite
	needs         []string
	undecryptable []error
	// lost lists secrets whose innermost layer's key is gone; they cannot be
	// recovered by PMM and are reported, not treated as a key mismatch
	lost []error
	// unknownKey lists ciphertext of keys the keyset does not hold, in columns
	// PMM 3.x recorded as encrypted; see resolveUnknownKeys
	unknownKey []error
	// keyReadsData is set when the keyset decrypted at least one stored value
	keyReadsData bool
	// bound is set when a stored value opened as an envelope of its column, see databaseMigrated
	bound bool
	// backup holds the stored columns of rows rewritten from the pre-envelope
	// format or holding lost secrets, see writeMigrationBackup
	backup []map[string]any
}

// scanSecrets classifies the stored secrets of every row of t without
// decrypting them into the model.
func scanSecrets(q *reform.Querier, cipher *encryption.Cipher, t secretTable) (*secretsScan, error) {
	strict, err := storedLegacyEncryptedColumns(q)
	if err != nil {
		return nil, err
	}
	if t.alwaysEncrypted {
		strict = make(map[string]bool, len(t.columns))
		for _, c := range t.columns {
			strict[c.name] = true
		}
	}

	rows, err := q.Query("SELECT " + t.idColumn + ", " + t.mayHoldPlaintext + ", " + strings.Join(t.columnNames(), ", ") +
		" FROM " + t.name + " ORDER BY " + t.idColumn)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", t.name, err)
	}
	defer rows.Close() //nolint:errcheck

	scan := &secretsScan{}
	for rows.Next() {
		var id string
		var mayHoldPlaintext bool
		values := make([]sql.NullString, len(t.columns))
		dest := []any{&id, &mayHoldPlaintext}
		for i := range values {
			dest = append(dest, &values[i])
		}
		err = rows.Scan(dest...)
		if err != nil {
			return nil, fmt.Errorf("failed to read %s: %w", t.name, err)
		}

		insp := &inspector{cipher: cipher, table: t.name}
		if !mayHoldPlaintext {
			insp.strict = strict
		}
		stored := map[string]any{t.idColumn: id}
		for i, c := range t.columns {
			err = insp.column(c, values[i])
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", t.label, id, err)
			}
			stored[c.name] = storedValue(c, values[i])
		}

		scan.add(t.label, id, insp, stored)
	}

	return scan, rows.Err()
}

// add records the inspection of the row with the given ID of the table labeled label, whose columns are stored.
func (s *secretsScan) add(label, id string, insp *inspector, stored map[string]any) {
	s.keyReadsData = s.keyReadsData || insp.decrypted
	s.bound = s.bound || insp.bound
	for _, p := range insp.undecryptable {
		s.undecryptable = append(s.undecryptable, &secretError{label, id, p.column, p.err})
	}
	for _, p := range insp.unknownKey {
		s.unknownKey = append(s.unknownKey, &secretError{label, id, p.column, p.err})
	}
	if !insp.needs || len(insp.undecryptable) != 0 {
		return
	}
	// reported once, when the row is rewritten; later reads see an
	// envelope around the unrecoverable inner layer
	for _, p := range insp.lost {
		s.lost = append(s.lost, &secretError{label, id, p.column, nil})
	}
	s.needs = append(s.needs, id)
	if insp.preEnvelope || len(insp.lost) != 0 {
		s.backup = append(s.backup, stored)
	}
}

// storedValue returns a column as stored, for the migration backup: JSON
// blobs stay JSON.
func storedValue(c secretColumn, v sql.NullString) any {
	switch {
	case !v.Valid:
		return nil
	case c.options != nil && json.Valid([]byte(v.String)):
		return json.RawMessage(v.String)
	default:
		return v.String
	}
}

type columnProblem struct {
	column string
	err    error
}

// secretError is a problem with a stored secret: the column of the row with
// the ID id in the table labeled label. A lost secret has no err.
type secretError struct {
	label  string
	id     string
	column string
	err    error
}

func (e *secretError) Error() string {
	if e.err == nil {
		return e.label + " " + e.id + " " + e.column
	}

	return e.label + " " + e.id + " " + e.column + ": " + e.err.Error()
}

func (e *secretError) Unwrap() error {
	return e.err
}

// inspector classifies the stored secrets of one row without decrypting
// them into the model.
type inspector struct {
	cipher *encryption.Cipher
	// table is the row's table; with the column, it is the associated data of its secrets
	table string
	// strict holds the columns PMM 3.x recorded as encrypted: a value there
	// that looks like ciphertext of an unknown key is ciphertext, not plaintext
	strict        map[string]bool
	needs         bool
	undecryptable []columnProblem
	lost          []columnProblem
	// unknownKey holds ciphertext of keys the keyset does not hold in strict
	// columns; whether that is a key mismatch is decided across all rows
	unknownKey []columnProblem
	// decrypted is set when the keyset decrypted one of the row's values
	decrypted bool
	// bound is set when one of the row's values opened as an envelope of its column
	bound bool
	// preEnvelope is set when a secret is not in the envelope format yet:
	// the row is written by PMM before this migration existed
	preEnvelope bool
}

// value inspects one stored secret; inOptions is set for a sub-field of an
// options blob, the only fields key rotation before PMM 3.9.1 stacked layers
// on (PMM-15188).
func (i *inspector) value(column string, associatedData []byte, stored string, inOptions bool) {
	if stored == "" {
		return
	}
	if encryption.HasEnvelopePrefix(stored) && !encryption.IsEncrypted(stored) && i.strict[column] {
		// plaintext where only ciphertext is stored: a corrupted envelope
		i.undecryptable = append(i.undecryptable, columnProblem{column, encryption.ErrMalformedEnvelope})
		return
	}
	if !encryption.IsEncrypted(stored) {
		i.preEnvelope = true
	}
	insp, err := i.cipher.Inspect(stored, associatedData)
	if i.cipher.NeedsReencrypt(stored) || insp.ExtraLayers > 0 {
		i.needs = true
	}
	if insp.Decrypted {
		i.decrypted = true
	}
	if insp.Bound {
		i.bound = true
	}

	switch {
	case err == nil:
	case errors.Is(err, encryption.ErrLegacyUnknownKey) && !i.strict[column]:
		// plaintext that happens to look like ciphertext
	case errors.Is(err, encryption.ErrLegacyUnknownKey):
		i.unknownKey = append(i.unknownKey, columnProblem{column, err})
	case errors.Is(err, encryption.ErrLegacyInnerKeyLost) && !inOptions:
		// plaintext under the layer that happens to look like ciphertext,
		// e.g. a base64-encoded random secret
	case errors.Is(err, encryption.ErrLegacyInnerKeyLost):
		// the key matches; the secret was lost to stacked layers before
		i.lost = append(i.lost, columnProblem{column, err})
	case errors.Is(err, encryption.ErrUnknownKey) && i.cipher.AcceptsKeyLoss():
		// the administrator has accepted that its key is gone
		i.lost = append(i.lost, columnProblem{column, err})
	default:
		i.undecryptable = append(i.undecryptable, columnProblem{column, err})
	}
}

// column inspects a scalar secret, or the tagged secret sub-fields of an
// options blob, unmarshaled without decrypting them.
func (i *inspector) column(c secretColumn, v sql.NullString) error {
	if !v.Valid {
		return nil
	}
	if c.options == nil {
		i.value(c.name, []byte(i.table+"."+c.name), v.String, false)
		return nil
	}

	target := c.options()
	err := json.Unmarshal([]byte(v.String), target)
	if err != nil {
		return fmt.Errorf("failed to unmarshal %s: %w", c.name, err)
	}

	return applyToSecretFields(target, func(field, s string) (string, error) {
		i.value(c.name, optionAssociatedData(i.table+"."+c.name, field), s, true)
		return s, nil
	})
}
