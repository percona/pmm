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
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	clickhouse "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/sirupsen/logrus"
)

const (
	unknownTableErrorCode         = 60
	replicaAlreadyExistsErrorCode = 253
	pmmRepairInterval             = 10 * time.Minute
	leaderCheckTimeout            = 5 * time.Second
	haNodesURL                    = "http://127.0.0.1:7772/v1/ha/nodes"
	replicatedEngine              = "ENGINE = Replicated('/clickhouse/databases/{uuid}', '{shard}', '{replica}')"
)

// chNode is one ClickHouse replica of a PMM HA cluster.
type chNode struct {
	host string
	db   *sqlx.DB
}

// replicatedDB is a database that every node holds one copy of; rowsTable decides which copy to keep, see keptUUID.
type replicatedDB struct {
	name, rowsTable string
	// ownTable is a table that only PMM's own database has. When set, a database that isn't PMM's stays untouched.
	ownTable string
}

// errNotPMMs means that a user created a database with this name. PMM must neither drop it nor write to it.
var errNotPMMs = errors.New("the database isn't PMM's: it must use the Replicated engine, and be empty or created by PMM")

// pmmCopy is one node's copy of a replicatedDB: its UUID ("" when the node has none) and the row count of its rowsTable.
type pmmCopy struct {
	uuid string
	rows uint64
	// hasTable tells an empty rowsTable from a missing one.
	hasTable bool
	// foreign means that the database isn't PMM's; nothing else is read then.
	foreign bool
}

// openNodes opens a connection pool per host in the comma-separated list, with dsn's credentials.
func openNodes(dsn, list string) ([]chNode, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return nil, err
	}

	var nodes []chNode
	for host := range strings.SplitSeq(list, ",") {
		if host == "" {
			continue
		}
		u.Host = net.JoinHostPort(host, u.Port())
		u.Path = "/default"
		db, err := sqlx.Open("clickhouse", u.String())
		if err != nil {
			return nil, fmt.Errorf("open ClickHouse node %s: %w", host, err)
		}
		nodes = append(nodes, chNode{host: host, db: db})
	}
	return nodes, nil
}

// keptUUID returns the UUID of the copy with the most rows, or "" when no node has one. On a tie, a copy that has the
// table wins, then the lowest UUID.
func keptUUID(copies []pmmCopy) string {
	var best pmmCopy
	for _, c := range copies {
		if c.uuid == "" {
			continue
		}
		var better bool
		switch {
		case best.uuid == "":
			better = true
		case c.rows != best.rows:
			better = c.rows > best.rows
		case c.hasTable != best.hasTable:
			better = c.hasTable
		default:
			better = c.uuid < best.uuid
		}
		if better {
			best = c
		}
	}
	return best.uuid
}

// checkOwner returns errNotPMMs when the existing database db on conn isn't PMM's.
func checkOwner(ctx context.Context, conn *sqlx.DB, db replicatedDB) error {
	if db.ownTable == "" {
		return nil
	}
	var ours uint8
	const query = "SELECT engine = 'Replicated' AND (SELECT count() = 0 OR countIf(name = ?) > 0 FROM system.tables WHERE database = ?) " +
		"FROM system.databases WHERE name = ?"
	err := conn.GetContext(ctx, &ours, query, db.ownTable, db.name, db.name)
	if err != nil {
		return err
	}
	if ours == 0 {
		return errNotPMMs
	}
	return nil
}

func readCopy(ctx context.Context, node chNode, db replicatedDB) (pmmCopy, error) {
	var c pmmCopy
	err := node.db.GetContext(ctx, &c.uuid, "SELECT toString(uuid) FROM system.databases WHERE name = ?", db.name)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	if err != nil {
		return c, err
	}

	err = checkOwner(ctx, node.db, db)
	if errors.Is(err, errNotPMMs) {
		c.foreign = true
		return c, nil
	}
	if err != nil {
		return c, err
	}

	err = node.db.GetContext(ctx, &c.rows, "SELECT count() FROM "+db.name+"."+db.rowsTable)
	exception, ok := errors.AsType[*clickhouse.Exception](err)
	if ok && exception.Code == unknownTableErrorCode {
		return c, nil
	}
	c.hasTable = err == nil
	return c, err
}

// fixPmm brings every node onto one copy of db: it creates db where it is missing and, with canDrop
// (the HA leader only), replaces every other copy with the one with the most rows. See PMM-15785.
// When any node has a database that isn't PMM's, it changes nothing and returns errNotPMMs.
func fixPmm(ctx context.Context, nodes []chNode, db replicatedDB, canDrop bool) error {
	l := logrus.WithField("component", "pmm-db")
	copies := make([]pmmCopy, len(nodes))
	for i, node := range nodes {
		c, err := readCopy(ctx, node, db)
		if err != nil {
			return fmt.Errorf("%s does not answer, changing nothing: %w", node.host, err)
		}
		copies[i] = c
	}

	kept := keptUUID(copies)
	if kept == "" {
		// No node has the database: the first node's UUID wins, so qan-api2s starting together all use the same one.
		_, err := nodes[0].db.ExecContext(ctx, fmt.Sprintf("CREATE DATABASE IF NOT EXISTS %s UUID '%s' %s", db.name, uuid.NewString(), replicatedEngine))
		if err != nil {
			return fmt.Errorf("create %s on %s: %w", db.name, nodes[0].host, err)
		}
		copies[0], err = readCopy(ctx, nodes[0], db)
		if err != nil {
			return fmt.Errorf("read %s on %s after create: %w", db.name, nodes[0].host, err)
		}
		kept = copies[0].uuid
	}

	for i, c := range copies {
		if c.foreign {
			return fmt.Errorf("%s on %s, changing nothing: %w", db.name, nodes[i].host, errNotPMMs)
		}
	}

	keeper := nodes[slices.IndexFunc(copies, func(c pmmCopy) bool { return c.uuid == kept })]
	for i, c := range copies {
		if c.uuid == kept || (c.uuid != "" && !canDrop) {
			continue
		}
		ll := l.WithFields(logrus.Fields{"node": nodes[i].host, "uuid": kept, "old_uuid": c.uuid, "dropped_rows": c.rows})
		err := replaceCopy(ctx, nodes[i], keeper, db, kept, c.uuid != "")
		if err != nil {
			ll.WithError(err).Errorf("Failed to recreate the %s database.", db.name)
			continue
		}
		if c.uuid == "" {
			ll.Warnf("Created the missing %s database with the UUID of the copy with the most rows.", db.name)
			continue
		}
		ll.Warnf("Recreated the %s database with the UUID of the copy with the most rows.", db.name)
	}
	return nil
}

