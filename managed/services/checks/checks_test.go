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

package checks

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/AlekSi/pointer"
	_ "github.com/ClickHouse/clickhouse-go/v2"
	metrics "github.com/prometheus/client_golang/api"
	v1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/common/model"
	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	agentv1 "github.com/percona/pmm/api/agent/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/pi/check"
	"github.com/percona/pmm/managed/pi/common"
	"github.com/percona/pmm/managed/services"
	"github.com/percona/pmm/managed/utils/testdb"
	"github.com/percona/pmm/version"
)

const (
	testChecksFile = "../../testdata/checks/good_check_pg.yml"
)

var (
	vmClient     v1.API
	clickhouseDB *sql.DB
)

// loadTestCheck parses the good-check test fixture into a check.Check.
func loadTestCheck(t *testing.T) check.Check {
	t.Helper()

	b, err := os.ReadFile(testChecksFile)
	require.NoError(t, err)

	checks, err := check.ParseChecks(bytes.NewReader(b), &check.ParseParams{
		DisallowUnknownFields: true,
		DisallowInvalidChecks: true,
	})
	require.NoError(t, err)
	require.Len(t, checks, 1)

	return checks[0]
}

// seedUserCheck stores the good-check test fixture as a user-authored check in the DB.
func seedUserCheck(t *testing.T, db *reform.DB) {
	t.Helper()

	c := loadTestCheck(t)
	m, err := userCheckToModel(c)
	require.NoError(t, err)
	_, err = models.CreateAdvisorCheck(db.Querier, m)
	require.NoError(t, err)
}

func TestLoadBuiltinAdvisors(t *testing.T) {
	setupClients(t)
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
	})

	db := reform.NewDB(sqlDB, postgresql.Dialect, nil)

	s := New(db, nil, vmClient, clickhouseDB)

	t.Run("normal", func(t *testing.T) {
		checks, err := s.GetChecks()
		require.NoError(t, err)
		assert.Empty(t, checks)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()

		err = s.reconcileBuiltinChecks(ctx)
		require.NoError(t, err)

		s.UpdateAdvisorsList(ctx)

		checks, err = s.GetChecks()
		require.NoError(t, err)
		assert.NotEmpty(t, checks)
	})

	t.Run("advisors are loaded with telemetry disabled", func(t *testing.T) {
		_, err := models.UpdateSettings(db.Querier, &models.ChangeSettingsParams{
			EnableTelemetry: new(false),
		})
		require.NoError(t, err)

		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()

		dChecks, err := s.loadBuiltinChecks(ctx)
		require.NoError(t, err)
		assert.NotEmpty(t, dChecks)

		checks, err := s.GetChecks()
		require.NoError(t, err)
		assert.NotEmpty(t, checks)
	})
}

func TestUpdateAdvisorsList(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
	})

	db := reform.NewDB(sqlDB, postgresql.Dialect, nil)

	t.Run("collect custom checks", func(t *testing.T) {
		s := New(db, nil, vmClient, clickhouseDB)
		seedUserCheck(t, db)

		s.UpdateAdvisorsList(t.Context())

		checks, err := s.GetChecks()
		require.NoError(t, err)
		require.Contains(t, checks, "good_check_pg")
		assert.Equal(t, "Development", checks["good_check_pg"].Category)
	})
}

func TestDisableChecks(t *testing.T) {
	t.Run("normal", func(t *testing.T) {
		sqlDB := testdb.Open(t, models.SkipFixtures, nil)
		t.Cleanup(func() {
			require.NoError(t, sqlDB.Close())
		})

		db := reform.NewDB(sqlDB, postgresql.Dialect, nil)

		s := New(db, nil, vmClient, clickhouseDB)
		seedUserCheck(t, db)

		s.UpdateAdvisorsList(t.Context())

		checks, err := s.GetChecks()
		require.NoError(t, err)
		assert.NotEmpty(t, checks)

		disChecks, err := s.GetDisabledChecks(t.Context())
		require.NoError(t, err)
		assert.Empty(t, disChecks)

		err = s.DisableChecks(t.Context(), []string{checks["good_check_pg"].Name})
		require.NoError(t, err)

		disChecks, err = s.GetDisabledChecks(t.Context())
		require.NoError(t, err)
		assert.Len(t, disChecks, 1)
	})

	t.Run("disable same check twice", func(t *testing.T) {
		sqlDB := testdb.Open(t, models.SkipFixtures, nil)
		t.Cleanup(func() {
			require.NoError(t, sqlDB.Close())
		})

		db := reform.NewDB(sqlDB, postgresql.Dialect, nil)

		s := New(db, nil, vmClient, clickhouseDB)
		seedUserCheck(t, db)

		s.UpdateAdvisorsList(t.Context())

		checks, err := s.GetChecks()
		require.NoError(t, err)
		assert.NotEmpty(t, checks)

		disChecks, err := s.GetDisabledChecks(t.Context())
		require.NoError(t, err)
		assert.Empty(t, disChecks)

		err = s.DisableChecks(t.Context(), []string{checks["good_check_pg"].Name})
		require.NoError(t, err)

		err = s.DisableChecks(t.Context(), []string{checks["good_check_pg"].Name})
		require.NoError(t, err)

		disChecks, err = s.GetDisabledChecks(t.Context())
		require.NoError(t, err)
		assert.Len(t, disChecks, 1)
	})

	t.Run("disable unknown check", func(t *testing.T) {
		sqlDB := testdb.Open(t, models.SkipFixtures, nil)
		t.Cleanup(func() {
			require.NoError(t, sqlDB.Close())
		})

		db := reform.NewDB(sqlDB, postgresql.Dialect, nil)

		s := New(db, nil, vmClient, clickhouseDB)
		seedUserCheck(t, db)

		s.UpdateAdvisorsList(t.Context())

		err := s.DisableChecks(t.Context(), []string{"unknown_check"})
		require.Error(t, err)

		disChecks, err := s.GetDisabledChecks(t.Context())
		require.NoError(t, err)
		assert.Empty(t, disChecks)
	})
}

