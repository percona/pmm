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
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
)

func TestStepBootstrapTick(t *testing.T) {
	t.Run("does not poll om_bootstrap while OpenManager is off", func(t *testing.T) {
		db := storeTestDB(t)
		stub := newSEPStub(t, http.StatusOK, `{"items": [], "total": 0}`)
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")

		svc.stepBootstrapTick(asService(t.Context()))

		assert.Empty(t, stub.calls)
	})

	t.Run("polls om_bootstrap while OpenManager is on", func(t *testing.T) {
		db := storeTestDB(t)
		_, err := models.UpdateSettings(db.Querier, &models.ChangeSettingsParams{EnableOM: new(true)})
		require.NoError(t, err)
		stub := newSEPStub(t, http.StatusOK, `{"items": [], "total": 0}`)
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")

		svc.stepBootstrapTick(asService(t.Context()))

		paths := make([]string, len(stub.calls))
		for i, call := range stub.calls {
			paths[i] = call.path + "?" + call.query
		}
		assert.Contains(t, paths, "/api/apps/om_bootstrap/runs?status=rolled_back")
	})
}

func TestAdminUserCredentials(t *testing.T) {
	t.Run("supplies the administrator's credentials until the step has used them", func(t *testing.T) {
		db := storeTestDB(t)
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: bootstrapMongoDBUsername,
			MongoDBPassword: "monitoring-secret",
			KeyFile:         "keyfile-content",
			AdminUsername:   "dba",
			AdminPassword:   "chosen-secret",
		}))
		run := `{"id": "run-abc", "status": "running", "install_method": "packages", "os": "ubuntu",
		  "mongodb_version": "7.0.8", "replica_set_name": "rs-test", "started_at": "2026-01-01T00:00:00Z", "hosts": [],
		  "run_steps": [{"name": "create_admin_user", "status": "succeeded", "attempt_count": 1},
		                {"name": "create_pmm_monitoring_user", "status": "running", "attempt_count": 1}]}`
		stub := newSEPStub(t, http.StatusOK, run)
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")

		params, err := svc.paramsForStep(asService(t.Context()), "run-abc", createAdminUserStep)
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"username": "dba", "password": "chosen-secret"}, params)

		svc.stepBootstrapRun(asService(t.Context()), "run-abc")

		secret, err := models.FindOmBootstrapSecretByRunID(db.Querier, "run-abc")
		require.NoError(t, err)
		assert.Empty(t, secret.AdminPassword)
		assert.Equal(t, "monitoring-secret", secret.MongoDBPassword.Reveal(), "the exporter still needs its own password")
		_, err = svc.paramsForStep(asService(t.Context()), "run-abc", createAdminUserStep)
		require.ErrorIs(t, err, errAdminPasswordGone)
	})

	t.Run("cancels a run whose administrator password is not stored", func(t *testing.T) {
		stub := newSEPStub(t, http.StatusOK, `{"id": "run-abc", "status": "running", "cancel_requested": true,
		  "install_method": "packages", "os": "ubuntu", "mongodb_version": "7.0.8", "replica_set_name": "rs-test",
		  "started_at": "2026-01-01T00:00:00Z", "hosts": [], "run_steps": []}`)
		svc := (&Service{db: storeTestDB(t), l: logrus.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")

		svc.dispatchRunStep(asService(t.Context()), &extensionsBootstrapRun{ID: "run-abc"}, createAdminUserStep)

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
					{"node_id": %q, "executor_host": "node00", "services": [{"service_id": "s1"}]},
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
		svc.completeSucceededRun(asService(t.Context()), run)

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

		finished := time.Now()
		svc.completeSucceededRun(asService(t.Context()), &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			FinishedAt:     &finished,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		})

		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.NotContains(t, registered, "run-abc",
			"an accepted sync and refresh do not mean the host is confirmed; the run must stay for the next tick")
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

		finished := time.Now()
		run := &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			FinishedAt:     &finished,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		}
		svc.completeSucceededRun(asService(t.Context()), run)
		svc.completeSucceededRun(asService(t.Context()), run)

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

		finished := time.Now()
		run := &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			FinishedAt:     &finished,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		}
		svc.completeSucceededRun(asService(t.Context()), run)
		svc.completeSucceededRun(asService(t.Context()), run)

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

		svc.completeSucceededRun(asService(t.Context()), &extensionsBootstrapRun{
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

		finished := time.Now()
		run := &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			FinishedAt:     &finished,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		}
		svc.completeSucceededRun(asService(t.Context()), run)
		svc.completeSucceededRun(asService(t.Context()), run)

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
			fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": [{"service_id": "s1"}]}], "total": 1, "offset": 0, "limit": 200}`, node00))
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token")

		run := &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		}
		svc.completeSucceededRun(asService(t.Context()), run)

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
			fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": [{"service_id": "s1"}]}], "total": 1, "offset": 0, "limit": 200}`, node00))
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token")

		svc.completeSucceededRun(asService(t.Context()), &extensionsBootstrapRun{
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

		config, err := models.FindOmBootstrapRunConfigByRunID(db.Querier, "run-abc")
		require.NoError(t, err, "an unlabelled run gets its row on completion")
		assert.NotNil(t, config.RegisteredAt)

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

		svc.completeSucceededRun(asService(t.Context()), &extensionsBootstrapRun{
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

		finished := time.Now()
		svc.completeSucceededRun(asService(t.Context()), &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			FinishedAt:     &finished,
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

	t.Run("gives up on the refresh once the run is too old, rather than sweeping it forever", func(t *testing.T) {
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

		finished := time.Now().Add(-bootstrapInventoryRefreshWindow - time.Minute)
		svc.completeSucceededRun(asService(t.Context()), &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			FinishedAt:     &finished,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		})

		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.Contains(t, registered, "run-abc", "past the window the run leaves the sweep regardless")
	})
}

func TestRescanRolledBackHosts(t *testing.T) {
	finished := time.Now().Add(-time.Minute).UTC()
	rolledBack := func(finishedAt time.Time) string {
		return fmt.Sprintf(`[{"id": "run-abc", "status": "rolled_back", "finished_at": %q,
		  "hosts": [{"host": "node00"}, {"host": "node01"}, {"host": "gone"}]}]`, finishedAt.Format(time.RFC3339Nano))
	}
	hosts := func(node00, node01 string) string {
		return fmt.Sprintf(`{"items": [
		  {"node_id": "id00", "executor_host": "node00", "last_success_at": %q, "observed": %s},
		  {"node_id": "id01", "executor_host": "node01", "last_success_at": %q, "observed": %s},
		  {"node_id": "id02", "executor_host": "node02", "observed": {}}
		], "total": 3, "offset": 0, "limit": 200}`,
			finished.Add(time.Second).Format(time.RFC3339Nano), node00, finished.Add(time.Second).Format(time.RFC3339Nano), node01)
	}
	collected := func(offset time.Duration) string {
		return fmt.Sprintf(`{"collected_at": %q}`, finished.Add(offset).Format(time.RFC3339Nano))
	}

	for _, tc := range []struct {
		name    string
		runs    string
		hosts   string
		refresh string
		calls   int
	}{
		{
			"scans only the host last read before the rollback ended, even when that result was stored after it",
			rolledBack(finished), hosts(collected(-time.Second), collected(time.Second)), `{"node_ids": ["id00"]}`, 3,
		},
		{
			"scans a host whose stored scan carries no usable time",
			rolledBack(finished), hosts(`{}`, `{"collected_at": "yesterday"}`), `{"node_ids": ["id00", "id01"]}`, 3,
		},
		{
			"scans nothing once every host was read after the rollback",
			rolledBack(finished), hosts(collected(time.Second), collected(time.Second)), "", 2,
		},
		{
			"looks up no host for a run that ended before the window",
			rolledBack(time.Now().Add(-bootstrapInventoryRefreshWindow - time.Minute)), "", "", 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := newSEPStubSeq(t, http.StatusOK, tc.runs, tc.hosts, `{}`)
			svc := (&Service{l: logrus.WithField("test", t.Name())}).
				WithProbeSource(stub.server.URL, "test-token").
				WithBootstrapSource(stub.server.URL, "test-token")

			svc.rescanRolledBackHosts(asService(t.Context()))

			require.Len(t, stub.calls, tc.calls)
			assert.Equal(t, "/api/apps/om_bootstrap/runs", stub.calls[0].path)
			assert.Equal(t, "status=rolled_back", stub.calls[0].query)
			if tc.refresh != "" {
				assert.Equal(t, "/api/apps/om_inventory/runs", stub.calls[2].path)
				assert.JSONEq(t, tc.refresh, stub.calls[2].body)
			}
		})
	}

	t.Run("asks again after a scan already holding the host refused the request", func(t *testing.T) {
		outdated := hosts(collected(-time.Second), collected(time.Second))
		stub := newSEPStubSeqCodes(t,
			[]int{http.StatusOK, http.StatusOK, http.StatusConflict, http.StatusOK, http.StatusOK, http.StatusOK},
			[]string{rolledBack(finished), outdated, `{"detail": "a scan is running"}`, rolledBack(finished), outdated, `{}`})
		svc := (&Service{l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token").
			WithBootstrapSource(stub.server.URL, "test-token")

		svc.rescanRolledBackHosts(asService(t.Context()))
		svc.markRefreshed([]string{"id00"}, time.Now().Add(-inventoryRefreshDebounce))
		svc.rescanRolledBackHosts(asService(t.Context()))

		require.Len(t, stub.calls, 6)
		assert.JSONEq(t, `{"node_ids": ["id00"]}`, stub.calls[5].body)
	})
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
