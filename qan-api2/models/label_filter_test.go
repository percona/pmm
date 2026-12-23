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
	"database/sql/driver"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
)

// sqlRecorder is a failingConn that keeps the last query.
type sqlRecorder struct {
	failingConn

	query string
}

func (r *sqlRecorder) Connect(context.Context) (driver.Conn, error) { return r, nil }
func (r *sqlRecorder) Driver() driver.Driver                        { return nil }

func (r *sqlRecorder) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	r.query = query
	return r.failingConn.QueryContext(ctx, query, args)
}

// TestCustomLabelsMustAllMatch pins that several custom labels narrow a query together, as they do in the report.
func TestCustomLabelsMustAllMatch(t *testing.T) {
	t.Parallel()

	const from, to = int64(1750322640), int64(1750322640 + 3600)
	labels := map[string][]string{"team": {"a", "b"}, "tier": {"gold"}}

	// The recorder fails every query: only the SQL text matters here.
	for name, run := range map[string]func(context.Context, *sqlx.DB){
		"Metrics.Get": func(ctx context.Context, db *sqlx.DB) {
			m := NewMetrics(db)
			_, _ = m.Get(ctx, from, to, "id", "queryid", nil, labels, false)
		},
		"Metrics.SelectSparklines": func(ctx context.Context, db *sqlx.DB) {
			m := NewMetrics(db)
			_, _ = m.SelectSparklines(ctx, from, to, "id", "queryid", nil, labels)
		},
		"Metrics.SelectQueryExamples": func(ctx context.Context, db *sqlx.DB) {
			m := NewMetrics(db)
			_, _ = m.SelectQueryExamples(ctx, time.Unix(from, 0), time.Unix(to, 0), "id", "queryid", 1, nil, labels)
		},
		"Metrics.SelectHistogram": func(ctx context.Context, db *sqlx.DB) {
			m := NewMetrics(db)
			_, _ = m.SelectHistogram(ctx, from, to, nil, labels, "id")
		},
		"Metrics.GetSelectedQueryMetadata": func(ctx context.Context, db *sqlx.DB) {
			m := NewMetrics(db)
			_, _ = m.GetSelectedQueryMetadata(ctx, from, to, "id", "queryid", nil, labels, false)
		},
		"Reporter.SelectSparklines": func(ctx context.Context, db *sqlx.DB) {
			r := NewReporter(db)
			_, _ = r.SelectSparklines(ctx, "id", from, to, nil, labels, "queryid", "load", false)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			recorder := &sqlRecorder{}
			db := sqlx.NewDb(sql.OpenDB(recorder), "clickhouse")
			t.Cleanup(func() { _ = db.Close() })

			run(rowsErrCtx(t), db)
			assert.Regexp(t, `has\(\['a', 'b'\], labels\.value\[indexOf\(labels\.key, 'team'\)\]\)\s+AND\s+`+
				`has\(\['gold'\], labels\.value\[indexOf\(labels\.key, 'tier'\)\]\)`, recorder.query)
		})
	}
}
