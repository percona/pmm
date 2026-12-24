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

package om

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/AlekSi/pointer"
	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
)

func TestStepBootstrapTick(t *testing.T) {
	t.Run("does not poll om_bootstrap while OpenManager is off", func(t *testing.T) {
		db := storeTestDB(t)
		stub := newSEPStub(t, http.StatusOK, `{"items": [], "total": 0}`)
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")

		svc.beginTick(models.Now())
		svc.registrationFailingSince = map[string]time.Time{"run-abc": time.Now()}

		svc.stepBootstrapTick(asService(t.Context()))

		assert.Empty(t, stub.calls)
		assert.True(t, svc.tickStartedAt.IsZero(), "a paused stepper looks at every run again before settling one")
		assert.Empty(t, svc.registrationFailingSince)
	})

	t.Run("polls om_bootstrap while OpenManager is on", func(t *testing.T) {
		db := storeTestDB(t)
		_, err := models.UpdateSettings(db.Querier, &models.ChangeSettingsParams{EnableOM: new(true)})
		require.NoError(t, err)
		stub := newSEPStub(t, http.StatusOK, `{"items": [], "total": 0}`)
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")

		svc.stepBootstrapTick(asService(t.Context()))

		assert.NotEmpty(t, stub.calls)
		assert.False(t, svc.tickStartedAt.IsZero())
	})

	t.Run("forgets what it remembered when it starts, as on a new leader", func(t *testing.T) {
		svc := &Service{l: logrus.WithField("test", t.Name())}
		svc.beginTick(models.Now())
		svc.registrationFailingSince = map[string]time.Time{"run-abc": time.Now()}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		svc.RunBootstrapStepper(ctx)

		assert.True(t, svc.tickStartedAt.IsZero())
		assert.Empty(t, svc.registrationFailingSince)
	})
}

// unregisteredRunsDB is a database in which PMM has registered no bootstrap run, read once.
func unregisteredRunsDB(t *testing.T) *reform.DB {
	t.Helper()

	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, mock.ExpectationsWereMet())
		_ = sqlDB.Close()
	})
	mock.ExpectQuery("WHERE registered_at IS NOT NULL").WillReturnRows(sqlmock.NewRows([]string{"run_id"}))
	return reform.NewDB(sqlDB, postgresql.Dialect, nil)
}