// replaceCopy drops target's copy of db (if drop) and creates it with id, clearing stale Keeper entries through keeper.
func replaceCopy(ctx context.Context, target, keeper chNode, db replicatedDB, id string, drop bool) error {
	if drop {
		// Another pass (a new leader) may have changed the kept copy since this one read it.
		k, err := readCopy(ctx, keeper, db)
		if err != nil {
			return err
		}
		if k.uuid != id {
			return fmt.Errorf("the kept copy on %s changed to '%s', not dropping", keeper.host, k.uuid)
		}
		// A user may have filled an empty database since then, too.
		err = checkOwner(ctx, target.db, db)
		if err != nil {
			return fmt.Errorf("not dropping: %w", err)
		}
		_, err = target.db.ExecContext(ctx, "DROP DATABASE "+db.name+" SYNC")
		if err != nil {
			return err
		}
	}

	create := fmt.Sprintf("CREATE DATABASE IF NOT EXISTS %s UUID '%s' %s", db.name, id, replicatedEngine)
	_, err := target.db.ExecContext(ctx, create)
	exception, ok := errors.AsType[*clickhouse.Exception](err)
	if ok && exception.Code == replicaAlreadyExistsErrorCode {
		// After a volume loss Keeper still lists the node: drop its stale entries and create again.
		var shard, replica string
		err = target.db.QueryRowxContext(ctx, "SELECT getMacro('shard'), getMacro('replica')").Scan(&shard, &replica)
		if err != nil {
			return err
		}
		_, _ = keeper.db.ExecContext(ctx, fmt.Sprintf("SYSTEM DROP DATABASE REPLICA '%s' FROM SHARD '%s' FROM DATABASE %s", replica, shard, db.name))
		_, _ = keeper.db.ExecContext(ctx, fmt.Sprintf("SYSTEM DROP REPLICA '%s' FROM DATABASE %s", replica, db.name))
		_, err = target.db.ExecContext(ctx, create)
	}
	if err != nil {
		return err
	}

	// Wait until the new replica has created the tables, so migrations do not race it.
	_, err = target.db.ExecContext(ctx, "SYSTEM SYNC DATABASE REPLICA "+db.name)
	return err
}

// isLeader asks pmm-managed's HA API at url whether nodeID is the HA leader.
func isLeader(ctx context.Context, url, nodeID string) (bool, error) {
	if nodeID == "" {
		return false, errors.New("PMM_HA_NODE_ID is not set")
	}
	ctx, cancel := context.WithTimeout(ctx, leaderCheckTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("%s: %s", url, resp.Status)
	}

	var body struct {
		Nodes []struct {
			NodeName string `json:"node_name"`
			Role     string `json:"role"`
		} `json:"nodes"`
	}
	err = json.NewDecoder(resp.Body).Decode(&body)
	if err != nil {
		return false, err
	}

	for _, n := range body.Nodes {
		if n.NodeName == nodeID && n.Role == "NODE_ROLE_LEADER" {
			return true, nil
		}
	}
	return false, nil
}

// fixAll runs fixPmm for each of dbs; a failure of one does not skip the others.
func fixAll(ctx context.Context, l *logrus.Entry, nodes []chNode, dbs []replicatedDB) {
	for _, db := range dbs {
		err := fixPmm(ctx, nodes, db, true)
		if err != nil {
			level := logrus.WarnLevel
			if errors.Is(err, errNotPMMs) {
				level = logrus.ErrorLevel // it stays until a user acts
			}
			l.WithError(err).Logf(level, "Skipped the %s database check.", db.name)
		}
	}
}

// runPmmRepairLoop lets the HA leader run fixPmm for each of dbs at start and then every pmmRepairInterval. It signals
// checked after each pass, because a repair can create a database without its tables.
func runPmmRepairLoop(ctx context.Context, nodesURL string, nodes []chNode, dbs []replicatedDB, checked chan<- struct{}) {
	l := logrus.WithField("component", "pmm-db")
	for {
		leader, err := isLeader(ctx, nodesURL, os.Getenv("PMM_HA_NODE_ID"))
		if err != nil {
			l.WithError(err).Warn("Cannot tell whether this node is the HA leader; skipped the database checks.")
		}
		if leader {
			fixAll(ctx, l, nodes, dbs)
			select {
			case checked <- struct{}{}:
			default: // the last signal is still waiting
			}
		}

		t := time.NewTimer(pmmRepairInterval)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}
