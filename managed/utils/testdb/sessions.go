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

package testdb

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"regexp"
	"sync"
)

// maxKept is how many sessions of one database are kept at most: PostgreSQL allows 100 in all.
const maxKept = 5

// discardAll does what ROLLBACK and DISCARD ALL do but for DEALLOCATE ALL and DISCARD PLANS, to keep the prepared statements.
const discardAll = "ROLLBACK; CLOSE ALL; SET SESSION AUTHORIZATION DEFAULT; RESET ALL; UNLISTEN *; " +
	"SELECT pg_advisory_unlock_all(); DISCARD TEMP; DISCARD SEQUENCES"

// changesSchema matches the statements that may change the schema; a match too many costs time only.
var changesSchema = regexp.MustCompile(`(?is)\b(ALTER|CREATE|DROP)\b|\bSELECT\b.*\bINTO\b`)

// errInProgress has the text of the error of lib/pq, which misses the open rows of queries with arguments.
var errInProgress = errors.New("pq: there is already a query being processed on this connection")

// session is what database/sql uses of a connection of lib/pq.
type session interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.QueryerContext
	driver.NamedValueChecker
	driver.Pinger
	driver.SessionResetter
	driver.Validator
}

// statement is what keptSession uses of a prepared statement of lib/pq.
type statement interface {
	driver.Stmt
	driver.StmtExecContext
	driver.StmtQueryContext
}

// rows is what database/sql uses of the rows of lib/pq.
type rows interface {
	driver.Rows
	driver.RowsNextResultSet
	driver.RowsColumnTypeScanType
	driver.RowsColumnTypeDatabaseTypeName
	driver.RowsColumnTypeLength
	driver.RowsColumnTypePrecisionScale
}

// sessions keeps the PostgreSQL sessions that a test closes for the next one, with their prepared statements, as reading the
// catalog and planning the same queries again takes longer than running them.
type sessions struct {
	driver.Connector

	mu   sync.Mutex
	idle []*keptSession
	// schemaChanges counts the statements that may have changed the schema.
	schemaChanges int
}

// Connect returns a kept session, or a new one.
func (s *sessions) Connect(ctx context.Context) (driver.Conn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if last := len(s.idle) - 1; last >= 0 {
		kept := s.idle[last]
		s.idle = s.idle[:last]
		return kept, nil
	}
	conn, err := s.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	opened, ok := conn.(session)
	if !ok {
		return nil, fmt.Errorf("unexpected connection type %T", conn)
	}
	return &keptSession{session: opened, sessions: s, prepared: make(map[string]statement)}, nil
}

// kept returns how many sessions no test uses.
func (s *sessions) kept() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.idle)
}

// close ends the sessions that no test uses.
func (s *sessions) close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, kept := range s.idle {
		err := kept.session.Close()
		if err != nil {
			return err
		}
	}
	s.idle = nil
	return nil
}

// schemaChanged notes that a statement may have changed the schema.
func (s *sessions) schemaChanged() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.schemaChanges++
}

// changes returns how many statements may have changed the schema.
func (s *sessions) changes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.schemaChanges
}

// keptSession prepares each query with arguments once, goes back to the kept sessions when it is closed, and refuses
// queries while rows are open, which lib/pq does not always do, and after a canceled one, as lib/pq does without preparing.
type keptSession struct {
	session

	sessions *sessions
	// prepared are the statements by query; PostgreSQL may run them with generic plans, unlike in PMM, as
	// plan_cache_mode = force_custom_plan takes a tenth more time.
	prepared map[string]statement
	// schemaChanges is what sessions had counted when the statements were prepared.
	schemaChanges int
	// rowsOpen tells that the rows of a query are not closed.
	rowsOpen bool
	// canceled tells that the context of a prepared statement ended while it ran.
	canceled bool
}

// check returns why the session cannot run a query.
func (c *keptSession) check() error {
	if c.canceled {
		return driver.ErrBadConn
	}
	if c.rowsOpen {
		return errInProgress
	}
	return nil
}

// QueryContext runs a query, one with arguments as a prepared statement.
func (c *keptSession) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	err := c.check()
	if err != nil {
		return nil, err
	}
	var result driver.Rows
	if len(args) == 0 {
		c.noteSchemaChange(query)
		result, err = c.session.QueryContext(ctx, query, nil)
	} else {
		var prepared statement
		prepared, err = c.prepare(ctx, query)
		if err != nil {
			return nil, err
		}
		result, err = prepared.QueryContext(ctx, args)
	}
	if err != nil {
		c.canceled = ctx.Err() != nil
		return nil, err
	}
	opened, ok := result.(rows)
	if !ok {
		return nil, fmt.Errorf("unexpected rows type %T", result)
	}
	c.rowsOpen = true
	return &keptRows{rows: opened, ctx: ctx, session: c}, nil
}

