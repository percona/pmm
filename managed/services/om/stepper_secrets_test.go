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
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

func TestBootstrapRunSecretsDeleted(t *testing.T) {
	runBody := func(runID, runStatus string, cancelRequested bool, hosts string) string {
		return fmt.Sprintf(`{"id": %q, "status": %q, "cancel_requested": %t, "install_method": "packages", "os": "ubuntu",
		  "mongodb_version": "7.0.8", "replica_set_name": "rs-test", "started_at": "2026-01-01T00:00:00Z",
		  "hosts": %s, "run_steps": []}`, runID, runStatus, cancelRequested, hosts)
	}
	storeSecret := func(t *testing.T, db *reform.DB, runID string) {
		t.Helper()
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           runID,
			MongoDBUsername: bootstrapMongoDBUsername,
			MongoDBPassword: "monitoring-secret",
			KeyFile:         "keyfile-content",
		}))
	}
	secretStored := func(t *testing.T, db *reform.DB, runID string) bool {
		t.Helper()
		_, err := models.FindOmBootstrapSecretByRunID(db.Querier, runID)
		if errors.Is(err, models.ErrNotFound) {
			return false
		}
		require.NoError(t, err)
		return true
	}
	registeredRun := func(t *testing.T, db *reform.DB) (*Service, *extensionsBootstrapRun) {
		t.Helper()
		node00, _ := registerTestNode(t, db, "node00")
		storeSecret(t, db, "run-abc")
		stub := newSEPStub(t, http.StatusOK,
			fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": [{"service_id": "s1"}]}], "total": 1, "offset": 0, "limit": 200}`, node00))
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

	t.Run("deletes a run's secret with the mark that takes it out of the sweep", func(t *testing.T) {
		db := storeTestDB(t)
		svc, run := registeredRun(t, db)

		svc.completeSucceededRun(asService(t.Context()), run)

		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.Contains(t, registered, "run-abc")
		assert.False(t, secretStored(t, db, "run-abc"))
	})

	t.Run("keeps both the secret and the run in the sweep when the delete fails", func(t *testing.T) {
		db := storeTestDB(t)
		svc, run := registeredRun(t, db)
		// A row that references the secret makes its delete fail after the mark has been written.
		_, err := db.Exec(`CREATE TABLE secret_hold (run_id VARCHAR REFERENCES om_bootstrap_secrets (run_id))`)
		require.NoError(t, err)
		_, err = db.Exec(`INSERT INTO secret_hold (run_id) VALUES ('run-abc')`)
		require.NoError(t, err)

		svc.completeSucceededRun(asService(t.Context()), run)

		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.NotContains(t, registered, "run-abc", "the mark must roll back with the delete")
		assert.True(t, secretStored(t, db, "run-abc"))
	})

	t.Run("deletes a run's secret once no step can ask for it again", func(t *testing.T) {
		db := storeTestDB(t)
		exhaustedHost := `[{"host": "node00", "steps": [{"name": "install_package", "status": "failed", "attempt_count": 2}],
		  "rollback_steps": [], "finalize_steps": []}]`

		for _, tc := range []struct {
			name string
			body string
		}{
			{"a cancelled or abandoned run", runBody("run-cancelled", bootstrapRunRunning, true, `[]`)},
			{"a run rolling back after a host ran out of retries", runBody("run-exhausted", bootstrapRunRunning, false, exhaustedHost)},
			{"a failed run", runBody("run-failed", bootstrapRunFailed, false, `[]`)},
			{"a rolled-back run", runBody("run-rolled-back", bootstrapRunRolledBack, false, `[]`)},
		} {
			var run extensionsBootstrapRun
			require.NoError(t, json.Unmarshal([]byte(tc.body), &run))
			storeSecret(t, db, run.ID)
			stub := newSEPStub(t, http.StatusOK, tc.body)
			svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
				WithBootstrapSource(stub.server.URL, "test-token")

			svc.stepBootstrapRun(asService(t.Context()), run.ID)

			assert.False(t, secretStored(t, db, run.ID), tc.name)
		}
	})

	t.Run("keeps the secret of a run still going forward", func(t *testing.T) {
		db := storeTestDB(t)
		storeSecret(t, db, "run-abc")
		stub := newSEPStub(t, http.StatusOK, runBody("run-abc", bootstrapRunRunning, false, `[]`))
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")

		svc.stepBootstrapRun(asService(t.Context()), "run-abc")

		assert.True(t, secretStored(t, db, "run-abc"))
	})

	t.Run("deletes the secrets of runs that ended where no tick saw them, and only those", func(t *testing.T) {
		db := storeTestDB(t)
		for _, runID := range []string{"run-ended", "run-going", "run-listed", "run-registered", "run-unknown"} {
			storeSecret(t, db, runID)
		}
		require.NoError(t, models.MarkOmBootstrapRunRegistered(db.Querier, "run-registered"))

		stub := newSEPStubSeqCodes(t,
			[]int{http.StatusOK, http.StatusOK, http.StatusOK, http.StatusOK, http.StatusOK, http.StatusNotFound},
			[]string{
				`[` + runBody("run-listed", bootstrapRunRunning, false, `[]`) + `]`,
				runBody("run-listed", bootstrapRunRunning, false, `[]`),
				`[]`,
				runBody("run-ended", bootstrapRunRolledBack, false, `[]`),
				runBody("run-going", bootstrapRunRunning, false, `[]`),
				`{"detail": "No run with id run-unknown"}`,
			})
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")

		svc.stepBootstrapRuns(asService(t.Context()))

		paths := make([]string, 0, len(stub.calls))
		for _, c := range stub.calls {
			paths = append(paths, c.path)
		}
		assert.Equal(t, []string{
			"/api/apps/om_bootstrap/runs",
			"/api/apps/om_bootstrap/runs/run-listed",
			"/api/apps/om_bootstrap/runs",
			"/api/apps/om_bootstrap/runs/run-ended",
			"/api/apps/om_bootstrap/runs/run-going",
			"/api/apps/om_bootstrap/runs/run-unknown",
		}, paths, "a run stepped this tick or registered in PMM needs no second look")
		runIDs, err := models.FindOmBootstrapSecretRunIDs(db.Querier)
		require.NoError(t, err)
		assert.Equal(t, []string{"run-going", "run-listed", "run-unknown"}, runIDs)
	})
}