func TestEnableChecks(t *testing.T) {
	t.Run("normal", func(t *testing.T) {
		sqlDB := testdb.Open(t, models.SkipFixtures, nil)
		t.Cleanup(func() {
			require.NoError(t, sqlDB.Close())
		})

		db := reform.NewDB(sqlDB, postgresql.Dialect, nil)

		s := New(db, nil, vmClient, clickhouseDB)
		seedUserCheck(t, db)

		s.UpdateAdvisorsList(t.Context())

		checks, err := s.GetChecks()
		require.NoError(t, err)
		assert.NotEmpty(t, checks, 1)

		originalLength := len(checks)
		err = s.DisableChecks(t.Context(), []string{checks["good_check_pg"].Name})
		require.NoError(t, err)

		disChecks, err := s.GetDisabledChecks(t.Context())
		require.NoError(t, err)
		assert.Equal(t, []string{checks["good_check_pg"].Name}, disChecks)

		enabledChecksCount := len(checks) - len(disChecks)
		assert.Equal(t, originalLength-1, enabledChecksCount)
	})
}

// runAllChecks records a scheduled run of every check and executes it.
func runAllChecks(t *testing.T, s *Service) *models.AdvisorRun {
	t.Helper()

	// a user run is recorded even when it has nothing to check
	run := &models.AdvisorRun{
		TriggeredBy: models.CheckTriggeredByUser,
		Status:      models.AdvisorRunStatusRunning,
	}
	require.NoError(t, models.CreateAdvisorRun(t.Context(), s.db.Querier, run))
	require.NoError(t, s.run(t.Context(), run))
	return run
}

func TestChecksForServices(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
	})

	db := reform.NewDB(sqlDB, postgresql.Dialect, nil)
	ctx := t.Context()

	s := New(db, nil, vmClient, clickhouseDB)
	seedUserCheck(t, db)
	s.UpdateAdvisorsList(ctx)

	node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
		NodeName: "test-node",
	})
	require.NoError(t, err)

	serviceIDs := make([]string, 0, 2)
	for _, name := range []string{"mysql1", "mysql2"} {
		svc, err := models.AddNewService(db.Querier, models.MySQLServiceType, &models.AddDBMSServiceParams{
			ServiceName: name,
			NodeID:      node.NodeID,
			Address:     new("127.0.0.1"),
			Port:        new(uint16(3306)),
		})
		require.NoError(t, err)
		serviceIDs = append(serviceIDs, svc.ServiceID)
	}

	t.Run("disable and dedup", func(t *testing.T) {
		err := s.DisableChecksForServices(ctx, "good_check_pg", []string{serviceIDs[0]})
		require.NoError(t, err)

		// disabling again including an already-disabled service must not duplicate it
		err = s.DisableChecksForServices(ctx, "good_check_pg", serviceIDs)
		require.NoError(t, err)

		m, err := s.GetDisabledServicesForChecks(ctx)
		require.NoError(t, err)
		assert.ElementsMatch(t, serviceIDs, m["good_check_pg"])
	})

	t.Run("unknown check rejected", func(t *testing.T) {
		err := s.DisableChecksForServices(ctx, "no_such_check", []string{serviceIDs[0]})
		require.Error(t, err)
		assert.Equal(t, codes.NotFound, status.Code(err))
	})

	t.Run("unknown service rejected", func(t *testing.T) {
		err := s.DisableChecksForServices(ctx, "good_check_pg", []string{"no-such-service"})
		require.Error(t, err)
		assert.Equal(t, codes.NotFound, status.Code(err))
	})

	t.Run("globally disabled check rejects per-service changes but keeps them", func(t *testing.T) {
		err := s.DisableChecks(ctx, []string{"good_check_pg"})
		require.NoError(t, err)

		err = s.DisableChecksForServices(ctx, "good_check_pg", []string{serviceIDs[0]})
		require.Error(t, err)
		assert.Equal(t, codes.FailedPrecondition, status.Code(err))

		// existing per-service settings survive the global disable...
		m, err := s.GetDisabledServicesForChecks(ctx)
		require.NoError(t, err)
		assert.ElementsMatch(t, serviceIDs, m["good_check_pg"])

		// ...and still apply after the check is re-enabled globally
		err = s.EnableChecks(ctx, []string{"good_check_pg"})
		require.NoError(t, err)

		m, err = s.GetDisabledServicesForChecks(ctx)
		require.NoError(t, err)
		assert.ElementsMatch(t, serviceIDs, m["good_check_pg"])
	})

	t.Run("enable removes only given services", func(t *testing.T) {
		err := s.EnableChecksForServices(ctx, "good_check_pg", []string{serviceIDs[0]})
		require.NoError(t, err)

		m, err := s.GetDisabledServicesForChecks(ctx)
		require.NoError(t, err)
		assert.Equal(t, []string{serviceIDs[1]}, m["good_check_pg"])

		// IDs of unknown (e.g. already removed) services are accepted
		err = s.EnableChecksForServices(ctx, "good_check_pg", []string{"no-such-service", serviceIDs[1]})
		require.NoError(t, err)

		m, err = s.GetDisabledServicesForChecks(ctx)
		require.NoError(t, err)
		assert.Empty(t, m)
	})
}

