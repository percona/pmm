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

package otel

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2" // also registers the database/sql driver
)

const (
	clickHouseTimeout = 10 * time.Second

	// ClickHouse error codes.
	codeAccessDenied         = 497
	codeAuthenticationFailed = 516
)

var (
	errNoTable      = errors.New("is missing in ClickHouse, see qan-api2.log")
	errAnotherTable = errors.New("in ClickHouse is not PMM's: set PMM_CLICKHOUSE_OTEL_DATABASE to the name of another database")
)

// Storage is the otel database in ClickHouse.
type Storage struct {
	database   string
	writerName string

	// main and hosts belong to PMM's ClickHouse user. hosts has one pool for each replica of a cluster, because
	// clusterAllReplicas needs a user that the replicas of PMM HA don't have. Otherwise it is main alone.
	main  *sql.DB
	hosts []*sql.DB

	// writer and datasource only check what the collector and the users of the Grafana data source can do.
	writer     *sql.DB
	datasource *sql.DB
}

// StorageParams say how to reach the otel database.
type StorageParams struct {
	// URL is the DSN of PMM's ClickHouse user.
	URL *url.URL
	// Nodes are the comma-separated hosts of the replicas in PMM HA, or empty.
	Nodes      string
	Database   string
	Writer     *url.Userinfo
	Datasource *url.Userinfo
}

// NewStorage returns the otel database. It connects only when it is used.
func NewStorage(p StorageParams) (*Storage, error) {
	s := &Storage{database: p.Database, writerName: p.Writer.Username()}

	u := *p.URL
	u.RawQuery = "dial_timeout=5s"
	var err error
	s.main, err = openClickHouse(u)
	if err != nil {
		return nil, err
	}
	// The system tables need no database, and a replica can lack the one in the address.
	u.Path = "/default"
	for node := range strings.SplitSeq(p.Nodes, ",") {
		node = strings.TrimSpace(node)
		if node == "" {
			continue
		}
		u.Host = net.JoinHostPort(node, p.URL.Port())
		db, err := openClickHouse(u)
		if err != nil {
			return nil, err
		}
		s.hosts = append(s.hosts, db)
	}
	if len(s.hosts) == 0 {
		s.hosts = []*sql.DB{s.main}
	}

	u.Host = p.URL.Host
	u.Path = "/" + p.Database
	u.User = p.Writer
	s.writer, err = openClickHouse(u)
	if err != nil {
		return nil, err
	}
	u.User = p.Datasource
	s.datasource, err = openClickHouse(u)
	if err != nil {
		return nil, err
	}
	return s, nil
}

func openClickHouse(u url.URL) (*sql.DB, error) {
	db, err := sql.Open("clickhouse", u.String())
	if err != nil {
		return nil, fmt.Errorf("invalid ClickHouse address: %w", err)
	}
	db.SetMaxOpenConns(2) //nolint:mnd
	db.SetMaxIdleConns(1)
	return db, nil
}

// Close closes all connections.
func (s *Storage) Close() error {
	errs := make([]error, 0, 3+len(s.hosts)) //nolint:mnd
	errs = append(errs, s.main.Close(), s.writer.Close(), s.datasource.Close())
	for _, h := range s.hosts {
		errs = append(errs, h.Close())
	}
	return errors.Join(errs...)
}

// queryHosts runs f on all hosts at once and returns the answers. An error that ClickHouse itself returns, such as a missing
// grant, comes with the answers of the other hosts. A host that can't be reached is an error only when no host answers.
func queryHosts[T any](ctx context.Context, s *Storage, f func(ctx context.Context, db *sql.DB) (T, error)) ([]T, error) {
	ctx, cancel := context.WithTimeout(ctx, clickHouseTimeout)
	defer cancel()

	answers, errs := make([]T, len(s.hosts)), make([]error, len(s.hosts))
	var wg sync.WaitGroup
	for i, db := range s.hosts {
		wg.Go(func() {
			answers[i], errs[i] = f(ctx, db)
		})
	}
	wg.Wait()

	var res []T
	var refused, skipped error
	for i, err := range errs {
		switch {
		case err == nil:
			res = append(res, answers[i])
		case isRefused(err):
			refused = cmp.Or(refused, err)
		default:
			skipped = cmp.Or(skipped, err)
		}
	}
	if len(res) == 0 {
		return nil, cmp.Or(refused, skipped)
	}
	return res, refused
}

// rowQuerier is a pool or one connection.
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func execSQL(ctx context.Context, db execer, query string) error {
	ctx, cancel := context.WithTimeout(ctx, clickHouseTimeout)
	defer cancel()
	_, err := db.ExecContext(ctx, query)
	return err
}

