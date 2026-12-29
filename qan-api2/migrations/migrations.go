package migrations

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	chmigrate "github.com/golang-migrate/migrate/v4/database/clickhouse"
	"github.com/golang-migrate/migrate/v4/source"
	bindata "github.com/golang-migrate/migrate/v4/source/go_bindata"
	"github.com/jmoiron/sqlx"
	"github.com/sirupsen/logrus"

	"github.com/percona/pmm/qan-api2/utils/templatefs"
)

const (
	metricsEngineSimple           = "MergeTree"
	metricsEngineCluster          = "ReplicatedMergeTree"
	schemaMigrationsEngineCluster = "ReplicatedMergeTree ORDER BY version"

	// OtelMigrationsTable records the migrations of the otel database. The first run creates it before any other table.
	OtelMigrationsTable = "otel_schema_migrations"
)

//go:embed sql/*.sql
var eFS embed.FS

// The migrations of the otel database, separate from those of the QAN database.
//
//go:embed otel/sql/*.sql
var otelFS embed.FS

func IsClickhouseClusterReady(dsn string, clusterName string) (bool, error) {
	return isClusterReady(dsn, clusterName, logrus.InfoLevel)
}

func isClusterReady(dsn string, clusterName string, level logrus.Level) (bool, error) {
	var args []any
	query := "SELECT sum(is_local = 0) AS remote_hosts FROM system.clusters"
	if clusterName != "" {
		query = fmt.Sprintf("%s WHERE cluster = ?", query)
		args = append(args, clusterName)
	}

	db, err := sqlx.Connect("clickhouse", dsn)
	if err != nil {
		return false, err
	}
	defer db.Close() //nolint:errcheck

	logrus.WithField("component", "migrations").Logf(level, "Executing query: %s; args: %v", query, args)
	rows, err := db.Queryx(fmt.Sprintf("%s;", query), args...)
	if err != nil {
		return false, err
	}
	defer rows.Close() //nolint:errcheck

	if rows.Next() {
		var remoteHosts int
		if err := rows.Scan(&remoteHosts); err != nil {
			return false, err
		}

		return remoteHosts > 0, nil
	}

	return false, nil
}

func GetEngine(isCluster bool) string {
	if isCluster {
		return metricsEngineCluster
	}

	return metricsEngineSimple
}

// chain is one set of migrations with the table that records them.
type chain struct {
	files embed.FS
	dir   string
	table string
	level logrus.Level // of the lines that every run logs
	up    func(conn *sql.DB, src source.Driver, dst database.Driver) error
}

// Run applies the migrations of the QAN database.
func Run(dsn string, templateData map[string]any, isCluster bool, clusterName string) error {
	c := chain{files: eFS, dir: "sql", table: "schema_migrations", level: logrus.InfoLevel, up: up}
	return c.run(dsn, templateData, isCluster, clusterName)
}

// RunOtel applies the migrations of the otel database, which must exist. The caller retries it every minute, so it logs
// nothing and continues after a failed migration.
func RunOtel(dsn string, templateData map[string]any, isCluster bool, clusterName string) error {
	c := chain{files: otelFS, dir: "otel/sql", table: OtelMigrationsTable, level: logrus.DebugLevel, up: upOtel}
	return c.run(dsn, templateData, isCluster, clusterName)
}

func (c chain) run(dsn string, templateData map[string]any, isCluster bool, clusterName string) error {
	l := logrus.WithField("component", "migrations")
	config := &chmigrate.Config{MigrationsTable: c.table}
	if isCluster {
		isClusterReady, err := isClusterReady(dsn, clusterName, c.level)
		if err != nil {
			return err
		}
		if isClusterReady {
			l.Logf(c.level, "ClickHouse cluster detected, setting %s table engine to: %s", c.table, schemaMigrationsEngineCluster)
			config.MigrationsTableEngine = schemaMigrationsEngineCluster
		}
	}

	tfs := templatefs.NewTemplateFS(c.files, templateData, c.dir)
	names, err := tfs.Names()
	if err != nil {
		return err
	}
	instance, err := bindata.WithInstance(bindata.Resource(names, tfs.ReadFile))
	if err != nil {
		return err
	}

	// The connection is opened here because the driver leaves its own one open when it fails to start, and the caller of
	// RunOtel retries for as long as it takes.
	conn, err := sql.Open("clickhouse", dsn)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck
	driver, err := chmigrate.WithInstance(conn, config)
	if err != nil {
		return fmt.Errorf("failed to open database: %w", err)
	}

	return c.up(conn, instance, driver)
}

func up(_ *sql.DB, src source.Driver, dst database.Driver) error {
	l := logrus.WithField("component", "migrations")
	m, err := migrate.NewWithInstance("go-bindata", src, "clickhouse", dst)
	if err != nil {
		return err
	}

	err = m.Up()
	if err == nil || errors.Is(err, migrate.ErrNoChange) || errors.Is(err, io.EOF) {
		return nil
	}

	// If the database is in dirty state, try to fix it (PMM-14305)
	if errDirty, ok := errors.AsType[*migrate.ErrDirty](err); ok {
		l.Infof("Migration %d was unsuccessful, trying to fix it...", errDirty.Version)

		ver := errDirty.Version - 1
		if ver == 0 {
			// since 0th migration does not exist, we set it to -1, which means "start from scratch"
			ver = -1
		}
		err = m.Force(ver)
		if err != nil {
			return fmt.Errorf("can't force the migration %d: %w", ver, err)
		}

		// try to run migrations again, starting from the forced version
		err = m.Up()
		if errors.Is(err, migrate.ErrNoChange) || errors.Is(err, io.EOF) {
			return nil
		}
	}

	return err
}

// upOtel does what migrate.Migrate.Up does, which leaves a transaction and a buffer behind when it can't write the version.
// It runs a migration that failed before again, so every migration of the otel database must be safe to repeat.
func upOtel(conn *sql.DB, src source.Driver, dst database.Driver) error {
	applied, dirty, err := dst.Version()
	if err != nil {
		return err
	}
	if dirty {
		applied--
	}

	version, err := src.First()
	for ; err == nil; version, err = src.Next(version) {
		if int(version) <= applied {
			continue
		}
		err = applyOtel(conn, src, dst, version)
		if err != nil {
			return err
		}
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil // no more migrations
	}
	return err
}

func applyOtel(conn *sql.DB, src source.Driver, dst database.Driver, version uint) error {
	body, _, err := src.ReadUp(version)
	if err != nil {
		return err
	}
	defer body.Close() //nolint:errcheck

	err = setOtelVersion(conn, version, true)
	if err != nil {
		return err
	}
	err = dst.Run(body)
	if err != nil {
		return err
	}
	return setOtelVersion(conn, version, false)
}

func setOtelVersion(conn *sql.DB, version uint, dirty bool) error {
	_, err := conn.ExecContext(context.Background(), "INSERT INTO "+OtelMigrationsTable+" (version, dirty, sequence) VALUES (?, ?, ?)",
		int64(version), dirty, time.Now().UnixNano())
	if err != nil {
		return fmt.Errorf("failed to write migration version %d: %w", version, err)
	}
	return nil
}
