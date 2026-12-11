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

package dump

import (
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"
)

func TestPMMDumpCredentials(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		params Params
		want   []string
	}{
		{
			name:   "cookie",
			params: Params{Cookie: "session"},
			want:   []string{"PMM_COOKIE=session"},
		},
		{
			name:   "token",
			params: Params{Token: "glsa_token"},
			want:   []string{"PMM_TOKEN=glsa_token"},
		},
		{
			name:   "basic auth",
			params: Params{User: "admin", Password: "secret"},
			want:   []string{"PMM_USER=admin", "PMM_PASS=secret"},
		},
		{
			name:   "encryption",
			params: Params{Cookie: "session", EnableEncryption: true, EncryptionPassword: "Password1!"},
			want:   []string{"PMM_COOKIE=session", "PMM_DUMP_PASS=Password1!"},
		},
		{
			name:   "password without encryption",
			params: Params{Cookie: "session", EncryptionPassword: "Password1!"},
			want:   []string{"PMM_COOKIE=session"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, pmmDumpCredentials(&tc.params))
		})
	}
}

func TestPersistLogs(t *testing.T) {
	t.Parallel()

	const logs = "INF Exporting\nINF Password: Password1!\n"

	for _, tc := range []struct {
		name     string
		password string
		want     []string
	}{
		{
			name:     "hides the encryption password",
			password: "Password1!",
			want:     []string{"INF Exporting", "INF Password: ***"},
		},
		{
			name: "keeps logs of an unencrypted dump",
			want: []string{"INF Exporting", "INF Password: Password1!"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			sqlDB, mock, err := sqlmock.New()
			require.NoError(t, err)
			t.Cleanup(func() {
				require.NoError(t, mock.ExpectationsWereMet())
				mock.ExpectClose()
				require.NoError(t, sqlDB.Close())
			})
			for i, line := range tc.want {
				mock.ExpectExec(`INSERT INTO "dump_logs"`).
					WithArgs("dump-id", uint32(i), line, false).
					WillReturnResult(sqlmock.NewResult(0, 1))
			}
			mock.ExpectExec(`INSERT INTO "dump_logs"`).
				WithArgs("dump-id", uint32(len(tc.want)), "", true).
				WillReturnResult(sqlmock.NewResult(0, 1))

			s := New(reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf)), nil)

			require.NoError(t, s.persistLogs("dump-id", strings.NewReader(logs), tc.password))
		})
	}
}

func Test_getDumpFilePath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		id        string
		encrypted bool
		want      string
	}{
		{
			name:      "Usual dump",
			id:        "123456789",
			encrypted: false,
			want:      dumpsDir + "/123456789.tar.gz",
		},
		{
			name:      "Encrypted dump",
			id:        "123456789",
			encrypted: true,
			want:      dumpsDir + "/123456789.tar.gz.enc",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := getDumpFilePath(tt.id, tt.encrypted); got != tt.want {
				t.Errorf("getDumpFilePath() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPMMDumpCommand(t *testing.T) {
	t.Parallel()

	const (
		vmURL = "http://vmuser:q7v-secret@vmauth:8427/"
		chURL = "tcp://default:c8h-secret@127.0.0.1:9000/pmm"
	)
	urls := &URLs{ClickhouseURL: chURL, VMURL: vmURL}
	params := &Params{ExportQAN: true, Cookie: "c9k-session", EnableEncryption: true, EncryptionPassword: "p4s-Secret!"}
	cmd := pmmDumpCommand(t.Context(), urls, "d1", []string{"pmm-server-postgresql"}, params)

	assert.Contains(t, cmd.Env, "PMM_DUMP_VICTORIA_METRICS_URL="+vmURL)
	assert.Contains(t, cmd.Env, "PMM_DUMP_CLICK_HOUSE_URL="+chURL)
	assert.Contains(t, cmd.Env, "PMM_COOKIE=c9k-session")
	assert.Contains(t, cmd.Env, "PMM_DUMP_PASS=p4s-Secret!")
	assert.Contains(t, cmd.Args, "--instance=pmm-server-postgresql")
	assert.Contains(t, cmd.Args, "--dump-qan")
	assert.Contains(t, cmd.Args, "--encryption")
	assert.Contains(t, cmd.Args, "--no-just-key")
	for _, arg := range cmd.Args {
		assert.NotContains(t, arg, "victoria-metrics-url")
		assert.NotContains(t, arg, "q7v-secret")
		assert.NotContains(t, arg, "click-house-url")
		assert.NotContains(t, arg, "c8h-secret")
		assert.NotContains(t, arg, "c9k-session")
		assert.NotContains(t, arg, "p4s-Secret!")
	}
}