func TestStepBootstrapRuns(t *testing.T) {
	t.Parallel()

	t.Run("forgets a failed cancel once its run is no longer running", func(t *testing.T) {
		t.Parallel()

		stub := newSEPStub(t, http.StatusOK, `[]`)
		svc := (&Service{db: unregisteredRunsDB(t), l: logrus.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")
		svc.cancelFailing = map[string]struct{}{"run-abc": {}}

		svc.stepBootstrapRuns(asService(t.Context()))

		assert.Empty(t, svc.cancelFailing)
	})

	t.Run("stays quiet about a running run whose cancel still fails", func(t *testing.T) {
		t.Parallel()

		stub := newSEPStubSeqCodes(t,
			[]int{http.StatusOK, http.StatusOK, http.StatusInternalServerError, http.StatusOK},
			[]string{
				`[{"id": "run-abc", "status": "running"}]`,
				`{"id": "run-abc", "status": "running", "run_steps": [{"name": "rs_initiate", "status": "pending"}]}`,
				`{}`,
				`[]`,
			})
		logger, hook := logrustest.NewNullLogger()
		logger.SetLevel(logrus.DebugLevel)
		svc := (&Service{db: unregisteredRunsDB(t), l: logrus.NewEntry(logger)}).
			WithBootstrapSource(stub.server.URL, "test-token")
		svc.cancelFailing = map[string]struct{}{"run-abc": {}}

		svc.stepBootstrapRuns(asService(t.Context()))

		require.Len(t, stub.calls, 4)
		assert.Equal(t, "/api/apps/om_bootstrap/runs/run-abc:cancel", stub.calls[2].path)
		assert.Equal(t, map[string]struct{}{"run-abc": {}}, svc.cancelFailing)
		assert.Empty(t, hook.AllEntries())
	})
}

func TestInitiateReplicaSetCredentials(t *testing.T) {
	storedSecret := func(t *testing.T, db *reform.DB) {
		t.Helper()
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: bootstrapMongoDBUsername,
			MongoDBPassword: "monitoring-secret",
			KeyFile:         "keyfile-content",
			AdminUsername:   "dba",
			AdminPassword:   "chosen-secret",
		}))
	}
	runWithStep := func(status string, attempts int) string {
		return fmt.Sprintf(`{"id": "run-abc", "status": "running", "install_method": "packages", "os": "ubuntu",
		  "mongodb_version": "7.0.8", "replica_set_name": "rs-test", "started_at": "2026-01-01T00:00:00Z", "hosts": [],
		  "run_steps": [{"name": "initiate_replica_set", "status": %q, "attempt_count": %d}]}`, status, attempts)
	}

	t.Run("supplies both users' credentials until the step has used them", func(t *testing.T) {
		db := storeTestDB(t)
		storedSecret(t, db)
		stub := newSEPStub(t, http.StatusOK, runWithStep(bootstrapStepSucceeded, 1))
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")

		named := &extensionsBootstrapRun{ID: "run-abc", CreateAdminUser: true}
		params, err := svc.paramsForStep(asService(t.Context()), named, initiateReplicaSetStep)
		require.NoError(t, err)
		assert.Equal(t, map[string]string{
			"admin_username":      "dba",
			"admin_password":      "chosen-secret",
			"monitoring_username": bootstrapMongoDBUsername,
			"monitoring_password": "monitoring-secret",
		}, params)

		svc.stepBootstrapRun(asService(t.Context()), "run-abc")

		secret, err := models.FindOmBootstrapSecretByRunID(db.Querier, "run-abc")
		require.NoError(t, err)
		assert.Empty(t, secret.AdminPassword)
		assert.Equal(t, "monitoring-secret", secret.MongoDBPassword.Reveal(), "the exporter still needs its own password")
		_, err = svc.paramsForStep(asService(t.Context()), named, initiateReplicaSetStep)
		require.ErrorIs(t, err, errAdminPasswordGone)
	})

	t.Run("sends the administrator's credentials again to a retry", func(t *testing.T) {
		db := storeTestDB(t)
		storedSecret(t, db)
		stub := newSEPStub(t, http.StatusOK, runWithStep(bootstrapStepFailed, 1))
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")

		svc.stepBootstrapRun(asService(t.Context()), "run-abc")

		secret, err := models.FindOmBootstrapSecretByRunID(db.Querier, "run-abc")
		require.NoError(t, err)
		assert.Equal(t, "chosen-secret", secret.AdminPassword.Reveal())
		require.Len(t, stub.calls, 2)
		assert.Equal(t, "/api/apps/om_bootstrap/runs/run-abc/run-steps/initiate_replica_set:dispatch", stub.calls[1].path)
		assert.Contains(t, stub.calls[1].body, `"admin_password":"chosen-secret"`)
	})

	t.Run("generates a temporary administrator for a run that names none", func(t *testing.T) {
		db := storeTestDB(t)
		svc := &Service{db: db, l: logrus.WithField("test", t.Name())}

		run := &extensionsBootstrapRun{ID: "run-abc"}

		keyFile, err := svc.paramsForStep(asService(t.Context()), run, "distribute_keyfile")
		require.NoError(t, err)
		require.NotEmpty(t, keyFile["key_file_content"])
		params, err := svc.paramsForStep(asService(t.Context()), run, initiateReplicaSetStep)
		require.NoError(t, err)

		assert.Equal(t, bootstrapAdminUsername, params["admin_username"])
		assert.Equal(t, bootstrapMongoDBUsername, params["monitoring_username"])
		assert.NotEmpty(t, params["admin_password"])
		assert.NotEqual(t, params["admin_password"], params["monitoring_password"])
	})

	t.Run("generates no administrator for a run that named one but has no stored secret", func(t *testing.T) {
		db := storeTestDB(t)
		svc := &Service{db: db, l: logrus.WithField("test", t.Name())}
		run := &extensionsBootstrapRun{ID: "run-abc", CreateAdminUser: true}

		keyFile, err := svc.paramsForStep(asService(t.Context()), run, "distribute_keyfile")
		require.NoError(t, err)
		require.NotEmpty(t, keyFile["key_file_content"])
		_, err = svc.paramsForStep(asService(t.Context()), run, initiateReplicaSetStep)
		require.ErrorIs(t, err, errAdminPasswordGone)

		secret, err := models.FindOmBootstrapSecretByRunID(db.Querier, "run-abc")
		require.NoError(t, err)
		assert.Empty(t, secret.AdminUsername)
		assert.Empty(t, secret.AdminPassword)
	})

	t.Run("cancels a run whose administrator password is not stored", func(t *testing.T) {
		stub := newSEPStub(t, http.StatusOK, `{"id": "run-abc", "status": "running", "cancel_requested": true,
		  "install_method": "packages", "os": "ubuntu", "mongodb_version": "7.0.8", "replica_set_name": "rs-test",
		  "started_at": "2026-01-01T00:00:00Z", "hosts": [], "run_steps": []}`)
		svc := (&Service{db: storeTestDB(t), l: logrus.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")

		svc.dispatchRunStep(asService(t.Context()), &extensionsBootstrapRun{ID: "run-abc"}, initiateReplicaSetStep)

		require.Len(t, stub.calls, 1)
		assert.Equal(t, "/api/apps/om_bootstrap/runs/run-abc:cancel", stub.calls[0].path)
	})
}

func TestCompleteSucceededRun(t *testing.T) {
	t.Run("triggers a scoped inventory refresh only for hosts the inventory app has not confirmed yet", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		node01, _ := registerTestNode(t, db, "node01")
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: "admin",
			MongoDBPassword: "secret",
			KeyFile:         "keyfile-content",
		}))

		stub := newSEPStubSeq(
			t, http.StatusOK,
			fmt.Sprintf(
				`{"items": [
					{"node_id": %q, "executor_host": "node00", "services": [{"service_id": "s1", "name": "node00-mongod", "port": 27017}]},
					{"node_id": %q, "executor_host": "node01", "services": []}
				], "total": 2, "offset": 0, "limit": 200}`, node00, node01,
			),
			`{}`,
		)
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token")

		run := &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			Hosts: []extensionsBootstrapHost{
				{Host: "node00"},
				{Host: "node01"},
			},
		}
		stepSucceededRun(t, svc, run)

		services, err := models.FindServices(db.Querier, models.ServiceFilters{NodeID: node00})
		require.NoError(t, err)
		assert.Len(t, services, 1, "node00 should still be registered")
		services, err = models.FindServices(db.Querier, models.ServiceFilters{NodeID: node01})
		require.NoError(t, err)
		assert.Len(t, services, 1, "node01 should still be registered")

		require.Len(t, stub.calls, 3)
		assert.Equal(t, "/api/apps/om_inventory/hosts", stub.calls[0].path)
		// The sync must precede the probe: the probe reads the app's own service copy, which only PMMSyncer fills.
		assert.Equal(t, "/api/apps/inventory/sync/", stub.calls[1].path)
		assert.JSONEq(t, `{"syncer": "`+pmmSyncerName+`"}`, stub.calls[1].body)
		assert.Equal(t, "/api/apps/om_inventory/runs", stub.calls[2].path)
		assert.JSONEq(t, `{"node_ids": ["`+node01+`"]}`, stub.calls[2].body)
	})

	t.Run("keeps an unconfirmed run in the sweep even when both nudges were accepted", func(t *testing.T) {
		// The sync answers 202 and finishes in the background, so the probe after it can miss the new service.
		// node00 lists only someone else's service, which does not confirm the install's own.
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: "admin",
			MongoDBPassword: "secret",
			KeyFile:         "keyfile-content",
		}))

		stub := newSEPStub(t, http.StatusOK,
			fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": [{"service_id": "s9", "name": "other-mongod", "port": 27018}]}], "total": 1, "offset": 0, "limit": 200}`, node00))
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token")

		stepSucceededRun(t, svc, &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		})

		require.Len(t, stub.calls, 3)
		assert.Equal(t, "/api/apps/inventory/sync/", stub.calls[1].path)
		assert.JSONEq(t, `{"node_ids": ["`+node00+`"]}`, stub.calls[2].body)

		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.NotContains(t, registered, "run-abc",
			"an accepted sync and refresh do not mean the host is confirmed; the run must stay for the next tick")
	})

	t.Run("registers the other hosts of a run with a host it cannot register, and records that host once the window has passed", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		node01, _ := registerTestNode(t, db, "node01")
		addTestService(t, db, models.MongoDBServiceType, node01, "node01-mongod", "rs-other", new(uint16(27018)))
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: "admin",
			MongoDBPassword: "secret",
			KeyFile:         "keyfile-content",
		}))

		stub := newSEPStub(t, http.StatusOK,
			fmt.Sprintf(`{"items": [
				{"node_id": %q, "executor_host": "node00", "services": [{"service_id": "s1", "name": "node00-mongod", "port": 27017}]},
				{"node_id": %q, "executor_host": "node01", "services": [{"service_id": "s2", "name": "node01-mongod", "port": 27018}]}
			], "total": 2, "offset": 0, "limit": 200}`, node00, node01))
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token")

		run := &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}, {Host: "node01"}},
		}
		stepSucceededRun(t, svc, run)

		own, err := models.FindServiceByName(db.Querier, "node00-mongod")
		require.NoError(t, err)
		assert.Equal(t, node00, own.NodeID)
		services, err := models.FindServices(db.Querier, models.ServiceFilters{NodeID: node01})
		require.NoError(t, err)
		require.Len(t, services, 1, "node01 keeps only the colliding service")
		assert.Equal(t, uint16(27018), pointer.GetUint16(services[0].Port))

		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.NotContains(t, registered, "run-abc", "inside the window, a host that could not be registered keeps the run in the sweep")

		ageRegistration(t, svc, "run-abc")
		stepSucceededRun(t, svc, run)

		config, err := models.FindOmBootstrapRunConfigByRunID(db.Querier, "run-abc")
		require.NoError(t, err)
		assert.NotNil(t, config.RegisteredAt)
		assert.Equal(t, models.OmRegistrationErrors{
			"node01": "service node01-mongod already exists as a mongodb service on node node01, port 27018; " +
				"this install's mongod is on node node01, port 27017",
		}, config.RegistrationErrors)
	})

	t.Run("debounces the sync, so one bootstrap does not cause a pull per tick", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: "admin",
			MongoDBPassword: "secret",
			KeyFile:         "keyfile-content",
		}))

		stub := newSEPStub(t, http.StatusOK,
			fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": []}], "total": 1, "offset": 0, "limit": 200}`, node00))
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token")

		run := &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		}
		stepSucceededRun(t, svc, run)
		stepSucceededRun(t, svc, run)

		syncs := 0
		for _, c := range stub.calls {
			if c.path == "/api/apps/inventory/sync/" {
				syncs++
			}
		}
		assert.Equal(t, 1, syncs, "the second tick must reuse the pull already in flight")
	})

	t.Run("debounces the scoped refresh per node, so a held run does not re-probe every tick", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: "admin",
			MongoDBPassword: "secret",
			KeyFile:         "keyfile-content",
		}))

		stub := newSEPStub(t, http.StatusOK,
			fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": []}], "total": 1, "offset": 0, "limit": 200}`, node00))
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token")

		run := &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		}
		stepSucceededRun(t, svc, run)
		stepSucceededRun(t, svc, run)

		refreshes := 0
		for _, c := range stub.calls {
			if c.path == "/api/apps/om_inventory/runs" {
				refreshes++
			}
		}
		assert.Equal(t, 1, refreshes, "the second tick is inside inventoryRefreshDebounce for this node")

		// The debounce is per node, so a node not probed yet is still due.
		assert.Equal(t, []string{"other-node"}, svc.refreshDue([]string{node00, "other-node"}, time.Now()))
	})

	t.Run("falls back to syncing every syncer when the app does not know PMMSyncer by name", func(t *testing.T) {
		// An older PMM Extensions holds PMMSyncer under a different package path and answers 400 to pmmSyncerName.
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: "admin",
			MongoDBPassword: "secret",
			KeyFile:         "keyfile-content",
		}))

		hosts := fmt.Sprintf(
			`{"items": [{"node_id": %q, "executor_host": "node00", "services": []}], "total": 1, "offset": 0, "limit": 200}`, node00,
		)
		stub := newSEPStubSeqCodes(t,
			[]int{http.StatusOK, http.StatusBadRequest, http.StatusAccepted, http.StatusAccepted},
			[]string{hosts, `{"detail": "unknown syncer"}`, "", ""})
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token")

		stepSucceededRun(t, svc, &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		})

		require.Len(t, stub.calls, 4)
		assert.Equal(t, "/api/apps/inventory/sync/", stub.calls[1].path)
		assert.JSONEq(t, `{"syncer": "`+pmmSyncerName+`"}`, stub.calls[1].body)
		assert.Equal(t, "/api/apps/inventory/sync/", stub.calls[2].path)
		assert.JSONEq(t, `{}`, stub.calls[2].body, "an absent syncer runs every configured one")
		assert.Equal(t, "/api/apps/om_inventory/runs", stub.calls[3].path)
	})

	t.Run("retries the sync on the next tick when the request never reached the app", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: "admin",
			MongoDBPassword: "secret",
			KeyFile:         "keyfile-content",
		}))

		hosts := fmt.Sprintf(
			`{"items": [{"node_id": %q, "executor_host": "node00", "services": []}], "total": 1, "offset": 0, "limit": 200}`, node00,
		)
		stub := newSEPStubSeqCodes(t,
			[]int{http.StatusOK, http.StatusInternalServerError, http.StatusAccepted, http.StatusOK, http.StatusAccepted},
			[]string{hosts, `{"detail": "boom"}`, "", hosts, ""})
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token")

		run := &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		}
		stepSucceededRun(t, svc, run)
		stepSucceededRun(t, svc, run)

		syncs := 0
		for _, c := range stub.calls {
			if c.path == "/api/apps/inventory/sync/" {
				syncs++
			}
		}
		assert.Equal(t, 2, syncs, "a sync that failed must not hold the next tick off")
	})

	t.Run("triggers no refresh once the inventory app has confirmed every host", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: "admin",
			MongoDBPassword: "secret",
			KeyFile:         "keyfile-content",
		}))

		stub := newSEPStub(t, http.StatusOK,
			fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": [{"service_id": "s1", "name": "node00-mongod", "port": 27017}]}], "total": 1, "offset": 0, "limit": 200}`, node00))
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token")

		run := &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		}
		stepSucceededRun(t, svc, run)

		require.Len(t, stub.calls, 1, "no scoped refresh should be triggered")
		assert.Equal(t, "/api/apps/om_inventory/hosts", stub.calls[0].path)
	})

	t.Run("registers each host on the run's port and records the run, so the sweep stops revisiting it", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: "admin",
			MongoDBPassword: "secret",
			KeyFile:         "keyfile-content",
		}))

		stub := newSEPStub(t, http.StatusOK,
			fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": [{"service_id": "s1", "name": "node00-mongod", "port": 27018}]}], "total": 1, "offset": 0, "limit": 200}`, node00))
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token")

		stepSucceededRun(t, svc, &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27018,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		})

		services, err := models.FindServices(db.Querier, models.ServiceFilters{NodeID: node00})
		require.NoError(t, err)
		require.Len(t, services, 1)
		require.NotNil(t, services[0].Port)
		assert.Equal(t, uint16(27018), *services[0].Port)
		require.Len(t, stub.calls, 1, "the inventory app lists the service on 27018, so no sync or refresh")

		config, err := models.FindOmBootstrapRunConfigByRunID(db.Querier, "run-abc")
		require.NoError(t, err, "an unlabelled run gets its row on completion")
		assert.NotNil(t, config.RegisteredAt)
		assert.Empty(t, config.RegistrationErrors)

		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.Contains(t, registered, "run-abc")
	})

	t.Run("leaves a run whose host the inventory app has not seen for the next tick", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: "admin",
			MongoDBPassword: "secret",
			KeyFile:         "keyfile-content",
		}))

		// node01 has no inventory app row yet, so PMM cannot register it.
		stub := newSEPStubSeq(t, http.StatusOK,
			fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": []}], "total": 1, "offset": 0, "limit": 200}`, node00),
			`{}`)
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token")

		stepSucceededRun(t, svc, &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}, {Host: "node01"}},
		})

		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.NotContains(t, registered, "run-abc", "a run with an unregistered host has to come back next tick")
	})

	t.Run("records what it could not register once the window has passed and a later tick has looked again", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: "admin",
			MongoDBPassword: "secret",
			KeyFile:         "keyfile-content",
		}))

		stub := newSEPStub(t, http.StatusOK,
			fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": [{"service_id": "s1", "name": "node00-mongod", "port": 27017}]}], "total": 1, "offset": 0, "limit": 200}`, node00))
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token")
		run := &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}, {Host: "node01"}},
		}

		ageRegistration(t, svc, "run-abc")
		stepSucceededRun(t, svc, run)

		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.NotContains(t, registered, "run-abc", "a lookup taken before this tick's registrations cannot settle the run")

		stepSucceededRun(t, svc, run)

		config, err := models.FindOmBootstrapRunConfigByRunID(db.Querier, "run-abc")
		require.NoError(t, err)
		assert.NotNil(t, config.RegisteredAt)
		assert.Equal(t, models.OmRegistrationErrors{"node01": "This node isn't on the Nodes page. Reconnect it to PMM, then add its MongoDB service manually."}, config.RegistrationErrors)
	})

	t.Run("looks again after an outage that outlasted the window before recording what it could not register", func(t *testing.T) {
		for _, tc := range []struct {
			name          string
			tickedThrough bool
		}{
			{name: "after a restart"},
			{name: "while the stepper kept ticking", tickedThrough: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				db := storeTestDB(t)
				node00, _ := registerTestNode(t, db, "node00")
				require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
					RunID:           "run-abc",
					MongoDBUsername: "admin",
					MongoDBPassword: "secret",
					KeyFile:         "keyfile-content",
				}))

				stub := newSEPStub(t, http.StatusOK,
					fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": []}], "total": 1, "offset": 0, "limit": 200}`, node00))
				svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
					WithProbeSource(stub.server.URL, "test-token")
				run := &extensionsBootstrapRun{
					ID:             "run-abc",
					Status:         bootstrapRunSucceeded,
					ReplicaSetName: "rs-test",
					Port:           27017,
					Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
				}
				require.NoError(t, models.RecordOmBootstrapRunRegistrationCheck(db.Querier, "run-abc", models.OmRegistrationErrors{}))
				config, err := models.StartOmBootstrapRunRegistration(db.Querier, "run-abc")
				require.NoError(t, err)
				beforeOutage := models.Now().Add(-bootstrapInventoryRefreshWindow - time.Minute)
				config.RegistrationStartedAt = &beforeOutage
				config.RegistrationCheckedAt = &beforeOutage
				require.NoError(t, db.Update(config))
				if tc.tickedThrough {
					svc.beginTick(beforeOutage)
					svc.beginTick(models.Now().Add(-bootstrapPollInterval))
				}

				stepSucceededRun(t, svc, run)

				config, err = models.FindOmBootstrapRunConfigByRunID(db.Querier, "run-abc")
				require.NoError(t, err)
				assert.Nil(t, config.RegisteredAt, "a check from before the outage cannot settle the run")
				require.NotNil(t, config.RegistrationCheckedAt)
				assert.WithinDuration(t, time.Now(), *config.RegistrationCheckedAt, time.Minute)

				stepSucceededRun(t, svc, run)

				config, err = models.FindOmBootstrapRunConfigByRunID(db.Querier, "run-abc")
				require.NoError(t, err)
				assert.NotNil(t, config.RegisteredAt)
				assert.Equal(t, models.OmRegistrationErrors{
					"node00": "This node's MongoDB service isn't showing as monitored yet. If it's missing from PMM Inventory, add it to PMM manually.",
				}, config.RegistrationErrors)
			})
		}
	})

	t.Run("settles on a check from the previous tick, however long that tick took", func(t *testing.T) {
		db := storeTestDB(t)
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: "admin",
			MongoDBPassword: "secret",
			KeyFile:         "keyfile-content",
		}))
		stub := newSEPStub(t, http.StatusOK, `{"items": [], "total": 0, "offset": 0, "limit": 200}`)
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token")
		ageRegistration(t, svc, "run-abc")
		require.NoError(t, models.RecordOmBootstrapRunRegistrationCheck(db.Querier, "run-abc", models.OmRegistrationErrors{"node00": "unconfirmed"}))
		config, err := models.FindOmBootstrapRunConfigByRunID(db.Querier, "run-abc")
		require.NoError(t, err)
		config.RegistrationCheckedAt = new(models.Now().Add(-2 * time.Minute))
		require.NoError(t, db.Update(config))
		svc.beginTick(models.Now().Add(-3 * time.Minute))

		stepSucceededRun(t, svc, &extensionsBootstrapRun{
			ID:     "run-abc",
			Status: bootstrapRunSucceeded,
			Hosts:  []extensionsBootstrapHost{{Host: "node00"}},
		})

		config, err = models.FindOmBootstrapRunConfigByRunID(db.Querier, "run-abc")
		require.NoError(t, err)
		assert.NotNil(t, config.RegisteredAt)
		assert.Equal(t, models.OmRegistrationErrors{"node00": "This node isn't on the Nodes page. Reconnect it to PMM, then add its MongoDB service manually."},
			config.RegistrationErrors)
	})

	t.Run("starts the failure clock again after a lookup succeeds", func(t *testing.T) {
		db := storeTestDB(t)
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: "admin",
			MongoDBPassword: "secret",
			KeyFile:         "keyfile-content",
		}))
		stub := newSEPStubSeqCodes(t,
			[]int{http.StatusOK, http.StatusServiceUnavailable},
			[]string{`{"items": [], "total": 0, "offset": 0, "limit": 200}`, `{"detail": "down"}`})
		svc := (&Service{
			db:                       db,
			l:                        logrus.WithField("test", t.Name()),
			registrationFailingSince: map[string]time.Time{"run-abc": time.Now().Add(-bootstrapInventoryRefreshWindow - time.Minute)},
		}).WithProbeSource(stub.server.URL, "test-token")
		ageRegistration(t, svc, "run-abc")
		run := &extensionsBootstrapRun{
			ID:     "run-abc",
			Status: bootstrapRunSucceeded,
			Hosts:  []extensionsBootstrapHost{{Host: "node00"}},
		}

		stepSucceededRun(t, svc, run)
		stepSucceededRun(t, svc, run)

		require.Len(t, stub.calls, 2)
		config, err := models.FindOmBootstrapRunConfigByRunID(db.Querier, "run-abc")
		require.NoError(t, err)
		assert.Nil(t, config.RegisteredAt, "one failure after a good lookup has not lasted a window")
	})

	t.Run("keeps the failure clock when recording the run fails", func(t *testing.T) {
		failingSince := time.Now().Add(-bootstrapInventoryRefreshWindow - time.Minute)
		svc := &Service{
			db:                       storeTestDB(t),
			l:                        logrus.WithField("test", t.Name()),
			registrationFailingSince: map[string]time.Time{"run-abc": failingSince},
		}
		sqlDB, ok := svc.db.DBInterface().(*sql.DB)
		require.True(t, ok)
		require.NoError(t, sqlDB.Close())

		svc.markRunRegistered("run-abc", models.OmRegistrationErrors{"node00": "down"})

		assert.Equal(t, failingSince, svc.registrationFailureStarted("run-abc", time.Now()))
	})

	t.Run("settles a host the previous check confirmed as confirmed, even when this tick misses it", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: "admin",
			MongoDBPassword: "secret",
			KeyFile:         "keyfile-content",
		}))
		stub := newSEPStub(t, http.StatusOK,
			fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": []}], "total": 1, "offset": 0, "limit": 200}`, node00))
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token")
		require.NoError(t, models.RecordOmBootstrapRunRegistrationCheck(db.Querier, "run-abc", models.OmRegistrationErrors{"node01": "unconfirmed"}))
		ageRegistration(t, svc, "run-abc")

		stepSucceededRun(t, svc, &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}, {Host: "node01"}},
		})

		config, err := models.FindOmBootstrapRunConfigByRunID(db.Querier, "run-abc")
		require.NoError(t, err)
		assert.NotNil(t, config.RegisteredAt)
		assert.Equal(t, models.OmRegistrationErrors{"node01": "This node isn't on the Nodes page. Reconnect it to PMM, then add its MongoDB service manually."},
			config.RegistrationErrors)
	})

	t.Run("records a run with no stored credentials once the failure has lasted a window", func(t *testing.T) {
		db := storeTestDB(t)
		svc := &Service{
			db:                       db,
			l:                        logrus.WithField("test", t.Name()),
			registrationFailingSince: map[string]time.Time{"run-old": time.Now().Add(-bootstrapInventoryRefreshWindow - time.Minute)},
		}

		for _, runID := range []string{"run-fresh", "run-old"} {
			stepSucceededRun(t, svc, &extensionsBootstrapRun{
				ID:     runID,
				Status: bootstrapRunSucceeded,
				Hosts:  []extensionsBootstrapHost{{Host: "node00"}},
			})
		}

		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.NotContains(t, registered, "run-fresh")
		config, err := models.FindOmBootstrapRunConfigByRunID(db.Querier, "run-old")
		require.NoError(t, err)
		assert.NotNil(t, config.RegisteredAt)
		assert.Equal(t, models.OmRegistrationErrors{"node00": "Couldn't start monitoring this node: the monitoring credentials are missing. Add its MongoDB service to PMM manually."},
			config.RegistrationErrors)
	})

	t.Run("handles an inventory lookup failure past the window by how long it has lasted", func(t *testing.T) {
		const clash = "service node01-mongod already exists as a mongodb service on node node01"
		for _, tc := range []struct {
			name      string
			lastCheck models.OmRegistrationErrors
			agedCheck bool
			failing   bool
			want      models.OmRegistrationErrors
		}{
			{name: "keeps the run while the failure is younger than a window", lastCheck: models.OmRegistrationErrors{"node01": clash}},
			{
				name:      "keeps the run on the first failed tick after a restart, however old its last good check",
				lastCheck: models.OmRegistrationErrors{"node01": clash},
				agedCheck: true,
			},
			{
				name:      "keeps what the last good check found once the failure has lasted a window",
				lastCheck: models.OmRegistrationErrors{"node01": clash},
				agedCheck: true,
				failing:   true,
				want:      models.OmRegistrationErrors{"node01": clash},
			},
			{
				name:    "records the failure on every host when no check has succeeded for a window",
				failing: true,
				want: models.OmRegistrationErrors{
					"node00": "Couldn't start monitoring this node: down. Add its MongoDB service to PMM manually.",
					"node01": "Couldn't start monitoring this node: down. Add its MongoDB service to PMM manually.",
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				db := storeTestDB(t)
				require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
					RunID:           "run-old",
					MongoDBUsername: "admin",
					MongoDBPassword: "secret",
					KeyFile:         "keyfile-content",
				}))
				stub := newSEPStub(t, http.StatusServiceUnavailable, `{"detail": "down"}`)
				svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
					WithProbeSource(stub.server.URL, "test-token")
				ageRegistration(t, svc, "run-old")
				if tc.lastCheck != nil {
					require.NoError(t, models.RecordOmBootstrapRunRegistrationCheck(db.Querier, "run-old", tc.lastCheck))
				}
				if tc.agedCheck {
					config, err := models.FindOmBootstrapRunConfigByRunID(db.Querier, "run-old")
					require.NoError(t, err)
					config.RegistrationCheckedAt = new(models.Now().Add(-bootstrapInventoryRefreshWindow - time.Minute))
					require.NoError(t, db.Update(config))
				}
				if tc.failing {
					svc.registrationFailingSince = map[string]time.Time{"run-old": time.Now().Add(-bootstrapInventoryRefreshWindow - time.Minute)}
				}

				stepSucceededRun(t, svc, &extensionsBootstrapRun{
					ID:     "run-old",
					Status: bootstrapRunSucceeded,
					Hosts:  []extensionsBootstrapHost{{Host: "node00"}, {Host: "node01"}},
				})

				config, err := models.FindOmBootstrapRunConfigByRunID(db.Querier, "run-old")
				require.NoError(t, err)
				if tc.want == nil {
					assert.Nil(t, config.RegisteredAt, "a failure that has not lasted a window leaves the run in the sweep")
					return
				}
				assert.NotNil(t, config.RegisteredAt)
				assert.Equal(t, tc.want, config.RegistrationErrors)
			})
		}
	})

	t.Run("keeps a run whose refresh the inventory app refused, so the next tick asks again", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: "admin",
			MongoDBPassword: "secret",
			KeyFile:         "keyfile-content",
		}))

		stub := newSEPStubSeqCodes(t,
			[]int{http.StatusOK, http.StatusConflict},
			[]string{
				fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": []}], "total": 1, "offset": 0, "limit": 200}`, node00),
				`{"detail": "node00 is already being refreshed"}`,
			})
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token")

		stepSucceededRun(t, svc, &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		})

		services, err := models.FindServices(db.Querier, models.ServiceFilters{NodeID: node00})
		require.NoError(t, err)
		assert.Len(t, services, 1, "the refusal must not cost the registration it follows")

		require.Len(t, stub.calls, 3)
		assert.Equal(t, "/api/apps/inventory/sync/", stub.calls[1].path)
		assert.Equal(t, "/api/apps/om_inventory/runs", stub.calls[2].path)

		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.NotContains(t, registered, "run-abc", "an unconfirmed host has to be looked at again, so the run stays in the sweep")
	})

	t.Run("settles a run past its window even when the inventory app refused its refresh", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: "admin",
			MongoDBPassword: "secret",
			KeyFile:         "keyfile-content",
		}))

		stub := newSEPStubSeqCodes(t,
			[]int{http.StatusOK, http.StatusConflict},
			[]string{
				fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": []}], "total": 1, "offset": 0, "limit": 200}`, node00),
				`{"detail": "node00 is already being refreshed"}`,
			})
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token")

		require.NoError(t, models.RecordOmBootstrapRunRegistrationCheck(db.Querier, "run-abc", models.OmRegistrationErrors{"node00": "unconfirmed"}))
		ageRegistration(t, svc, "run-abc")
		stepSucceededRun(t, svc, &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		})

		config, err := models.FindOmBootstrapRunConfigByRunID(db.Querier, "run-abc")
		require.NoError(t, err)
		assert.NotNil(t, config.RegisteredAt, "past the window the run leaves the sweep regardless")
		assert.Equal(t, models.OmRegistrationErrors{"node00": "This node's MongoDB service isn't showing as monitored yet. If it's missing from PMM Inventory, add it to PMM manually."}, config.RegistrationErrors)
	})
}

