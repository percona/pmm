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
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/sirupsen/logrus"

	"github.com/percona/pmm/agent/utils/templates"
	agentv1 "github.com/percona/pmm/api/agent/v1"
)

const (
	postgreSQLExecuteActionType = "postgresql-execute"
	defaultExecuteMaxRows       = 100
)

type postgresqlExecuteAction struct {
	id      string
	timeout time.Duration
	params  *agentv1.StartActionRequest_PostgreSQLExecuteParams
	dsn     string
	tmpDir  string
}

// NewPostgreSQLExecuteAction creates an Action that runs one PostgreSQL statement of any kind.
func NewPostgreSQLExecuteAction(id string, timeout time.Duration, params *agentv1.StartActionRequest_PostgreSQLExecuteParams, tempDir string) (Action, error) {
	err := checkSingleStatement(params.Statement)
	if err != nil {
		return nil, err
	}
	if params.ReadOnly && params.Autocommit {
		return nil, errors.New("read_only and autocommit are mutually exclusive")
	}

	tmpDir := filepath.Join(tempDir, postgreSQLExecuteActionType, id)
	dsn, err := templates.RenderDSN(params.Dsn, params.TlsFiles, tmpDir)
	if err != nil {
		return nil, err
	}

	return &postgresqlExecuteAction{
		id:      id,
		timeout: timeout,
		params:  params,
		dsn:     dsn,
		tmpDir:  tmpDir,
	}, nil
}

// ID returns an Action ID.
func (a *postgresqlExecuteAction) ID() string {
	return a.id
}

// Timeout returns Action timeout.
func (a *postgresqlExecuteAction) Timeout() time.Duration {
	return a.timeout
}

// Type returns an Action type.
func (a *postgresqlExecuteAction) Type() string {
	return postgreSQLExecuteActionType
}

// DSN returns the DSN for the Action.
func (a *postgresqlExecuteAction) DSN() string {
	return a.dsn
}

// Run runs an Action and returns output and error.
func (a *postgresqlExecuteAction) Run(ctx context.Context) ([]byte, error) {
	defer templates.CleanupTempDir(a.tmpDir, logrus.WithField("component", postgreSQLExecuteActionType))

	connector, err := pq.NewConnector(a.dsn)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(connector)
	defer db.Close() //nolint:errcheck

	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close() //nolint:errcheck

	var res *agentv1.PostgreSQLExecuteResult
	// The driver connection gives the statement's command tag, which database/sql hides once a statement returns rows.
	err = conn.Raw(func(dc any) error {
		c, ok := dc.(interface {
			driver.ExecerContext
			driver.QueryerContext
		})
		if !ok {
			return fmt.Errorf("unexpected driver connection %T", dc)
		}
		var runErr error
		res, runErr = a.run(ctx, c)
		return runErr
	})
	if err != nil {
		return nil, err
	}
	return json.Marshal(res)
}