// ExecContext runs a statement, one with arguments as a prepared statement.
func (c *keptSession) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	err := c.check()
	if err != nil {
		return nil, err
	}
	if len(args) == 0 {
		c.noteSchemaChange(query)
		return c.session.ExecContext(ctx, query, nil)
	}
	prepared, err := c.prepare(ctx, query)
	if err != nil {
		return nil, err
	}
	result, err := prepared.ExecContext(ctx, args)
	c.canceled = ctx.Err() != nil
	return result, err
}

// PrepareContext prepares a statement for a test, which closes it.
func (c *keptSession) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	if c.canceled {
		return nil, driver.ErrBadConn
	}
	c.noteSchemaChange(query)
	return c.session.PrepareContext(ctx, query)
}

// BeginTx starts a transaction that fails to commit after a canceled statement.
func (c *keptSession) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if c.canceled {
		return nil, driver.ErrBadConn
	}
	tx, err := c.session.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &keptTx{Tx: tx, session: c}, nil
}

// Ping fails after a canceled statement.
func (c *keptSession) Ping(ctx context.Context) error {
	if c.canceled {
		return driver.ErrBadConn
	}
	return c.session.Ping(ctx)
}

// ResetSession fails after a canceled statement.
func (c *keptSession) ResetSession(ctx context.Context) error {
	if c.canceled {
		return driver.ErrBadConn
	}
	return c.session.ResetSession(ctx)
}

// IsValid returns whether database/sql may use the session again.
func (c *keptSession) IsValid() bool {
	return !c.canceled && c.session.IsValid()
}

// noteSchemaChange counts a statement that may change the schema.
func (c *keptSession) noteSchemaChange(query string) {
	if changesSchema.MatchString(query) {
		c.sessions.schemaChanged()
	}
}

// prepare returns the prepared statement of a query.
func (c *keptSession) prepare(ctx context.Context, query string) (statement, error) { //nolint:ireturn
	changes := c.sessions.changes()
	if c.schemaChanges != changes {
		for _, prepared := range c.prepared {
			err := prepared.Close()
			if err != nil {
				return nil, err
			}
		}
		clear(c.prepared)
		c.schemaChanges = changes
	}
	if c.prepared[query] != nil {
		return c.prepared[query], nil
	}
	c.noteSchemaChange(query)
	stmt, err := c.session.PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	prepared, ok := stmt.(statement)
	if !ok {
		return nil, fmt.Errorf("unexpected statement type %T", stmt)
	}
	c.prepared[query] = prepared
	return prepared, nil
}

// Close keeps the session in the state of a new one, or ends it when it is broken.
func (c *keptSession) Close() error {
	if !c.IsValid() || c.rowsOpen {
		return c.session.Close()
	}
	_, err := c.session.ExecContext(context.Background(), discardAll, nil)
	if err != nil {
		return c.session.Close()
	}
	c.sessions.mu.Lock()
	defer c.sessions.mu.Unlock()
	if len(c.sessions.idle) == maxKept {
		return c.session.Close()
	}
	c.sessions.idle = append(c.sessions.idle, c)
	return nil
}

// keptRows are the rows of a query, during which its session runs no other.
type keptRows struct {
	rows

	ctx     context.Context //nolint:containedctx
	session *keptSession
}

// Close lets the session run other queries, unless the context of this one ended before.
func (r *keptRows) Close() error {
	err := r.rows.Close()
	if r.session.rowsOpen {
		r.session.canceled = r.ctx.Err() != nil
	}
	r.session.rowsOpen = false
	return err
}

// keptTx is a transaction of a session.
type keptTx struct {
	driver.Tx

	session *keptSession
}

// Commit rolls the transaction back and fails after a canceled statement.
func (t *keptTx) Commit() error {
	if t.session.canceled {
		return t.Rollback()
	}
	return t.Tx.Commit()
}

// Rollback fails after a canceled statement, too.
func (t *keptTx) Rollback() error {
	err := t.Tx.Rollback()
	if t.session.canceled {
		return driver.ErrBadConn
	}
	return err
}