func TestStartChecks(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
	})

	db := reform.NewDB(sqlDB, postgresql.Dialect, nil)
	setupClients(t)

	t.Run("queues a run, wakes the loop and rejects another", func(t *testing.T) {
		logger, hook := logrustest.NewNullLogger()
		s := New(db, nil, vmClient, clickhouseDB)
		s.l = logrus.NewEntry(logger)

		id, err := s.StartChecks(t.Context(), []string{"check_a"}, []string{"svc-1"})
		require.NoError(t, err)

		run := &models.AdvisorRun{ID: id}
		require.NoError(t, db.Reload(run))
		assert.Equal(t, models.AdvisorRunStatusQueued, run.Status)
		assert.Equal(t, models.CheckTriggeredByUser, run.TriggeredBy)
		assert.Equal(t, []string{"check_a"}, []string(run.CheckNames))
		assert.Equal(t, []string{"svc-1"}, []string(run.ServiceIDs))

		select {
		case <-s.wakeCh:
		default:
			t.Fatal("StartChecks did not wake the run loop")
		}

		_, err = s.StartChecks(t.Context(), nil, nil)
		inProgress, ok := errors.AsType[*services.AdvisorRunInProgressError](err)
		require.True(t, ok, "%v", err)
		require.NotNil(t, inProgress.Run)
		assert.Equal(t, id, inProgress.Run.ID)
		assert.Regexp(t,
			`^Advisor checks are already running \(started \d+ seconds? ago by a user\)\. Try again when the run finishes\.$`,
			err.Error())

		entry := hook.LastEntry()
		require.NotNil(t, entry)
		assert.Equal(t, logrus.WarnLevel, entry.Level)
		assert.Equal(t, id, entry.Data["run_id"])
		assert.Contains(t, entry.Message, "Rejected a request to run Advisor checks")

		s.finishRun(t.Context(), id, models.AdvisorRunStatusCompleted)
	})

	t.Run("a run executes its checks and completes", func(t *testing.T) {
		s := New(db, nil, vmClient, clickhouseDB)

		seedUserCheck(t, db)
		s.UpdateAdvisorsList(t.Context())
		assert.NotEmpty(t, s.checks)

		run := runAllChecks(t, s)
		require.NoError(t, db.Reload(run))
		assert.Equal(t, models.AdvisorRunStatusCompleted, run.Status)
		assert.NotNil(t, run.FinishedAt)
	})

	t.Run("advisors disabled", func(t *testing.T) {
		s := New(db, nil, vmClient, clickhouseDB)

		settings, err := models.GetSettings(db)
		require.NoError(t, err)

		settings.Advisors.Enabled = new(false)
		err = models.SaveSettings(db, settings)
		require.NoError(t, err)

		_, err = s.StartChecks(t.Context(), nil, nil)
		require.ErrorIs(t, err, services.ErrAdvisorsDisabled)
	})
}

