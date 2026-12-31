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
	"bufio"
	"database/sql"
	"database/sql/driver"
	"encoding/binary"
	"io"
	"net"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lib/pq"
	"github.com/lib/pq/pqerror"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/encryption"
)

const standbyError = "PostgreSQL is a standby, not a primary: driver: bad connection"

// fakePostgreSQL is a PostgreSQL server without a schema. A connection keeps the role that the server had when it was opened.
type fakePostgreSQL struct {
	addr    string
	standby atomic.Bool
	// inHotStandby is the in_hot_standby parameter reported to new clients, if not empty.
	inHotStandby string
	// failRecoveryCheck makes pg_is_in_recovery() fail.
	failRecoveryCheck bool
}

func (s *fakePostgreSQL) start(t *testing.T) *sql.DB {
	t.Helper()

	lis, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = lis.Close() })
	s.addr = lis.Addr().String()

	go func() {
		for {
			conn, err := lis.Accept()
			if err != nil {
				return
			}
			go s.serve(conn, s.standby.Load())
		}
	}()

	db, err := models.OpenDB(models.SetupDBParams{Address: s.addr, Username: "pmm-managed"})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	return db
}

func (s *fakePostgreSQL) serve(conn net.Conn, standby bool) {
	defer func() { _ = conn.Close() }()

	r := bufio.NewReader(conn)
	_, err := readBody(r)
	if err != nil {
		return
	}

	greeting := message('R', "\x00\x00\x00\x00")
	if s.inHotStandby != "" {
		greeting += message('S', "in_hot_standby\x00"+s.inHotStandby+"\x00")
	}
	_, err = io.WriteString(conn, greeting+message('Z', "I"))
	if err != nil {
		return
	}

	for {
		kind, err := r.ReadByte()
		if err != nil {
			return
		}
		body, err := readBody(r)
		if err != nil {
			return
		}
		_, err = io.WriteString(conn, s.reply(kind, body, standby))
		if err != nil {
			return
		}
	}
}

// reply answers a query without parameters by its text, and "false" to any query with one parameter.
func (s *fakePostgreSQL) reply(kind byte, body string, standby bool) string {
	switch kind {
	case 'Q':
		return s.replyQuery(body, standby)
	case 'P':
		return message('1', "")
	case 'D':
		return message('t', "\x00\x01\x00\x00\x00\x19") + rowDescription("\x00\x00\x00\x10")
	case 'B':
		return message('2', "")
	case 'E':
		return dataRow("f") + message('C', "SELECT 1\x00")
	case 'S':
		return message('Z', "I")
	default:
		return ""
	}
}

func (s *fakePostgreSQL) replyQuery(query string, standby bool) string {
	switch {
	case strings.Contains(query, "pg_is_in_recovery") && s.failRecoveryCheck:
		return errorResponse(pqerror.InsufficientPrivilege, "permission denied")
	case strings.Contains(query, "pg_is_in_recovery"):
		value := "f"
		if standby {
			value = "t"
		}
		return rowDescription("\x00\x00\x00\x10") + dataRow(value) + message('C', "SELECT 1\x00") + message('Z', "I")
	case strings.Contains(query, "version()"):
		return rowDescription("\x00\x00\x00\x19") + dataRow("PostgreSQL 17.6") + message('C', "SELECT 1\x00") + message('Z', "I")
	case strings.HasPrefix(query, "BEGIN") && standby:
		return errorResponse(pqerror.FeatureNotSupported, "cannot set transaction read-write mode during recovery")
	case strings.HasPrefix(query, "BEGIN"):
		return message('C', "BEGIN\x00") + message('Z', "T")
	case strings.HasPrefix(query, "ROLLBACK"):
		return message('C', "ROLLBACK\x00") + message('Z', "I")
	default:
		return errorResponse(pqerror.UndefinedTable, "relation does not exist")
	}
}

func readBody(r io.Reader) (string, error) {
	var size uint32
	err := binary.Read(r, binary.BigEndian, &size)
	if err != nil {
		return "", err
	}
	body := make([]byte, size-4)
	_, err = io.ReadFull(r, body)

	return string(body), err
}

func message(kind byte, body string) string {
	return string(binary.BigEndian.AppendUint32([]byte{kind}, uint32(len(body)+4))) + body
}

// rowDescription describes a row with one text-format column of the given type OID.
func rowDescription(oid string) string {
	return message('T', "\x00\x01c\x00\x00\x00\x00\x00\x00\x00"+oid+"\xff\xff\xff\xff\xff\xff\x00\x00")
}

func dataRow(value string) string {
	return message('D', "\x00\x01"+string(binary.BigEndian.AppendUint32(nil, uint32(len(value))))+value)
}

func errorResponse(code pqerror.Code, text string) string {
	return message('E', "SERROR\x00C"+string(code)+"\x00M"+text+"\x00\x00") + message('Z', "I")
}

func TestOpenDBAcceptsOnlyPrimary(t *testing.T) {
	t.Parallel()

	t.Run("standby is refused until it becomes primary", func(t *testing.T) {
		t.Parallel()

		var server fakePostgreSQL
		server.standby.Store(true)
		db := server.start(t)

		_, err := db.BeginTx(t.Context(), nil)
		require.ErrorIs(t, err, driver.ErrBadConn)
		require.EqualError(t, err, standbyError)

		server.standby.Store(false)
		tx, err := db.BeginTx(t.Context(), nil)
		require.NoError(t, err)
		require.NoError(t, tx.Rollback())
	})

	// PgBouncer keeps reporting the in_hot_standby value it saw first, also after a promotion.
	t.Run("primary with a stale in_hot_standby is accepted", func(t *testing.T) {
		t.Parallel()

		server := fakePostgreSQL{inHotStandby: "on"}
		tx, err := server.start(t).BeginTx(t.Context(), nil)
		require.NoError(t, err)
		require.NoError(t, tx.Rollback())
	})

	t.Run("failed check is returned", func(t *testing.T) {
		t.Parallel()

		server := fakePostgreSQL{failRecoveryCheck: true}
		_, err := server.start(t).BeginTx(t.Context(), nil)
		var pqErr *pq.Error
		require.ErrorAs(t, err, &pqErr)
		assert.Equal(t, pqerror.InsufficientPrivilege, pqErr.Code)
	})
}

func TestSetupDBRefusesStandby(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "encryption.key")
	t.Setenv(encryption.CustomEncryptionKeyPathEnvVar, keyPath)

	var server fakePostgreSQL
	server.standby.Store(true)
	db := server.start(t)

	_, err := models.SetupDB(t.Context(), db, models.SetupDBParams{Address: server.addr, Username: "pmm-managed", HANodeID: "pmm-ha-0"})
	require.EqualError(t, err, standbyError)
	assert.NoFileExists(t, keyPath)
}
