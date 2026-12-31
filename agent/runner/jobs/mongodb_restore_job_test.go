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

package jobs

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMongoDBRestoreStartRestoreSkipsConfirmation(t *testing.T) {
	for name, pitr := range map[string]time.Time{
		"snapshot": {},
		"pitr":     time.Unix(1700000000, 0),
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			script := "#!/bin/sh\n" +
				"for a in \"$@\"; do\n" +
				"  if [ \"$a\" = \"--yes\" ]; then echo '{\"name\":\"restore-1\",\"snapshot\":\"s\"}'; exit 0; fi\n" +
				"done\n" +
				"echo 'Restore requires confirmation'\n" +
				"exit 1\n"
			require.NoError(t, os.WriteFile(filepath.Join(dir, "pbm"), []byte(script), 0o755)) //nolint:gosec
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

			j := &MongoDBRestoreJob{
				l:             logrus.NewEntry(logrus.New()),
				dbURL:         "mongodb://localhost",
				pitrTimestamp: pitr,
			}
			res, err := j.startRestore(t.Context(), "backup")
			require.NoError(t, err)
			assert.Equal(t, "restore-1", res.Name)
		})
	}
}