func TestUserAdvisorChecks(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
	})

	db := reform.NewDB(sqlDB, postgresql.Dialect, nil)
	ctx := t.Context()

	s := New(db, nil, vmClient, clickhouseDB)

	// author a valid user check from a known-good template
	c := loadTestCheck(t)
	c.Name = "custom_test_user_check_crud"

	err := s.CreateAdvisorCheck(ctx, c)
	require.NoError(t, err)

	checks, err := s.GetChecks()
	require.NoError(t, err)
	created, ok := checks[c.Name]
	require.True(t, ok)
	assert.True(t, created.UserDefined)
	assert.Equal(t, c.Summary, created.Summary)

	t.Run("duplicate name rejected", func(t *testing.T) {
		err := s.CreateAdvisorCheck(ctx, c)
		require.Error(t, err)
		assert.Equal(t, codes.AlreadyExists, status.Code(err))
	})

	t.Run("name without the reserved prefix rejected", func(t *testing.T) {
		unprefixed := c
		unprefixed.Name = "test_user_check_without_prefix"
		err := s.CreateAdvisorCheck(ctx, unprefixed)
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("update", func(t *testing.T) {
		updated := c
		updated.Summary = "updated summary"
		err := s.UpdateAdvisorCheck(ctx, updated)
		require.NoError(t, err)

		checks, err := s.GetChecks()
		require.NoError(t, err)
		require.Contains(t, checks, c.Name)
		assert.Equal(t, "updated summary", checks[c.Name].Summary)
	})

	t.Run("update unknown rejected", func(t *testing.T) {
		unknown := c
		unknown.Name = "no_such_check"
		err := s.UpdateAdvisorCheck(ctx, unknown)
		require.Error(t, err)
		assert.Equal(t, codes.NotFound, status.Code(err))
	})

	t.Run("delete", func(t *testing.T) {
		err := s.DeleteAdvisorCheck(ctx, c.Name)
		require.NoError(t, err)

		checks, err := s.GetChecks()
		require.NoError(t, err)
		assert.NotContains(t, checks, c.Name)
	})

	t.Run("delete unknown rejected", func(t *testing.T) {
		err := s.DeleteAdvisorCheck(ctx, "no_such_check")
		require.Error(t, err)
		assert.Equal(t, codes.NotFound, status.Code(err))
	})
}

func TestTestAdvisorCheck(t *testing.T) {
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
	})

	db := reform.NewDB(sqlDB, postgresql.Dialect, nil)
	ctx := t.Context()

	s := New(db, nil, vmClient, clickhouseDB)

	c := loadTestCheck(t)
	c.Name = "custom_test_dry_run"

	t.Run("invalid check rejected", func(t *testing.T) {
		invalid := c
		invalid.Script = ""

		res, output, err := s.TestAdvisorCheck(ctx, invalid, "svc-1")
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
		assert.Nil(t, res)
		assert.Empty(t, output)
	})

	t.Run("unknown check technology rejected", func(t *testing.T) {
		unknown := c
		unknown.Technology = "unknown"

		res, output, err := s.TestAdvisorCheck(ctx, unknown, "svc-1")
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
		assert.Nil(t, res)
		assert.Empty(t, output)
	})

	t.Run("unknown service rejected", func(t *testing.T) {
		res, output, err := s.TestAdvisorCheck(ctx, c, "no-such-service")
		require.Error(t, err)
		assert.Equal(t, codes.NotFound, status.Code(err))
		assert.Nil(t, res)
		assert.Empty(t, output)
	})

	// ineligible-service diagnosis: each case gets its own precise error
	pgCheck := check.Check{
		Name:        "custom_test_diagnosis",
		Summary:     "Diagnosis probe",
		Description: "Diagnosis probe",
		Category:    "test",
		Technology:  check.PostgreSQL,
		Queries:     []check.Query{{Type: check.PostgreSQLSelect, Query: "1"}},
		Script:      "def check_context(docs, context):\n    return []",
	}

	node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
		NodeName: "diagnosis-node",
	})
	require.NoError(t, err)

	mysqlSvc, err := models.AddNewService(db.Querier, models.MySQLServiceType, &models.AddDBMSServiceParams{
		ServiceName: "mysql-diagnosis-svc",
		NodeID:      node.NodeID,
		Address:     new("127.0.0.1"),
		Port:        new(uint16(3306)),
	})
	require.NoError(t, err)

	pgSvc, err := models.AddNewService(db.Querier, models.PostgreSQLServiceType, &models.AddDBMSServiceParams{
		ServiceName: "pg-diagnosis-no-agent",
		NodeID:      node.NodeID,
		Address:     new("127.0.0.1"),
		Port:        new(uint16(5432)),
	})
	require.NoError(t, err)

	internalPG, err := models.AddNewService(db.Querier, models.PostgreSQLServiceType, &models.AddDBMSServiceParams{
		ServiceName: models.PMMServerPostgreSQLServiceName,
		NodeID:      node.NodeID,
		Address:     new("127.0.0.1"),
		Port:        new(uint16(5432)),
	})
	require.NoError(t, err)

	t.Run("internal PMM Server PostgreSQL rejected", func(t *testing.T) {
		res, output, err := s.TestAdvisorCheck(ctx, pgCheck, internalPG.ServiceID)
		require.Error(t, err)
		assert.Equal(t, codes.FailedPrecondition, status.Code(err))
		assert.Equal(t,
			"PMM Server's internal PostgreSQL database cannot be targeted by advisor checks",
			status.Convert(err).Message())
		assert.Nil(t, res)
		assert.Empty(t, output)
	})

	t.Run("service of another type rejected", func(t *testing.T) {
		res, output, err := s.TestAdvisorCheck(ctx, pgCheck, mysqlSvc.ServiceID)
		require.Error(t, err)
		assert.Equal(t, codes.FailedPrecondition, status.Code(err))
		assert.Equal(t,
			"Service 'mysql-diagnosis-svc' is a mysql service, but this check targets postgresql services",
			status.Convert(err).Message())
		assert.Nil(t, res)
		assert.Empty(t, output)
	})

	t.Run("service without pmm-agent rejected", func(t *testing.T) {
		res, output, err := s.TestAdvisorCheck(ctx, pgCheck, pgSvc.ServiceID)
		require.Error(t, err)
		assert.Equal(t, codes.FailedPrecondition, status.Code(err))
		assert.Equal(t,
			"Service 'pg-diagnosis-no-agent' has no compatible pmm-agent: it may be missing, disconnected or outdated",
			status.Convert(err).Message())
		assert.Nil(t, res)
		assert.Empty(t, output)
	})

	// keep last: it flips the shared test DB settings
	t.Run("advisors disabled", func(t *testing.T) {
		settings, err := models.GetSettings(db)
		require.NoError(t, err)

		settings.Advisors.Enabled = new(false)
		err = models.SaveSettings(db, settings)
		require.NoError(t, err)

		res, output, err := s.TestAdvisorCheck(ctx, c, "svc-1")
		require.ErrorIs(t, err, services.ErrAdvisorsDisabled)
		assert.Nil(t, res)
		assert.Empty(t, output)
	})
}