// checkTable returns an error unless the logs table is there and is PMM's. A database of a user can hold one with the
// same name, which PMM must never change.
func (s *Storage) checkTable(ctx context.Context, db rowQuerier) error {
	ctx, cancel := context.WithTimeout(ctx, clickHouseTimeout)
	defer cancel()
	var columns, own uint64
	err := db.QueryRowContext(ctx, "SELECT count(), countIf(name = 'PmmNodeId') FROM system.columns WHERE database = ? AND table = '"+logsTable+"'",
		s.database).Scan(&columns, &own)
	switch {
	case err != nil:
		return err
	case columns == 0:
		return fmt.Errorf("the database %s or its table %s %w", s.database, logsTable, errNoTable)
	case own == 0:
		return fmt.Errorf("the table %s.%s %w", s.database, logsTable, errAnotherTable)
	}
	return nil
}

// diskBytes returns the size of the data on the host that stores the most.
func (s *Storage) diskBytes(ctx context.Context) (uint64, error) {
	query := "SELECT sum(bytes_on_disk) FROM system.parts WHERE database = ? AND table IN (" + dataTableNames() + ") AND active"
	sizes, err := queryHosts(ctx, s, func(ctx context.Context, db *sql.DB) (uint64, error) {
		var n uint64
		err := db.QueryRowContext(ctx, query, s.database).Scan(&n)
		return n, err
	})
	var res uint64
	for _, n := range sizes {
		res = max(res, n)
	}
	return res, err
}

// refusedInserts returns how many inserts of the collector failed in the last 10 minutes, and the last error.
func (s *Storage) refusedInserts(ctx context.Context) (uint64, string, error) {
	type refused struct {
		n         uint64
		exception string
		last      time.Time
	}
	const query = "SELECT count(), argMax(exception, event_time), max(event_time) FROM system.query_log " +
		"WHERE event_date >= yesterday() AND event_time > now() - INTERVAL 10 MINUTE AND user = ? AND query_kind = 'Insert' AND exception != ''"
	hosts, err := queryHosts(ctx, s, func(ctx context.Context, db *sql.DB) (refused, error) {
		var r refused
		err := db.QueryRowContext(ctx, query, s.writerName).Scan(&r.n, &r.exception, &r.last)
		return r, err
	})
	var res refused
	for _, r := range hosts {
		res.n += r.n
		if r.last.After(res.last) {
			res.last, res.exception = r.last, r.exception
		}
	}
	return res.n, res.exception, err
}

type senderCount struct {
	nodeID  string
	records uint64
}

// topSenders returns the 5 nodes with the most logs of the last hour.
func (s *Storage) topSenders(ctx context.Context) ([]senderCount, error) {
	ctx, cancel := context.WithTimeout(ctx, clickHouseTimeout)
	defer cancel()
	query := "SELECT PmmNodeId, count() FROM " + s.database + "." + logsTable + //nolint:gosec
		" WHERE TimestampTime > now() - INTERVAL 1 HOUR GROUP BY PmmNodeId ORDER BY count() DESC LIMIT 5"
	rows, err := s.main.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck

	var res []senderCount
	for rows.Next() {
		var c senderCount
		err = rows.Scan(&c.nodeID, &c.records)
		if err != nil {
			return nil, err
		}
		res = append(res, c)
	}
	return res, rows.Err()
}

// probeWriter returns an error when the collector's user can't store logs. It stores nothing.
func (s *Storage) probeWriter(ctx context.Context) error {
	return execSQL(ctx, s.writer, "INSERT INTO "+s.database+"."+logsTable+" (Body) SELECT '' WHERE 0")
}

// probeDatasource returns whether the users of the Grafana data source can read the logs. An error is no answer.
func (s *Storage) probeDatasource(ctx context.Context) (bool, error) {
	err := execSQL(ctx, s.datasource, "SELECT 1 FROM "+s.database+"."+logsTable+" WHERE 0")
	e, ok := errors.AsType[*clickhouse.Exception](err)
	if ok && (e.Code == codeAccessDenied || e.Code == codeAuthenticationFailed) {
		// A user that can't log in can't read either.
		return false, nil
	}
	return err == nil, err
}

// purge deletes all data. Unlike TRUNCATE, this doesn't wait for a replica that is down.
func (s *Storage) purge(ctx context.Context) error {
	for table := range dataTables {
		err := s.alterTable(ctx, table, "DROP PARTITION ALL SETTINGS max_partition_size_to_drop = 0")
		if err != nil {
			return err
		}
	}
	return nil
}

// hostData is what one host stores.
type hostData struct {
	partitions []Partition
	disks      []Disk
	// disksErr is why disks isn't complete. The partitions are still good.
	disksErr error
}

// markDropped turns the active parts of a dropped partition into inactive ones.
func (h *hostData) markDropped(dropped Partition) {
	h.partitions = slices.DeleteFunc(h.partitions, func(p Partition) bool {
		if p.key() != dropped.key() {
			return false
		}
		for i := range h.disks {
			if h.disks[i].Name == p.Disk {
				h.disks[i].Inactive += p.Bytes
			}
		}
		return true
	})
}

