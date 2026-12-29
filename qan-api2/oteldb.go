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
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	clickhouse "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/sirupsen/logrus"

	"github.com/percona/pmm/qan-api2/migrations"
)

const otelSetupRetryInterval = time.Minute

// setupOtelDB creates db when it is missing and applies its migrations. The DSN is the one of the QAN database.
func setupOtelDB(ctx context.Context, dsn string, db replicatedDB, isCluster bool, clusterName string, nodes []chNode) error {
	u, err := url.Parse(dsn)
	if err != nil {
		return err
	}
	u.Path = "/" + db.name
	dsn = u.String()

	// Creating an existing database would need the right to create one, and an answer from every node.
	conn, err := connect(ctx, dsn)
	exception, ok := errors.AsType[*clickhouse.Exception](err)
	switch {
	case ok && exception.Code == databaseNotExistErrorCode:
		err = createDB(ctx, dsn, db, clusterName, nodes)
		if err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		if len(nodes) > 0 {
			// The migrations would mark the database as PMM's, and then a repair could drop it.
			err = checkOwner(ctx, conn, db)
		}
		conn.Close() //nolint:errcheck,gosec
		if err != nil {
			return fmt.Errorf("%s: %w", db.name, err)
		}
	}

	return migrations.RunOtel(dsn, map[string]any{"engine": migrations.GetEngine(isCluster)}, isCluster, clusterName)
}

// runOtelSetupLoop calls setup until it succeeds, and again after each recheck signal, until ctx is canceled. It logs an
// error only when it differs from the previous one: on an external ClickHouse, a missing right can stay missing for good.
func runOtelSetupLoop(ctx context.Context, l *logrus.Entry, retry time.Duration, recheck <-chan struct{}, setup func(context.Context) error) {
	var ready bool
	var previous string
	for {
		err := setup(ctx)
		if err == nil {
			if !ready {
				l.Info("The otel database is ready.")
			}
			ready, previous = true, ""
			select {
			case <-ctx.Done():
				return
			case <-recheck:
			}
			continue
		}
		if ctx.Err() != nil {
			return
		}
		ready = false
		if err.Error() != previous {
			l.WithError(err).WithField("retry_every", retry).Error("Failed to set up the otel database, so no logs can be stored; QAN is not affected.")
			previous = err.Error()
		}

		t := time.NewTimer(retry)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}