func TestNewInitializesRunLoopDeps(t *testing.T) {
	t.Parallel()
	// New must set up the wake-up channel StartChecks signals and the executor
	// the run loop calls, before Run starts the loop.
	s := New(nil, nil, nil, nil)
	require.NotNil(t, s.wakeCh)
	require.NotNil(t, s.execute)
	require.NotNil(t, s.now)
}

func TestFilterChecks(t *testing.T) {
	t.Parallel()

	valid := []check.Check{
		{Name: "MySQL check V2", Version: 2, Queries: []check.Query{{Type: check.MySQLShow}, {Type: check.MySQLSelect}}},
		{Name: "PostgreSQL check V2", Version: 2, Queries: []check.Query{{Type: check.PostgreSQLShow}, {Type: check.PostgreSQLSelect}}},
		{Name: "MongoDB check V2", Version: 2, Queries: []check.Query{{Type: check.MongoDBBuildInfo}, {Type: check.MongoDBGetParameter}, {Type: check.MongoDBGetCmdLineOpts}}},
	}

	invalid := []check.Check{
		{Name: "unsupported version", Version: check.MaxSupportedVersion + 1, Queries: []check.Query{{Type: check.MySQLShow}}},
		{Name: "unsupported type", Version: 2, Queries: []check.Query{{Type: check.Type("RedisInfo")}}},
		{Name: "partially unsupported type", Version: 2, Queries: []check.Query{{Type: check.MySQLShow}, {Type: check.Type("RedisInfo")}}},
	}

	s := New(nil, nil, vmClient, clickhouseDB)
	actual := s.filterSupportedChecks(slices.Concat(valid, invalid))
	assert.Equal(t, valid, actual)
}

func TestActionError(t *testing.T) {
	t.Parallel()

	t.Run("arbiter", func(t *testing.T) {
		t.Parallel()

		msg := agentv1.MongoDBArbiterUnauthorized + ": (Unauthorized) Command buildInfo requires authentication"
		err := actionError("id", msg)
		require.ErrorIs(t, err, errMongoDBArbiter)
		assert.EqualError(t, err, "action id failed: "+msg)
	})

	t.Run("other", func(t *testing.T) {
		t.Parallel()

		msg := "(Unauthorized) Command buildInfo requires authentication"
		err := actionError("id", msg)
		require.NotErrorIs(t, err, errMongoDBArbiter)
		assert.EqualError(t, err, "action id failed: "+msg)
	})
}

func TestMinPMMAgents(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		check      check.Check
		minVersion *version.Parsed
	}{
		{name: "MySQLShow", minVersion: pmmAgent3_0_0, check: check.Check{Version: 2, Queries: []check.Query{{Type: check.MySQLShow}}}},
		{name: "MySQLSelect", minVersion: pmmAgent3_0_0, check: check.Check{Version: 2, Queries: []check.Query{{Type: check.MySQLSelect}}}},
		{name: "PostgreSQLShow", minVersion: pmmAgent3_0_0, check: check.Check{Version: 2, Queries: []check.Query{{Type: check.PostgreSQLShow}}}},
		{name: "PostgreSQLSelect", minVersion: pmmAgent3_0_0, check: check.Check{Version: 2, Queries: []check.Query{{Type: check.PostgreSQLSelect}}}},
		{name: "MongoDBGetParameter", minVersion: pmmAgent3_0_0, check: check.Check{Version: 2, Queries: []check.Query{{Type: check.MongoDBGetParameter}}}},
		{name: "MongoDBBuildInfo", minVersion: pmmAgent3_0_0, check: check.Check{Version: 2, Queries: []check.Query{{Type: check.MongoDBBuildInfo}}}},
		{name: "MongoDBGetCmdLineOpts", minVersion: pmmAgent3_0_0, check: check.Check{Version: 2, Queries: []check.Query{{Type: check.MongoDBGetCmdLineOpts}}}},
		{name: "MySQL Technology", minVersion: pmmAgent3_0_0, check: check.Check{Version: 2, Queries: []check.Query{{Type: check.MySQLShow}, {Type: check.MySQLSelect}}}},
		{name: "MongoDB Technology", minVersion: pmmAgent3_0_0, check: check.Check{Version: 2, Queries: []check.Query{{Type: check.MongoDBBuildInfo}, {Type: check.MongoDBGetParameter}, {Type: check.MongoDBGetCmdLineOpts}}}},
		{name: "PostgreSQL Technology", minVersion: pmmAgent3_0_0, check: check.Check{Version: 2, Queries: []check.Query{{Type: check.PostgreSQLShow}, {Type: check.PostgreSQLSelect}}}},
	}

	s := New(nil, nil, vmClient, clickhouseDB)

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.minVersion, s.minPMMAgentVersion(test.check))
		})
	}
}

func setup(t *testing.T, db *reform.DB, serviceName, nodeID, pmmAgentVersion string) {
	t.Helper()
	pmmAgent, err := models.CreatePMMAgent(db.Querier, nodeID, nil)
	require.NoError(t, err)

	pmmAgent.Version = pointer.ToStringOrNil(pmmAgentVersion)
	err = db.Update(pmmAgent)
	require.NoError(t, err)

	mysql, err := models.AddNewService(db.Querier, models.MySQLServiceType, &models.AddDBMSServiceParams{
		ServiceName: serviceName,
		NodeID:      nodeID,
		Address:     new("127.0.0.1"),
		Port:        new(uint16(3306)),
	})
	require.NoError(t, err)

	_, err = models.CreateAgent(db.Querier, models.MySQLdExporterType, &models.CreateAgentParams{
		PMMAgentID: pmmAgent.AgentID,
		ServiceID:  mysql.ServiceID,
	})
	require.NoError(t, err)
}