func (a *postgresqlExecuteAction) run(ctx context.Context, c interface {
	driver.ExecerContext
	driver.QueryerContext
},
) (*agentv1.PostgreSQLExecuteResult, error) {
	exec := func(q string) error {
		_, err := c.ExecContext(ctx, q, nil)
		return err
	}

	if t := a.params.StatementTimeout.AsDuration(); t > 0 {
		err := exec("SET statement_timeout = " + strconv.FormatInt(t.Milliseconds(), 10))
		if err != nil {
			return nil, err
		}
	}

	if !a.params.Autocommit {
		begin := "BEGIN"
		if a.params.ReadOnly {
			begin = "BEGIN READ ONLY"
		}
		err := exec(begin)
		if err != nil {
			return nil, err
		}
	}

	res, err := a.query(ctx, c)
	if a.params.Autocommit {
		return res, err
	}
	if err != nil {
		_ = exec("ROLLBACK")
		return nil, err
	}
	err = exec("COMMIT")
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (a *postgresqlExecuteAction) query(ctx context.Context, c driver.QueryerContext) (*agentv1.PostgreSQLExecuteResult, error) {
	args := make([]driver.NamedValue, len(a.params.Args))
	for i, v := range a.params.Args {
		args[i] = driver.NamedValue{Ordinal: i + 1, Value: v}
	}

	rows, err := c.QueryContext(ctx, a.params.Statement, args)
	if err != nil {
		return nil, err
	}

	maxRows := int(a.params.MaxRows)
	if maxRows == 0 {
		maxRows = defaultExecuteMaxRows
	}
	res, err := readRows(rows, maxRows)
	// Close reads up to the command tag; it must run once only, as lib/pq's Close is not idempotent.
	if cerr := rows.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	if r, ok := rows.(interface{ Result() driver.Result }); ok {
		// Statements without a row count (CREATE, SET) have none, which reads as 0.
		res.RowsAffected, _ = r.Result().RowsAffected()
	}
	return res, nil
}

func readRows(rows driver.Rows, maxRows int) (*agentv1.PostgreSQLExecuteResult, error) {
	res := &agentv1.PostgreSQLExecuteResult{}
	columns := rows.Columns()
	if len(columns) == 0 {
		return res, nil
	}
	res.Columns = columns
	dest := make([]driver.Value, len(columns))
	for {
		err := rows.Next(dest)
		if errors.Is(err, io.EOF) {
			return res, nil
		}
		if err != nil {
			return nil, err
		}
		if len(res.Rows) == maxRows {
			res.Truncated = true
			return res, nil
		}
		row := make([]any, len(dest))
		for i, v := range dest {
			row[i] = jsonValue(v)
		}
		res.Rows = append(res.Rows, row)
	}
}

// jsonValue makes a driver value encodable as a JSON scalar.
func jsonValue(v driver.Value) any {
	switch v := v.(type) {
	case []byte:
		return string(v)
	case time.Time:
		return v.Format(time.RFC3339Nano)
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return strconv.FormatFloat(v, 'g', -1, 64)
		}
		return v
	default:
		return v
	}
}

// checkSingleStatement rejects text that holds more than one statement, which the simple query protocol would run
// one after the other; it follows PostgreSQL's lexical rules for quotes and comments.
func checkSingleStatement(q string) error {
	var statements int
	inStatement := false
	for i := 0; i < len(q); i++ {
		c := q[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f':
			continue
		case c == '-' && strings.HasPrefix(q[i:], "--"):
			if n := strings.IndexByte(q[i:], '\n'); n >= 0 {
				i += n
			} else {
				i = len(q)
			}
			continue
		case c == '/' && strings.HasPrefix(q[i:], "/*"):
			i = skipBlockComment(q, i)
			continue
		case c == ';':
			inStatement = false
			continue
		}

		if !inStatement {
			inStatement = true
			statements++
			if statements > 1 {
				return errors.New("multiple statements are not allowed")
			}
		}
		switch {
		case c == '\'':
			escapes := i > 0 && (q[i-1] == 'E' || q[i-1] == 'e') && (i < 2 || !isIdentChar(q[i-2]))
			i = skipQuoted(q, i, '\'', escapes)
		case c == '"':
			i = skipQuoted(q, i, '"', false)
		case c == '$' && (i == 0 || !isIdentChar(q[i-1])):
			i = skipDollarQuoted(q, i)
		}
	}
	if statements == 0 {
		return errors.New("empty statement")
	}
	return nil
}

func isIdentChar(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// skipQuoted returns the index of the closing quote of the literal or identifier opened at i.
func skipQuoted(q string, i int, quote byte, backslashEscapes bool) int {
	for i++; i < len(q); i++ {
		switch q[i] {
		case '\\':
			if backslashEscapes {
				i++
			}
		case quote:
			if i+1 < len(q) && q[i+1] == quote {
				i++
				continue
			}
			return i
		}
	}
	return len(q)
}

// skipBlockComment returns the index of the end of the (possibly nested) comment opened at i.
func skipBlockComment(q string, i int) int {
	depth := 0
	for ; i < len(q)-1; i++ {
		switch q[i : i+2] {
		case "/*":
			depth++
			i++
		case "*/":
			depth--
			i++
			if depth == 0 {
				return i
			}
		}
	}
	return len(q)
}

// skipDollarQuoted returns the index of the end of the dollar-quoted string opened at i, or i for a parameter like $1.
func skipDollarQuoted(q string, i int) int {
	j := i + 1
	for j < len(q) && q[j] != '$' {
		if c := q[j]; !isIdentChar(c) || j == i+1 && c >= '0' && c <= '9' {
			return i
		}
		j++
	}
	if j == len(q) {
		return i
	}
	tag := q[i : j+1]
	if n := strings.Index(q[j+1:], tag); n >= 0 {
		return j + n + len(tag)
	}
	return len(q)
}

func (a *postgresqlExecuteAction) sealed() {}
