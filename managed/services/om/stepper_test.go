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
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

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

		assert.NotEmpty(t, stub.calls)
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

func TestAutomationUserCredentials(t *testing.T) {
	t.Run("supplies the automation user's credentials from the stored secret", func(t *testing.T) {
		db := storeTestDB(t)
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:              "run-abc",
			MongoDBUsername:    bootstrapMongoDBUsername,
			MongoDBPassword:    "monitoring-secret",
			KeyFile:            "keyfile-content",
			AutomationUsername: automationMongoDBUsername,
			AutomationPassword: "automation-secret",
		}))
		svc := &Service{db: db, l: logrus.WithField("test", t.Name())}

		params, err := svc.paramsForStep(asService(t.Context()), "run-abc", createPmmAutomationUserStep)
		require.NoError(t, err)
		assert.Equal(t,
			map[string]string{"username": automationMongoDBUsername, "password": "automation-secret"}, params)
	})
}

func TestNewBootstrapSecretGeneratesAutomationUser(t *testing.T) {
	secret, err := newBootstrapSecret()
	require.NoError(t, err)
	assert.Equal(t, automationMongoDBUsername, secret.AutomationUsername.Reveal())
	assert.NotEmpty(t, secret.AutomationPassword.Reveal())
	assert.NotEqual(t, secret.MongoDBPassword.Reveal(), secret.AutomationPassword.Reveal(),
		"the automation user gets its own password, not the monitoring user's")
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

	t.Run("leaves no service behind for a cluster uninstalled before its registration", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		installedCluster(t, db, models.OmClusterRemoved, "run-abc")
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

		svc.completeSucceededRun(asService(t.Context()), &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		})

		services, err := models.FindServices(db.Querier, models.ServiceFilters{NodeID: node00})
		require.NoError(t, err)
		assert.Empty(t, services)
		assert.Len(t, stub.calls, 1, "nothing was registered, so nothing needs a sync")

		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.Contains(t, registered, "run-abc", "the run leaves the sweep")
	})

	// succeededRun returns a service whose inventory app lists a service on node00, and a succeeded run on that host.
	succeededRun := func(t *testing.T, db *reform.DB, nodeID string) (*Service, *extensionsBootstrapRun) {
		t.Helper()
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-abc",
			MongoDBUsername: "admin",
			MongoDBPassword: "secret",
			KeyFile:         "keyfile-content",
		}))
		stub := newSEPStub(t, http.StatusOK,
			fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": [{"service_id": "s1"}]}], "total": 1, "offset": 0, "limit": 200}`, nodeID))
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithProbeSource(stub.server.URL, "test-token")
		return svc, &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		}
	}

	// installOperation inserts an operation that installs on node00 and created the run "run-abc".
	installOperation := func(t *testing.T, db *reform.DB, opStatus models.OmOperationStatus, nodeID string) *models.OmOperation {
		t.Helper()
		params, err := json.Marshal(installParams{NodeIDs: []string{nodeID}, Hosts: map[string]string{nodeID: "node00"}, ReplicaSetName: "rs-test"})
		require.NoError(t, err)
		op := &models.OmOperation{
			ID: uuid.New().String(), Kind: installKind, KindVersion: 1,
			Status: opStatus, Trigger: models.OmTriggerUser, Principal: []byte(`{}`), Params: params, ErrorFields: []byte(`{}`),
		}
		require.NoError(t, db.Insert(op))
		require.NoError(t, db.Insert(&models.OmOperationStep{
			ID: uuid.New().String(), OperationID: op.ID, TargetKind: models.OmStepTargetRun,
			TargetID: op.ID, Phase: installBootstrapPhase, Step: installBootstrapStep, Attempt: 1,
			IdempotencyKey: uuid.New().String(), Epoch: 1, Status: models.OmStepUnknown, Result: []byte(`{"run_id":"run-abc"}`),
		}))
		return op
	}

	for opStatus, registers := range map[models.OmOperationStatus]bool{
		models.OmOperationChecking:             false,
		models.OmOperationVerifyPending:        false,
		models.OmOperationAwaitingConfirmation: false,
		models.OmOperationQueued:               false,
		models.OmOperationRunning:              false,
		models.OmOperationCancelling:           false,
		models.OmOperationSucceeded:            true,
		models.OmOperationFailed:               true,
		models.OmOperationCancelled:            true,
		models.OmOperationRolledBack:           true,
		models.OmOperationAbandoned:            true,
	} {
		t.Run("handles the run of an install that is "+string(opStatus), func(t *testing.T) {
			db := storeTestDB(t)
			node00, _ := registerTestNode(t, db, "node00")
			svc, run := succeededRun(t, db, node00)
			installOperation(t, db, opStatus, node00)

			svc.completeSucceededRun(asService(t.Context()), run)

			services, err := models.FindServices(db.Querier, models.ServiceFilters{NodeID: node00})
			require.NoError(t, err)
			assert.Equal(t, registers, len(services) == 1)
			registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
			require.NoError(t, err)
			_, left := registered["run-abc"]
			assert.Equal(t, registers, left, "a run leaves the sweep once its host is registered")
		})
	}

	t.Run("links the member once a failed install is resumed and succeeds", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		svc, run := succeededRun(t, db, node00)
		op := installOperation(t, db, models.OmOperationFailed, node00)
		svc.completeSucceededRun(asService(t.Context()), run)
		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		require.Contains(t, registered, "run-abc")

		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			err := installOnEnterRunning(tx, op)
			if err != nil {
				return err
			}
			_, err = tx.Exec("UPDATE om_operations SET status = 'succeeded', finished_at = now() WHERE id = $1", op.ID)
			if err != nil {
				return err
			}
			return installOnSucceeded(tx, op)
		}))
		registered, err = models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		require.NotContains(t, registered, "run-abc", "the success brings the run back into the sweep")
		svc.completeSucceededRun(asService(t.Context()), run)

		row, err := db.SelectOneFrom(models.OmClusterMemberTable, "WHERE cluster_id = $1", installRecordID(op.ID, "cluster"))
		require.NoError(t, err)
		member := row.(*models.OmClusterMember)
		assert.Equal(t, &node00, member.NodeID)
		assert.NotNil(t, member.ServiceID)
	})

	t.Run("keeps a run whose install moved on during the tick", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		svc, _ := succeededRun(t, db, node00)
		op := installOperation(t, db, models.OmOperationFailed, node00)
		_, err := db.Exec("UPDATE om_operations SET status = 'succeeded' WHERE id = $1", op.ID)
		require.NoError(t, err)

		svc.markRunRegistered(t.Context(), "run-abc", op)
		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.NotContains(t, registered, "run-abc")

		op.ID = uuid.New().String()
		svc.markRunRegistered(t.Context(), "run-abc", op)
		registered, err = models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.NotContains(t, registered, "run-abc", "an operation that cannot be read keeps the run too")
	})

	t.Run("waits for a resumed install that is settling, then keeps its run", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		svc, _ := succeededRun(t, db, node00)
		op := installOperation(t, db, models.OmOperationFailed, node00)

		marked := make(chan struct{})
		require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
			_, err := tx.Exec("UPDATE om_operations SET status = 'succeeded' WHERE id = $1", op.ID)
			if err != nil {
				return err
			}
			go func() {
				defer close(marked)
				svc.markRunRegistered(t.Context(), "run-abc", op)
			}()
			assert.Eventually(t, func() bool {
				var waiting int
				err := db.QueryRow("SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()").Scan(&waiting)
				return err == nil && waiting == 1
			}, 5*time.Second, 10*time.Millisecond, "the mark waits for the success transaction")
			return models.ReopenOmBootstrapRun(tx.Querier, "run-abc")
		}))
		<-marked

		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.NotContains(t, registered, "run-abc")
	})

	t.Run("keeps a run whose install succeeds while its hosts are looked up", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		svc, run := succeededRun(t, db, node00)
		op := installOperation(t, db, models.OmOperationFailed, node00)
		stub := newSEPStub(t, http.StatusOK,
			fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": [{"service_id": "s1"}]}], "total": 1, "offset": 0, "limit": 200}`, node00))
		resuming := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, err := db.Exec("UPDATE om_operations SET status = 'succeeded' WHERE id = $1", op.ID)
			assert.NoError(t, err)
			stub.server.Config.Handler.ServeHTTP(w, r)
		}))
		t.Cleanup(resuming.Close)
		svc.WithProbeSource(resuming.URL, "test-token")

		svc.completeSucceededRun(asService(t.Context()), run)

		services, err := models.FindServices(db.Querier, models.ServiceFilters{NodeID: node00})
		require.NoError(t, err)
		assert.Len(t, services, 1)
		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.NotContains(t, registered, "run-abc")
	})

	t.Run("starts the inventory refresh window when the operation ends", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		svc, run := succeededRun(t, db, node00)
		stub := newSEPStub(t, http.StatusOK,
			fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": []}], "total": 1, "offset": 0, "limit": 200}`, node00))
		svc.WithProbeSource(stub.server.URL, "test-token")
		run.FinishedAt = new(time.Now().Add(-time.Hour))
		op := installOperation(t, db, models.OmOperationSucceeded, node00)
		_, err := db.Exec("UPDATE om_operations SET finished_at = now() WHERE id = $1", op.ID)
		require.NoError(t, err)

		svc.completeSucceededRun(asService(t.Context()), run)

		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.NotContains(t, registered, "run-abc")
	})

	t.Run("stops revisiting a run whose service another live member holds", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		svc, run := succeededRun(t, db, node00)
		otherID, _ := installedCluster(t, db, models.OmClusterManaged, "run-other")
		require.NoError(t, svc.registerBootstrapHost(t.Context(), otherID, node00, "node00", "rs-test", 27017, "", "", "admin", "secret"))
		_, member := installedCluster(t, db, models.OmClusterManaged, "run-abc")

		svc.completeSucceededRun(asService(t.Context()), run)

		require.NoError(t, db.Reload(member))
		assert.Nil(t, member.ServiceID)
		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.Contains(t, registered, "run-abc")
	})

	for _, table := range []string{"om_operation_steps", "om_owned_items"} {
		t.Run("leaves the run for the next tick when it cannot read "+table, func(t *testing.T) {
			db := storeTestDB(t)
			node00, _ := registerTestNode(t, db, "node00")
			svc, run := succeededRun(t, db, node00)
			_, err := db.Exec("ALTER TABLE " + table + " RENAME TO " + table + "_hidden")
			require.NoError(t, err)

			svc.completeSucceededRun(asService(t.Context()), run)

			services, err := models.FindServices(db.Querier, models.ServiceFilters{NodeID: node00})
			require.NoError(t, err)
			assert.Empty(t, services)
			registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
			require.NoError(t, err)
			assert.NotContains(t, registered, "run-abc")
		})
	}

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

func TestFindInstallOperation(t *testing.T) {
	db := storeTestDB(t)

	op, err := findInstallOperation(db.Querier, "run-abc")
	require.NoError(t, err)
	assert.Nil(t, op)

	_, err = db.Exec("ALTER TABLE om_operation_steps RENAME TO om_operation_steps_hidden")
	require.NoError(t, err)
	_, err = findInstallOperation(db.Querier, "run-abc")
	var pqErr *pq.Error
	require.ErrorAs(t, err, &pqErr)
	assert.Equal(t, "failed to find the install operation of run run-abc: "+pqErr.Error(), err.Error())
}