// setupClients configures actual vm and clickhouse clients for tests that need them.
func setupClients(t *testing.T) {
	t.Helper()
	vmAddr := "http://127.0.0.1:9090/prometheus/"
	clickhouseDSN := "tcp://127.0.0.1:9000/pmm"

	client, err := metrics.NewClient(metrics.Config{Address: vmAddr})
	require.NoError(t, err)
	vmClient = v1.NewAPI(client)

	clickhouseDB, err = sql.Open("clickhouse", clickhouseDSN)
	require.NoError(t, err)

	clickhouseDB.SetConnMaxLifetime(0)
}

func TestFindTargets(t *testing.T) {
	t.Parallel()
	sqlDB := testdb.Open(t, models.SetupFixtures, nil)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
	})

	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	s := New(db, nil, vmClient, clickhouseDB)

	t.Run("unknown service", func(t *testing.T) {
		t.Parallel()

		targets, unreachable, err := s.findTargets(t.Context(), models.PostgreSQLServiceType, nil, nil)
		require.NoError(t, err)
		assert.Empty(t, targets)
		assert.Empty(t, unreachable)
	})

	t.Run("different pmm agent versions", func(t *testing.T) {
		t.Parallel()

		node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
			NodeName: "test-node",
		})
		require.NoError(t, err)

		setup(t, db, "mysql1", node.NodeID, "")
		setup(t, db, "mysql2", node.NodeID, "2.5.0")
		setup(t, db, "mysql3", node.NodeID, "2.6.0")
		setup(t, db, "mysql4", node.NodeID, "2.6.1")
		setup(t, db, "mysql5", node.NodeID, "2.7.0")

		// mysql1's pmm-agent never reported a version, so a version requirement
		// makes it unreachable; older pmm-agents leave the check not applicable
		tests := []struct {
			name               string
			minRequiredVersion *version.Parsed
			count              int
			unreachable        int
		}{
			{"without version", nil, 5, 0},
			{"version 2.5.0", version.MustParse("2.5.0"), 4, 1},
			{"version 2.6.0", version.MustParse("2.6.0"), 3, 1},
			{"version 2.6.1", version.MustParse("2.6.1"), 2, 1},
			{"version 2.7.0", version.MustParse("2.7.0"), 1, 1},
			{"version 2.9.0", version.MustParse("2.9.0"), 0, 1},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()

				targets, unreachable, err := s.findTargets(t.Context(), models.MySQLServiceType, test.minRequiredVersion, nil)
				require.NoError(t, err)
				assert.Len(t, targets, test.count)
				require.Len(t, unreachable, test.unreachable)
				for _, u := range unreachable {
					assert.Equal(t, "mysql1", u.target.ServiceName)
					assert.Equal(t, "test-node", u.target.NodeName)
					assert.ErrorContains(t, u.err, "has not reported its version")
				}
			})
		}
	})
}

func TestFindTargetsSkipsOnlyInternalPostgreSQL(t *testing.T) {
	// NOTE: no t.Parallel() - testdb.Open recreates a single shared database, so concurrent
	// testdb tests collide.
	sqlDB := testdb.Open(t, models.SetupFixtures, nil)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
	})

	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	s := New(db, nil, vmClient, clickhouseDB)

	// A user service registered on the PMM Server node must still be a valid target.
	setup(t, db, "mysql-on-pmm-node", models.PMMServerNodeID, "")

	mysqlTargets, _, err := s.findTargets(t.Context(), models.MySQLServiceType, nil, nil)
	require.NoError(t, err)
	require.Len(t, mysqlTargets, 1)
	assert.Equal(t, "mysql-on-pmm-node", mysqlTargets[0].ServiceName)

	// PMM Server's internal PostgreSQL must be skipped, leaving no PostgreSQL targets.
	pgTargets, pgUnreachable, err := s.findTargets(t.Context(), models.PostgreSQLServiceType, nil, nil)
	require.NoError(t, err)
	assert.Empty(t, pgTargets)
	assert.Empty(t, pgUnreachable)
}

func TestListTestTargets(t *testing.T) {
	// NOTE: no t.Parallel() - testdb.Open recreates a single shared database, so concurrent
	// testdb tests collide.
	sqlDB := testdb.Open(t, models.SetupFixtures, nil)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
	})

	db := reform.NewDB(sqlDB, postgresql.Dialect, nil)

	s := New(db, nil, vmClient, clickhouseDB)

	setup(t, db, "mysql-b", models.PMMServerNodeID, "")
	setup(t, db, "mysql-a", models.PMMServerNodeID, "")

	targets, err := s.ListTestTargets(t.Context(), check.MySQL)
	require.NoError(t, err)
	require.Len(t, targets, 2)
	// sorted by service name
	assert.Equal(t, "mysql-a", targets[0].ServiceName)
	assert.Equal(t, "mysql-b", targets[1].ServiceName)

	// the internal PMM Server PostgreSQL is monitored but not a target
	pgTargets, err := s.ListTestTargets(t.Context(), check.PostgreSQL)
	require.NoError(t, err)
	assert.Empty(t, pgTargets)

	// unknown technology rejected
	_, err = s.ListTestTargets(t.Context(), check.Technology("unknown"))
	require.Error(t, err)
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
}