// stored returns what the hosts store that answer, also when it returns an error of another host.
func (s *Storage) stored(ctx context.Context) ([]hostData, error) {
	return queryHosts(ctx, s, func(ctx context.Context, db *sql.DB) (hostData, error) {
		partitions, inactive, err := s.partitions(ctx, db)
		if err != nil {
			return hostData{}, err
		}
		disks, err := s.disks(ctx, db)
		for i := range disks {
			disks[i].Inactive = inactive[disks[i].Name]
		}
		return hostData{partitions: partitions, disks: disks, disksErr: err}, nil
	})
}

// partitions returns the partitions of a host, and the size of its unused parts by disk.
func (s *Storage) partitions(ctx context.Context, db *sql.DB) ([]Partition, map[string]uint64, error) {
	query := "SELECT table, partition_id, disk_name, active, sum(bytes_on_disk) FROM system.parts " + //nolint:gosec
		"WHERE database = ? AND table IN (" + dataTableNames() + ") GROUP BY table, partition_id, disk_name, active"
	rows, err := db.QueryContext(ctx, query, s.database)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close() //nolint:errcheck

	var res []Partition
	inactive := make(map[string]uint64)
	for rows.Next() {
		var p Partition
		var active uint8
		err = rows.Scan(&p.Table, &p.ID, &p.Disk, &active, &p.Bytes)
		if err != nil {
			return nil, nil, err
		}
		if active == 0 {
			inactive[p.Disk] += p.Bytes
			continue
		}
		// Only the eight digits of a day pass, so an id that goes into a statement can't hold anything else.
		p.Day, err = time.Parse("20060102", p.ID)
		if err != nil {
			continue
		}
		p.Signal = dataTables[p.Table]
		res = append(res, p)
	}
	return res, inactive, rows.Err()
}

// disks returns the disks of a host that the data tables can use.
func (s *Storage) disks(ctx context.Context, db *sql.DB) ([]Disk, error) {
	query := "SELECT name, free_space, total_space FROM system.disks WHERE name IN (" + //nolint:gosec
		"SELECT arrayJoin(disks) FROM system.storage_policies WHERE policy_name IN (" +
		"SELECT storage_policy FROM system.tables WHERE database = ? AND name IN (" + dataTableNames() + ")))"
	rows, err := db.QueryContext(ctx, query, s.database)
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck

	var res []Disk
	for rows.Next() {
		var d Disk
		err = rows.Scan(&d.Name, &d.Free, &d.Total)
		if err != nil {
			return nil, err
		}
		res = append(res, d)
	}
	return res, rows.Err()
}

// today returns the day in the time zone of ClickHouse, which the partitions follow.
func (s *Storage) today(ctx context.Context) (time.Time, error) {
	ctx, cancel := context.WithTimeout(ctx, clickHouseTimeout)
	defer cancel()
	var t time.Time
	err := s.main.QueryRowContext(ctx, "SELECT today()").Scan(&t)
	if err != nil {
		return time.Time{}, err
	}
	year, month, day := t.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC), nil
}

// dropPartition deletes a partition of any size, on all replicas of a cluster.
func (s *Storage) dropPartition(ctx context.Context, p Partition) error {
	return s.alterTable(ctx, p.Table, "DROP PARTITION ID '"+p.ID+"' SETTINGS max_partition_size_to_drop = 0")
}

// alterTable changes a data table if it is PMM's. It asks on the same connection, because the next one can lead to
// another server.
func (s *Storage) alterTable(ctx context.Context, table, command string) error {
	connCtx, cancel := context.WithTimeout(ctx, clickHouseTimeout)
	defer cancel()
	conn, err := s.main.Conn(connCtx)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck

	err = s.checkTable(ctx, conn)
	if err != nil {
		return err
	}
	return execSQL(ctx, conn, "ALTER TABLE "+s.database+"."+table+" "+command)
}

// isRefused returns true if ClickHouse itself returned the error, so it is reachable.
func isRefused(err error) bool {
	_, ok := errors.AsType[*clickhouse.Exception](err)
	return ok
}

func isAccessDenied(err error) bool {
	e, ok := errors.AsType[*clickhouse.Exception](err)
	return ok && e.Code == codeAccessDenied
}

var deniedTable = regexp.MustCompile(`\bON (system\.\w+)`)

// clickHouseError returns the text of err for the status, which names the system table when its grant is missing.
func clickHouseError(err error) string {
	if isAccessDenied(err) {
		m := deniedTable.FindStringSubmatch(err.Error())
		if m != nil {
			return "PMM can't read " + m[1] + " in ClickHouse"
		}
	}
	return err.Error()
}
