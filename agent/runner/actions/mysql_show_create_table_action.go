// Copyright (C) 2023 Percona LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//  http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package actions

import (
	"context"
	"errors"
	"time"

	"github.com/percona/pmm/agent/tlshelpers"
	agentv1 "github.com/percona/pmm/api/agent/v1"
	"github.com/percona/pmm/utils/sqlrows"
)

var errNoTableDefinition = errors.New("SHOW CREATE TABLE returned no definition")

type mysqlShowCreateTableAction struct {
	id      string
	timeout time.Duration
	params  *agentv1.StartActionRequest_MySQLShowCreateTableParams
}

// NewMySQLShowCreateTableAction creates MySQL SHOW CREATE TABLE Action.
// This is an Action that can run `SHOW CREATE TABLE` command on MySQL service with given DSN.
func NewMySQLShowCreateTableAction(id string, timeout time.Duration, params *agentv1.StartActionRequest_MySQLShowCreateTableParams) Action {
	return &mysqlShowCreateTableAction{
		id:      id,
		timeout: timeout,
		params:  params,
	}
}

// ID returns an Action ID.
func (a *mysqlShowCreateTableAction) ID() string {
	return a.id
}

// Timeout returns Action timeout.
func (a *mysqlShowCreateTableAction) Timeout() time.Duration {
	return a.timeout
}

// Type returns an Action type.
func (a *mysqlShowCreateTableAction) Type() string {
	return "mysql-show-create-table"
}

// DSN returns a DSN for the Action.
func (a *mysqlShowCreateTableAction) DSN() string {
	return a.params.Dsn
}

// Run runs an Action and returns output and error.
func (a *mysqlShowCreateTableAction) Run(ctx context.Context) ([]byte, error) {
	db, err := mysqlOpen(a.params.Dsn, a.params.TlsFiles, a.params.TlsSkipVerify)
	if err != nil {
		return nil, err
	}
	defer db.Close() //nolint:errcheck
	defer tlshelpers.DeregisterMySQLCerts()

	rows, err := db.QueryContext(ctx, prepareQueryWithDatabaseTableName("SHOW /* pmm-agent */ CREATE TABLE", a.params.Table))
	if err != nil {
		return nil, err
	}
	columns, dataRows, err := sqlrows.ReadRows(rows)
	if err != nil {
		return nil, err
	}
	// The definition is the second column of a table's two and of a view's four.
	if len(columns) < 2 || len(dataRows) == 0 {
		return nil, errNoTableDefinition
	}
	definition, ok := dataRows[0][1].(string)
	if !ok {
		return nil, errNoTableDefinition
	}
	return []byte(definition), nil
}

func (a *mysqlShowCreateTableAction) sealed() {}