func TestListServices(t *testing.T) {
	// NOTE: no t.Parallel() - testdb.Open recreates a single shared database, so concurrent
	// testdb tests collide.
	sqlDB := testdb.Open(t, models.SetupFixtures, nil)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
	})

	db := reform.NewDB(sqlDB, postgresql.Dialect, nil)

	s := New(db, nil, vmClient, clickhouseDB)

	setup(t, db, "mysql-b", models.PMMServerNodeID, "")

	node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{NodeName: "mongo-node"})
	require.NoError(t, err)
	// no pmm-agent: the listing covers services checks cannot reach yet
	_, err = models.AddNewService(db.Querier, models.MongoDBServiceType, &models.AddDBMSServiceParams{
		ServiceName: "mongo-a",
		NodeID:      node.NodeID,
		Environment: "prod",
		Cluster:     "rs0",
		Address:     new("127.0.0.1"),
		Port:        new(uint16(27017)),
	})
	require.NoError(t, err)
	_, err = models.AddNewService(db.Querier, models.ProxySQLServiceType, &models.AddDBMSServiceParams{
		ServiceName: "proxysql-a",
		NodeID:      node.NodeID,
		Address:     new("127.0.0.1"),
		Port:        new(uint16(6032)),
	})
	require.NoError(t, err)

	targets, err := s.ListServices(t.Context())
	require.NoError(t, err)
	// sorted by name; no ProxySQL, no internal PMM Server PostgreSQL
	require.Len(t, targets, 2)
	assert.Equal(t, "mongo-a", targets[0].ServiceName)
	assert.Equal(t, models.MongoDBServiceType, targets[0].ServiceType)
	assert.Equal(t, "mongo-node", targets[0].NodeName)
	assert.Equal(t, "prod", targets[0].Environment)
	assert.Equal(t, "rs0", targets[0].Cluster)
	assert.Equal(t, "mysql-b", targets[1].ServiceName)
	assert.Equal(t, models.MySQLServiceType, targets[1].ServiceType)
	assert.Equal(t, "pmm-server", targets[1].NodeName)
}

func TestGetSettings(t *testing.T) {
	// NOTE: no t.Parallel() - testdb.Open recreates a single shared database, so concurrent
	// testdb tests collide.
	sqlDB := testdb.Open(t, models.SetupFixtures, nil)
	t.Cleanup(func() {
		require.NoError(t, sqlDB.Close())
	})

	db := reform.NewDB(sqlDB, postgresql.Dialect, nil)

	s := New(db, nil, vmClient, clickhouseDB)

	// severities never configured resolve to the ones a run emails
	settings, err := s.GetSettings(t.Context())
	require.NoError(t, err)
	assert.Equal(t, models.DefaultAdvisorNotificationSeverities(), settings.AdvisorNotifications.Severities)
}

func TestFilterChecksByName(t *testing.T) {
	t.Parallel()
	s := New(nil, nil, vmClient, clickhouseDB)

	checks := map[string]check.Check{
		"a": {Name: "a"},
		"b": {Name: "b"},
		"c": {Name: "c"},
	}

	assert.Equal(t, checks, s.filterChecks(checks, nil, nil))
	assert.Equal(t, map[string]check.Check{"a": checks["a"], "c": checks["c"]}, s.filterChecks(checks, nil, []string{"a", "c", "gone"}))
	assert.Equal(t, map[string]check.Check{"a": checks["a"], "c": checks["c"]}, s.filterChecks(checks, []string{"b"}, nil))
	assert.Equal(t, map[string]check.Check{"c": checks["c"]}, s.filterChecks(checks, []string{"a"}, []string{"a", "c"}))
	assert.Empty(t, s.filterChecks(checks, nil, []string{"gone"}))
}

func TestFillQueryPlaceholders(t *testing.T) {
	t.Parallel()

	type testCase struct {
		name         string
		query        string
		placeholders queryPlaceholders
		expected     string
		errString    string
	}

	target := services.Target{
		ServiceID:   "test_service_id",
		ServiceName: "service_name",
		NodeName:    "node_name",
	}

	cases := []testCase{
		{
			name:     "vm query with placeholders",
			query:    "some query with service={{ .ServiceName }} and node={{ .NodeName }}",
			expected: "some query with service=service_name and node=node_name",
			placeholders: queryPlaceholders{
				ServiceName: target.ServiceName,
				NodeName:    target.NodeName,
			},
		},
		{
			name:     "clickhouse query with placeholders",
			query:    "m_docs_scanned FROM metrics WHERE service_id='{{.ServiceID}}' AND period_start >= subtractHours(now(), 1) AND col1 < 10",
			expected: "m_docs_scanned FROM metrics WHERE service_id='test_service_id' AND period_start >= subtractHours(now(), 1) AND col1 < 10",
			placeholders: queryPlaceholders{
				ServiceID: target.ServiceID,
			},
		},
		{
			name:     "vm query without placeholders",
			query:    "some query",
			expected: "some query",
			placeholders: queryPlaceholders{
				ServiceName: target.ServiceName,
				NodeName:    target.NodeName,
			},
		},
		{
			name:     "clickhouse query without placeholders",
			query:    "fingerprint FROM metrics",
			expected: "fingerprint FROM metrics",
			placeholders: queryPlaceholders{
				ServiceID: target.ServiceID,
			},
		},
		{
			name:  "unknown placeholder in query",
			query: "some query with service={{ .ServiceName }} and os={{ .OS }}",
			placeholders: queryPlaceholders{
				ServiceName: target.ServiceName,
			},
			errString: "failed to fill query placeholders: template: query:1:53: executing \"query\" at <.OS>: can't evaluate field OS in type checks.queryPlaceholders",
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			actual, err := fillQueryPlaceholders(tt.query, tt.placeholders)
			if tt.errString == "" {
				require.NoError(t, err)
				assert.Equal(t, tt.expected, actual)
			} else {
				require.Error(t, err)
				require.ErrorContains(t, err, tt.errString)
			}
		})
	}
}