// ageRegistration moves a run's registration start to before the window, and its last check if any to svc's previous tick.
func ageRegistration(t *testing.T, svc *Service, runID string) {
	t.Helper()
	config, err := models.StartOmBootstrapRunRegistration(svc.db.Querier, runID)
	require.NoError(t, err)
	config.RegistrationStartedAt = new(models.Now().Add(-bootstrapInventoryRefreshWindow - time.Minute))
	if config.RegistrationCheckedAt != nil {
		config.RegistrationCheckedAt = new(models.Now().Add(-bootstrapPollInterval))
	}
	require.NoError(t, svc.db.Update(config))
	svc.beginTick(models.Now().Add(-2 * bootstrapPollInterval))
}

// stepSucceededRun starts a stepper tick and runs its work on one succeeded run.
func stepSucceededRun(t *testing.T, svc *Service, run *extensionsBootstrapRun) {
	t.Helper()
	svc.beginTick(models.Now())
	svc.completeSucceededRun(asService(t.Context()), run)
}

func TestAdvanceRunningRunRollbackReason(t *testing.T) {
	t.Parallel()

	t.Run("credits retry exhaustion over a cancellation requested after rollback was already needed", func(t *testing.T) {
		t.Parallel()

		stub := newSEPStub(t, http.StatusOK, `{}`)
		svc := (&Service{l: logrus.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")

		// node00 exhausted its retries and cancel was also requested. With no RollbackSteps, hostRollbackDone
		// reports every rollback finished, so the run is recorded as rolled back on this tick.
		run := &extensionsBootstrapRun{
			ID:              "run-abc",
			Status:          bootstrapRunRunning,
			CancelRequested: true,
			Hosts: []extensionsBootstrapHost{
				{
					Host: "node00",
					Steps: []extensionsBootstrapStep{
						{Name: "install_package", Status: bootstrapStepFailed, AttemptCount: bootstrapMaxAttempts},
					},
				},
			},
		}
		svc.advanceRunningRun(asService(t.Context()), run)

		require.Len(t, stub.calls, 1)
		assert.Equal(t, "/api/apps/om_bootstrap/runs/run-abc:finish", stub.calls[0].path)
		assert.JSONEq(t,
			`{"status": "rolled_back", "error": "install_package failed on node00 after 2 attempts; every host was rolled back"}`,
			stub.calls[0].body)
	})
}

func TestAdvanceRunningRunRollbackFailure(t *testing.T) {
	t.Parallel()

	exhaustedInstall := []extensionsBootstrapStep{
		{Name: "install_package", Status: bootstrapStepFailed, AttemptCount: bootstrapMaxAttempts},
	}
	rolledBack := []extensionsBootstrapStep{
		{Name: "stop_service", Status: bootstrapStepSucceeded, AttemptCount: 1},
		{Name: "remove_config", Status: bootstrapStepSucceeded, AttemptCount: 1},
	}
	stuck := []extensionsBootstrapStep{
		{Name: "stop_service", Status: bootstrapStepSucceeded, AttemptCount: 1},
		{Name: "remove_config", Status: bootstrapStepFailed, AttemptCount: bootstrapMaxAttempts, Detail: new("rm: cannot remove '/etc/mongod.conf'")},
	}
	stuckHost := extensionsBootstrapHost{Host: "node00", Steps: exhaustedInstall, RollbackSteps: stuck}
	advance := func(t *testing.T, hosts ...extensionsBootstrapHost) *extensionsStub {
		t.Helper()
		stub := newSEPStub(t, http.StatusOK, `{}`)
		svc := (&Service{l: logrus.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")
		svc.advanceRunningRun(asService(t.Context()), &extensionsBootstrapRun{
			ID:     "run-abc",
			Status: bootstrapRunRunning,
			Hosts:  hosts,
		})
		return stub
	}

	t.Run("ends the run as failed once every host's rollback has gone as far as it can", func(t *testing.T) {
		t.Parallel()

		stub := advance(t,
			stuckHost,
			extensionsBootstrapHost{Host: "node01", RollbackSteps: rolledBack},
		)

		require.Len(t, stub.calls, 1)
		assert.Equal(t, "/api/apps/om_bootstrap/runs/run-abc:finish", stub.calls[0].path)
		assert.JSONEq(t, `{
			"status": "failed",
			"error": "install_package failed on node00 after 2 attempts; rollback failed: remove_config failed on node00 after 2 attempts: rm: cannot remove '/etc/mongod.conf'; clean up node00 by hand"
		}`, stub.calls[0].body)
	})

	t.Run("keeps rolling back the other hosts first", func(t *testing.T) {
		t.Parallel()

		stub := advance(t,
			stuckHost,
			extensionsBootstrapHost{Host: "node01", RollbackSteps: []extensionsBootstrapStep{
				{Name: "stop_service", Status: bootstrapStepSucceeded, AttemptCount: 1},
				{Name: "remove_config", Status: bootstrapStepPending},
			}},
		)

		require.Len(t, stub.calls, 1)
		assert.Equal(t, "/api/apps/om_bootstrap/runs/run-abc/hosts/node01/rollback/remove_config:dispatch", stub.calls[0].path)
	})

	t.Run("waits for a forward step still running on another host", func(t *testing.T) {
		t.Parallel()

		stub := advance(t,
			stuckHost,
			extensionsBootstrapHost{
				Host:          "node01",
				Steps:         []extensionsBootstrapStep{{Name: "configure_mongod", Status: bootstrapStepRunning, AttemptCount: 1}},
				RollbackSteps: rolledBack,
			},
		)

		assert.Empty(t, stub.calls)
	})

	t.Run("waits for a rollback step that is still running", func(t *testing.T) {
		t.Parallel()

		stub := advance(t,
			stuckHost,
			extensionsBootstrapHost{Host: "node01", RollbackSteps: []extensionsBootstrapStep{
				{Name: "stop_service", Status: bootstrapStepRunning, AttemptCount: 1},
			}},
		)

		assert.Empty(t, stub.calls)
	})
}

func TestAdvanceRunningRunPlan(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		runStep  string
		code     int
		wantPath string
	}{
		{
			name:     "dispatches the next host step of a run that plans initiate_replica_set",
			runStep:  initiateReplicaSetStep,
			code:     http.StatusOK,
			wantPath: "/api/apps/om_bootstrap/runs/run-abc/hosts/node00/steps/pre_check:dispatch",
		},
		{
			name:     "cancels a run an older om_bootstrap planned instead of dispatching its steps",
			runStep:  "rs_initiate",
			code:     http.StatusOK,
			wantPath: "/api/apps/om_bootstrap/runs/run-abc:cancel",
		},
		{
			name:     "dispatches nothing for a run an older om_bootstrap planned when its cancel fails",
			runStep:  "rs_initiate",
			code:     http.StatusInternalServerError,
			wantPath: "/api/apps/om_bootstrap/runs/run-abc:cancel",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			stub := newSEPStub(t, tc.code, `{}`)
			svc := (&Service{l: logrus.WithField("test", t.Name())}).
				WithBootstrapSource(stub.server.URL, "test-token")
			run := &extensionsBootstrapRun{
				ID:     "run-abc",
				Status: bootstrapRunRunning,
				Hosts: []extensionsBootstrapHost{
					{Host: "node00", Steps: []extensionsBootstrapStep{{Name: "pre_check", Status: bootstrapStepPending}}},
				},
				RunSteps: []extensionsBootstrapStep{{Name: tc.runStep, Status: bootstrapStepPending}},
			}

			svc.advanceRunningRun(asService(t.Context()), run)

			require.Len(t, stub.calls, 1)
			assert.Equal(t, tc.wantPath, stub.calls[0].path)
		})
	}
}

func TestRunBootstrapStepper(t *testing.T) {
	t.Parallel()

	t.Run("forgets failed cancels when it starts, as on regaining leadership", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		svc := &Service{l: logrus.WithField("test", t.Name()), cancelFailing: map[string]struct{}{"run-abc": {}}}

		svc.RunBootstrapStepper(ctx)

		assert.Nil(t, svc.cancelFailing)
	})
}

func TestAdvanceRunningRunCancelFailureLog(t *testing.T) {
	t.Parallel()

	logger, hook := logrustest.NewNullLogger()
	logger.SetLevel(logrus.DebugLevel)
	failed, ok := http.StatusInternalServerError, http.StatusOK
	stub := newSEPStubSeqCodes(t, []int{failed, failed, ok, failed}, []string{`{}`})
	svc := (&Service{l: logrus.NewEntry(logger)}).WithBootstrapSource(stub.server.URL, "test-token")
	run := &extensionsBootstrapRun{
		ID:       "run-abc",
		Status:   bootstrapRunRunning,
		RunSteps: []extensionsBootstrapStep{{Name: "rs_initiate", Status: bootstrapStepPending}},
	}

	lines := make([][]string, 0, 4)
	for range 4 {
		hook.Reset()
		svc.advanceRunningRun(asService(t.Context()), run)
		entries := hook.AllEntries()
		tick := make([]string, 0, len(entries))
		for _, entry := range entries {
			tick = append(tick, entry.Level.String()+" "+entry.Message)
		}
		lines = append(lines, tick)
	}

	failure := "warning bootstrap run run-abc: failed to cancel it, retrying on every tick: " +
		"rpc error: code = Internal desc = the inventory app answered 500 Internal Server Error: 500 Internal Server Error"
	cancelled := "warning bootstrap run run-abc: cancelled it: " + olderPlanReason
	assert.Equal(t, [][]string{{failure}, {}, {cancelled}, {failure}}, lines)
	require.Len(t, stub.calls, 4)
	for _, call := range stub.calls {
		assert.Equal(t, "/api/apps/om_bootstrap/runs/run-abc:cancel", call.path)
	}
}
