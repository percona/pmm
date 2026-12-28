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

package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/sirupsen/logrus"

	"github.com/percona/pmm/managed/utils/env"
	"github.com/percona/pmm/managed/utils/secrets"
)

// runSecrets resolves every credential to a file under secrets.Dir before supervisord starts the programs.
func runSecrets() error {
	resolved, err := secrets.Prepare(secrets.OptionsFromEnv())
	if err != nil {
		return err
	}
	for _, r := range resolved {
		logrus.Infof("Credential %s: %s.", r.Name, r.Source)
		switch {
		case r.Kept:
			logrus.Warnf("Credential %s: %s has leading or trailing whitespace, so it stays in the environment, "+
				"where Grafana reads it as written. Don't move this key to a file, because a file can't keep the whitespace.", r.Name, r.Var)
		case r.Padded:
			logrus.Warnf("Credential %s: %s has leading or trailing whitespace, which PMM Server removed from the password. "+
				"Remove the whitespace from the variable.", r.Name, r.Var)
		}
		if r.Ignored != "" {
			logrus.Warnf("Credential %s: %s and %s have different values. PMM Server uses %s. "+
				"Remove %s, or set it to the same value.", r.Name, r.Ignored, r.Var, r.Var, r.Ignored)
		}
		if r.Dropped != "" {
			logrus.Warnf("Credential %s: %s has a password but no username. VictoriaMetrics uses a password only together "+
				"with a username, so PMM Server drops it. Remove the password from %s, or add the username.", r.Name, r.Dropped, r.Dropped)
		}
	}
	// An unset or invalid value is false; the environment parser reports an invalid one.
	return checkOtelPasswords(resolved, !env.GetBool("PMM_DISABLE_BUILTIN_CLICKHOUSE"), env.GetBool("PMM_ENABLE_OTEL"))
}

// checkOtelPasswords refuses OTEL passwords that the ClickHouse in use can't have or must not keep.
func checkOtelPasswords(resolved []secrets.Resolved, builtIn, enableOtel bool) error {
	for _, r := range resolved {
		if r.Name != secrets.ClickHouseOtelWriterPassword && r.Name != secrets.ClickHouseOtelReaderPassword {
			continue
		}
		isDefault := r.Source == secrets.SourceDefault
		if builtIn && !isDefault {
			// The built-in users have fixed passwords, so another one would only lock PMM out.
			return fmt.Errorf("credential %s: the built-in ClickHouse accepts only the default password", r.Name)
		}
		if !builtIn && enableOtel && isDefault {
			// The defaults equal the user names, and other hosts can reach an external ClickHouse.
			return errors.New("PMM_ENABLE_OTEL: an external ClickHouse needs both OTEL passwords: " +
				"set PMM_CLICKHOUSE_OTEL_WRITER_PASSWORD and PMM_CLICKHOUSE_OTEL_READER_PASSWORD, or their _FILE variables")
		}
	}
	return nil
}

// runVMURL prints PMM_VM_URL without the password for the entrypoint to export, and refuses a URL that doesn't parse.
func runVMURL() error {
	u, err := secrets.URLWithoutPassword(os.Getenv(secrets.VMURLEnvVar))
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(os.Stdout, u)
	return err
}