// queryRecorder is a VictoriaMetrics API that records the queries it receives and returns no data.
type queryRecorder struct {
	v1.API

	queries []string
}

func (r *queryRecorder) Query(_ context.Context, query string, _ time.Time, _ ...v1.Option) (model.Value, v1.Warnings, v1.Infos, error) {
	r.queries = append(r.queries, query)
	return model.Vector{}, nil, nil, nil
}

func (r *queryRecorder) QueryRange(_ context.Context, query string, _ v1.Range, _ ...v1.Option) (model.Value, v1.Warnings, v1.Infos, error) {
	r.queries = append(r.queries, query)
	return model.Matrix{}, nil, nil, nil
}

func TestMetricsQueryPlaceholders(t *testing.T) {
	t.Parallel()

	vm := &queryRecorder{}
	s := &Service{vmClient: vm}
	target := services.Target{
		ServiceID:   "test_service_id",
		ServiceName: "service_name",
		NodeName:    "node_name",
	}
	const query = `m{service_id="{{.ServiceID}}", service_name="{{.ServiceName}}", node_name="{{.NodeName}}"}`
	const want = `m{service_id="test_service_id", service_name="service_name", node_name="node_name"}`

	_, err := s.executeMetricsInstantQuery(t.Context(), check.Query{Type: check.MetricsInstant, Query: query}, target)
	require.NoError(t, err)

	_, err = s.executeMetricsRangeQuery(t.Context(), check.Query{
		Type:       check.MetricsRange,
		Query:      query,
		Parameters: map[check.Parameter]string{check.Range: "1h", check.Step: "15m"},
	}, target)
	require.NoError(t, err)

	assert.Equal(t, []string{want, want}, vm.queries)
}

func TestGroupChecksByDB(t *testing.T) {
	t.Parallel()

	checks := map[string]check.Check{
		"mysql_1":            {Name: "mysql_1", Version: 2, Technology: check.MySQL},
		"mysql_2":            {Name: "mysql_2", Version: 2, Technology: check.MySQL},
		"mysql_3":            {Name: "mysql_3", Version: 2, Technology: check.MySQL},
		"postgresql_1":       {Name: "postgresql_1", Version: 2, Technology: check.PostgreSQL},
		"postgresql_2":       {Name: "postgresql_2", Version: 2, Technology: check.PostgreSQL},
		"postgresql_3":       {Name: "postgresql_3", Version: 2, Technology: check.PostgreSQL},
		"mongodb_1":          {Name: "mongodb_1", Version: 2, Technology: check.MongoDB},
		"mongodb_2":          {Name: "mongodb_2", Version: 2, Technology: check.MongoDB},
		"mongodb_3":          {Name: "mongodb_3", Version: 2, Technology: check.MongoDB},
		"mongodb_4":          {Name: "mongodb_4", Version: 2, Technology: check.MongoDB},
		"mongodb_5":          {Name: "mongodb_5", Version: 2, Technology: check.MongoDB},
		"mongodb_6":          {Name: "mongodb_6", Version: 2, Technology: check.MongoDB},
		"missing technology": {Name: "missing technology", Version: 2},
		"unknown technology": {Name: "unknown technology", Version: 2, Technology: check.Technology("RedisTechnology")},
	}

	l := logrus.WithField("component", "tests")
	mySQLChecks, postgreSQLChecks, mongoDBChecks := groupChecksByDB(l, checks)

	// checks with a missing or unknown technology are skipped
	require.Len(t, mySQLChecks, 3)
	require.Len(t, postgreSQLChecks, 3)
	require.Len(t, mongoDBChecks, 6)

	assert.Equal(t, check.MySQL, mySQLChecks["mysql_1"].Technology)
	assert.Equal(t, check.PostgreSQL, postgreSQLChecks["postgresql_1"].Technology)
	assert.Equal(t, check.MongoDB, mongoDBChecks["mongodb_1"].Technology)
}

func TestValidateAdvisorSeverity(t *testing.T) {
	t.Parallel()

	for _, s := range []common.Severity{common.Critical, common.Error, common.Warning, common.Info} {
		require.NoError(t, validateAdvisorSeverity(s))
	}

	for _, s := range []common.Severity{common.Emergency, common.Alert, common.Notice, common.Debug, common.Unknown} {
		err := validateAdvisorSeverity(s)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "use one of: critical, error, warning, info")
	}
}
