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
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

func TestBootstrapRunSecretsDeleted(t *testing.T) {
	runBody := func(runID, runStatus string, cancelRequested bool) string {
		return fmt.Sprintf(`{"id": %q, "status": %q, "cancel_requested": %t, "install_method": "packages", "os": "ubuntu",
		  "mongodb_version": "7.0.8", "replica_set_name": "rs-test", "started_at": "2026-01-01T00:00:00Z",
		  "hosts": [], "run_steps": []}`, runID, runStatus, cancelRequested)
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
	callPaths := func(stub *extensionsStub) []string {
		paths := make([]string, 0, len(stub.calls))
		for _, c := range stub.calls {
			paths = append(paths, c.path)
		}
		return paths
	}

	t.Run("keeps the registration when the delete fails, and the next sweep deletes the secret", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		storeSecret(t, db, "run-abc")
		// A row that references the secret makes its delete fail.
		_, err := db.Exec(`CREATE TABLE secret_hold (run_id VARCHAR REFERENCES om_bootstrap_secrets (run_id))`)
		require.NoError(t, err)
		_, err = db.Exec(`INSERT INTO secret_hold (run_id) VALUES ('run-abc')`)
		require.NoError(t, err)
		inventory := newSEPStub(t, http.StatusOK,
			fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": [{"service_id": "s1"}]}], "total": 1, "offset": 0, "limit": 200}`, node00))
		logger, hook := logrustest.NewNullLogger()
		svc := (&Service{db: db, l: logger.WithField("test", t.Name())}).
			WithProbeSource(inventory.server.URL, "test-token")

		svc.completeSucceededRun(asService(t.Context()), &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		})

		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.Contains(t, registered, "run-abc")
		assert.True(t, secretStored(t, db, "run-abc"))
		require.NotNil(t, hook.LastEntry())
		assert.Contains(t, hook.LastEntry().Message, "bootstrap run run-abc: failed to delete its stored secrets")

		_, err = db.Exec(`DROP TABLE secret_hold`)
		require.NoError(t, err)
		lists := newSEPStubSeq(t, http.StatusOK, `[]`, `[]`)
		svc.WithBootstrapSource(lists.server.URL, "test-token")

		svc.stepBootstrapRuns(asService(t.Context()))

		assert.False(t, secretStored(t, db, "run-abc"))
		assert.Equal(t, []string{"/api/apps/om_bootstrap/runs", "/api/apps/om_bootstrap/runs"}, callPaths(lists),
			"a registered run's secret goes without asking PMM Extensions")
	})

	t.Run("keeps the secret when it cannot record the registration", func(t *testing.T) {
		db := storeTestDB(t)
		node00, _ := registerTestNode(t, db, "node00")
		storeSecret(t, db, "run-abc")
		_, err := db.Exec(`ALTER TABLE om_bootstrap_run_configs ADD CONSTRAINT refuse_new_rows CHECK (run_id = '') NOT VALID`)
		require.NoError(t, err)
		inventory := newSEPStub(t, http.StatusOK,
			fmt.Sprintf(`{"items": [{"node_id": %q, "executor_host": "node00", "services": [{"service_id": "s1"}]}], "total": 1, "offset": 0, "limit": 200}`, node00))
		logger, hook := logrustest.NewNullLogger()
		svc := (&Service{db: db, l: logger.WithField("test", t.Name())}).
			WithProbeSource(inventory.server.URL, "test-token")

		svc.completeSucceededRun(asService(t.Context()), &extensionsBootstrapRun{
			ID:             "run-abc",
			Status:         bootstrapRunSucceeded,
			ReplicaSetName: "rs-test",
			Port:           27017,
			Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
		})

		registered, err := models.FindRegisteredOmBootstrapRunIDs(db.Querier)
		require.NoError(t, err)
		assert.NotContains(t, registered, "run-abc")
		assert.True(t, secretStored(t, db, "run-abc"), "the next tick registers the run again with the stored secret")
		require.NotNil(t, hook.LastEntry())
		assert.Contains(t, hook.LastEntry().Message, "bootstrap run run-abc: registered every host, but failed to record it")
	})

	t.Run("deletes a run's secret once a cancel starts its rollback", func(t *testing.T) {
		db := storeTestDB(t)
		storeSecret(t, db, "run-abc")
		stub := newSEPStub(t, http.StatusOK, runBody("run-abc", bootstrapRunRunning, true))
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")

		svc.stepBootstrapRun(asService(t.Context()), "run-abc")

		assert.False(t, secretStored(t, db, "run-abc"))
	})

	t.Run("clears the keyFile once the run succeeds, before its hosts are registered", func(t *testing.T) {
		db := storeTestDB(t)
		storeSecret(t, db, "run-abc")
		run := `{"id": "run-abc", "status": "succeeded", "install_method": "packages", "os": "ubuntu",
		  "mongodb_version": "7.0.8", "replica_set_name": "rs-test", "started_at": "2026-01-01T00:00:00Z",
		  "hosts": [{"host": "node00", "steps": []}], "run_steps": []}`
		runs := newSEPStub(t, http.StatusOK, run)
		inventory := newSEPStub(t, http.StatusOK, `{"items": [], "total": 0, "offset": 0, "limit": 200}`)
		logger, hook := logrustest.NewNullLogger()
		svc := (&Service{db: db, l: logger.WithField("test", t.Name())}).
			WithBootstrapSource(runs.server.URL, "test-token").
			WithProbeSource(inventory.server.URL, "test-token")

		svc.stepBootstrapRun(asService(t.Context()), "run-abc")

		require.NotNil(t, hook.LastEntry())
		assert.Equal(t, "bootstrap run run-abc: executor node00 has no row in the inventory app yet", hook.LastEntry().Message)
		secret, err := models.FindOmBootstrapSecretByRunID(db.Querier, "run-abc")
		require.NoError(t, err)
		assert.Empty(t, secret.KeyFile.Reveal())
		assert.Equal(t, "monitoring-secret", secret.MongoDBPassword.Reveal(), "registration still needs the monitoring password")
	})

	t.Run("clears a keyFile only while it is stored, and goes on to register when the clear fails", func(t *testing.T) {
		db := storeTestDB(t)
		storeSecret(t, db, "run-stored")
		require.NoError(t, models.CreateOmBootstrapSecret(db.Querier, &models.OmBootstrapSecret{
			RunID:           "run-blank",
			MongoDBUsername: bootstrapMongoDBUsername,
			MongoDBPassword: "monitoring-secret",
		}))
		// Every UPDATE statement fails, even one that would change no row.
		_, err := db.Exec(`CREATE FUNCTION refuse_update() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'updates refused'; END $$`)
		require.NoError(t, err)
		_, err = db.Exec(`CREATE TRIGGER refuse_update BEFORE UPDATE ON om_bootstrap_secrets FOR EACH STATEMENT EXECUTE FUNCTION refuse_update()`)
		require.NoError(t, err)
		inventory := newSEPStub(t, http.StatusOK, `{"items": [], "total": 0, "offset": 0, "limit": 200}`)
		logger, hook := logrustest.NewNullLogger()
		svc := (&Service{db: db, l: logger.WithField("test", t.Name())}).
			WithProbeSource(inventory.server.URL, "test-token")

		for _, runID := range []string{"run-blank", "run-stored"} {
			svc.completeSucceededRun(asService(t.Context()), &extensionsBootstrapRun{
				ID:             runID,
				Status:         bootstrapRunSucceeded,
				ReplicaSetName: "rs-test",
				Port:           27017,
				Hosts:          []extensionsBootstrapHost{{Host: "node00"}},
			})
		}

		var warnings []string
		for _, entry := range hook.AllEntries() {
			if entry.Level == logrus.WarnLevel {
				warnings = append(warnings, entry.Message)
			}
		}
		assert.Equal(t, []string{
			"bootstrap run run-blank: executor node00 has no row in the inventory app yet",
			"bootstrap run run-stored: failed to clear the keyFile: failed to clear OM bootstrap keyFile: pq: updates refused (P0001)",
			"bootstrap run run-stored: executor node00 has no row in the inventory app yet",
		}, warnings)
	})

	t.Run("deletes the secrets of runs that ended where no tick saw them, and only those", func(t *testing.T) {
		db := storeTestDB(t)
		for _, runID := range []string{"run-ended", "run-flaky", "run-going", "run-listed", "run-registered", "run-unknown"} {
			storeSecret(t, db, runID)
		}
		require.NoError(t, models.MarkOmBootstrapRunRegistered(db.Querier, "run-registered"))

		stub := newSEPStubSeqCodes(t,
			[]int{http.StatusOK, http.StatusOK, http.StatusOK, http.StatusOK, http.StatusServiceUnavailable, http.StatusOK, http.StatusNotFound},
			[]string{
				`[` + runBody("run-listed", bootstrapRunRunning, false) + `]`,
				runBody("run-listed", bootstrapRunRunning, false),
				`[]`,
				runBody("run-ended", bootstrapRunRolledBack, false),
				`{"detail": "unavailable"}`,
				runBody("run-going", bootstrapRunRunning, false),
				`{"detail": "No run with id run-unknown"}`,
			})
		logger, hook := logrustest.NewNullLogger()
		logger.SetLevel(logrus.DebugLevel)
		svc := (&Service{db: db, l: logger.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")
		earlier := time.Now().Add(-time.Hour)
		svc.unknownRuns = map[string]time.Time{"run-flaky": earlier, "run-going": earlier, "run-listed": earlier, "run-registered": earlier}

		svc.stepBootstrapRuns(asService(t.Context()))

		var debugs []string
		for _, entry := range hook.AllEntries() {
			if entry.Level == logrus.DebugLevel {
				debugs = append(debugs, entry.Message)
			}
		}
		assert.Equal(t, []string{
			"bootstrap run run-flaky: failed to fetch to check its stored secrets: rpc error: code = Unavailable desc = unavailable",
		}, debugs)
		assert.Equal(t, []string{
			"/api/apps/om_bootstrap/runs",
			"/api/apps/om_bootstrap/runs/run-listed",
			"/api/apps/om_bootstrap/runs",
			"/api/apps/om_bootstrap/runs/run-ended",
			"/api/apps/om_bootstrap/runs/run-flaky",
			"/api/apps/om_bootstrap/runs/run-going",
			"/api/apps/om_bootstrap/runs/run-unknown",
		}, callPaths(stub), "a run stepped this tick or registered in PMM needs no second look")
		runIDs, err := models.FindOmBootstrapSecretRunIDs(db.Querier)
		require.NoError(t, err)
		assert.Equal(t, []string{"run-flaky", "run-going", "run-listed", "run-unknown"}, runIDs)
		assert.Equal(t, []string{"run-flaky", "run-unknown"}, slices.Sorted(maps.Keys(svc.unknownRuns)),
			"only a 404 starts or a failed fetch keeps a run's wait")
		assert.Equal(t, earlier, svc.unknownRuns["run-flaky"])
	})

	t.Run("skips the sweep on a tick where listing runs failed, but starts over the waits of the runs it listed", func(t *testing.T) {
		db := storeTestDB(t)
		storeSecret(t, db, "run-ended")
		storeSecret(t, db, "run-listed")
		stub := newSEPStubSeqCodes(t,
			[]int{http.StatusOK, http.StatusOK, http.StatusInternalServerError},
			[]string{`[` + runBody("run-listed", bootstrapRunRunning, false) + `]`, runBody("run-listed", bootstrapRunRunning, false), `{"detail": "unavailable"}`})
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")
		earlier := time.Now().Add(-time.Hour)
		svc.unknownRuns = map[string]time.Time{"run-ended": earlier, "run-listed": earlier}

		svc.stepBootstrapRuns(asService(t.Context()))

		assert.Equal(t, []string{
			"/api/apps/om_bootstrap/runs",
			"/api/apps/om_bootstrap/runs/run-listed",
			"/api/apps/om_bootstrap/runs",
		}, callPaths(stub))
		assert.True(t, secretStored(t, db, "run-ended"))
		assert.Equal(t, map[string]time.Time{"run-ended": earlier}, svc.unknownRuns)
	})

	t.Run("warns when it cannot list the stored secrets", func(t *testing.T) {
		db := storeTestDB(t)
		_, err := db.Exec(`ALTER TABLE om_bootstrap_secrets RENAME TO om_bootstrap_secrets_moved`)
		require.NoError(t, err)
		stub := newSEPStubSeq(t, http.StatusOK, `[]`, `[]`)
		logger, hook := logrustest.NewNullLogger()
		svc := (&Service{db: db, l: logger.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")

		svc.stepBootstrapRuns(asService(t.Context()))

		require.NotNil(t, hook.LastEntry())
		assert.Contains(t, hook.LastEntry().Message,
			"failed to list the bootstrap runs with stored secrets: failed to select OM bootstrap secret run IDs")
	})

	t.Run("warns once about a run PMM Extensions does not know, and keeps its secret", func(t *testing.T) {
		db := storeTestDB(t)
		storeSecret(t, db, "run-unknown")
		stub := newSEPStubSeqCodes(t,
			[]int{http.StatusOK, http.StatusOK, http.StatusNotFound, http.StatusOK, http.StatusOK, http.StatusNotFound},
			[]string{`[]`, `[]`, `{"detail": "No run with id run-unknown"}`, `[]`, `[]`, `{"detail": "No run with id run-unknown"}`})
		logger, hook := logrustest.NewNullLogger()
		svc := (&Service{db: db, l: logger.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")

		svc.stepBootstrapRuns(asService(t.Context()))
		svc.stepBootstrapRuns(asService(t.Context()))

		var warnings []string
		for _, entry := range hook.AllEntries() {
			if entry.Level == logrus.WarnLevel {
				warnings = append(warnings, entry.Message)
			}
		}
		assert.Equal(t, []string{
			"bootstrap run run-unknown: PMM Extensions does not know this run; deleting its stored secrets if it still does not in 24 hours",
		}, warnings)
		assert.Len(t, stub.calls, 6)
		assert.True(t, secretStored(t, db, "run-unknown"))
	})

	t.Run("times a run's wait from its own 404, not from the start of the sweep", func(t *testing.T) {
		db := storeTestDB(t)
		storeSecret(t, db, "run-slow")
		storeSecret(t, db, "run-unknown")
		stub := newSEPStubSeqCodes(t,
			[]int{http.StatusOK, http.StatusOK, http.StatusOK, http.StatusNotFound},
			[]string{`[]`, `[]`, runBody("run-slow", bootstrapRunRunning, false), `{"detail": "No run with id run-unknown"}`})
		var answered time.Time
		stub.mu.Lock()
		stub.beforeReply = func(call stubCall) {
			switch call.path {
			case "/api/apps/om_bootstrap/runs/run-slow":
				time.Sleep(50 * time.Millisecond)
			case "/api/apps/om_bootstrap/runs/run-unknown":
				answered = time.Now()
			}
		}
		stub.mu.Unlock()
		svc := (&Service{db: db, l: logrus.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")

		svc.stepBootstrapRuns(asService(t.Context()))

		require.Contains(t, svc.unknownRuns, "run-unknown")
		stub.mu.Lock()
		defer stub.mu.Unlock()
		assert.False(t, svc.unknownRuns["run-unknown"].Before(answered),
			"the wait began at %s, before PMM Extensions answered 404 at %s", svc.unknownRuns["run-unknown"], answered)
	})

	t.Run("deletes the secret of a run PMM Extensions has not known for a day", func(t *testing.T) {
		db := storeTestDB(t)
		storeSecret(t, db, "run-old")
		storeSecret(t, db, "run-recent")
		stub := newSEPStubSeqCodes(t,
			[]int{http.StatusOK, http.StatusOK, http.StatusNotFound, http.StatusNotFound},
			[]string{`[]`, `[]`, `{"detail": "No run with id run-old"}`, `{"detail": "No run with id run-recent"}`})
		logger, hook := logrustest.NewNullLogger()
		svc := (&Service{db: db, l: logger.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")
		recent := time.Now().Add(-23 * time.Hour)
		svc.unknownRuns = map[string]time.Time{"run-old": time.Now().Add(-25 * time.Hour), "run-recent": recent}

		svc.stepBootstrapRuns(asService(t.Context()))

		entries := hook.AllEntries()
		messages := make([]string, 0, len(entries))
		for _, entry := range entries {
			messages = append(messages, entry.Level.String()+": "+entry.Message)
		}
		assert.Equal(t, []string{
			"info: bootstrap run run-old: PMM Extensions has not known this run for 24 hours; deleted its stored secrets",
		}, messages)
		assert.False(t, secretStored(t, db, "run-old"))
		assert.True(t, secretStored(t, db, "run-recent"))
		assert.Equal(t, map[string]time.Time{"run-recent": recent}, svc.unknownRuns)
	})

	t.Run("waits out unknown runs from scratch when the stepper starts", func(t *testing.T) {
		svc := &Service{l: logrus.WithField("test", t.Name())}
		svc.unknownRuns = map[string]time.Time{"run-old": time.Now().Add(-25 * time.Hour)}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		svc.RunBootstrapStepper(ctx)

		assert.Empty(t, svc.unknownRuns)
	})

	t.Run("keeps waiting when it cannot delete the secret of a run PMM Extensions does not know", func(t *testing.T) {
		db := storeTestDB(t)
		storeSecret(t, db, "run-old")
		// A row that references the secret makes its delete fail.
		_, err := db.Exec(`CREATE TABLE secret_hold (run_id VARCHAR REFERENCES om_bootstrap_secrets (run_id))`)
		require.NoError(t, err)
		_, err = db.Exec(`INSERT INTO secret_hold (run_id) VALUES ('run-old')`)
		require.NoError(t, err)
		stub := newSEPStubSeqCodes(t,
			[]int{http.StatusOK, http.StatusOK, http.StatusNotFound},
			[]string{`[]`, `[]`, `{"detail": "No run with id run-old"}`})
		logger, hook := logrustest.NewNullLogger()
		svc := (&Service{db: db, l: logger.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")
		old := time.Now().Add(-25 * time.Hour)
		svc.unknownRuns = map[string]time.Time{"run-old": old}

		svc.stepBootstrapRuns(asService(t.Context()))

		require.NotNil(t, hook.LastEntry())
		assert.Contains(t, hook.LastEntry().Message, "bootstrap run run-old: failed to delete its stored secrets: failed to delete OM bootstrap secret")
		assert.True(t, secretStored(t, db, "run-old"))
		assert.Equal(t, map[string]time.Time{"run-old": old}, svc.unknownRuns)
	})
}

func TestRunSecretNotRegenerated(t *testing.T) {
	const gone = "bootstrap run run-abc: cancelling it: the keyFile and monitoring password are not stored, and a host has already received them"

	t.Run("generates the secret while no host has received one", func(t *testing.T) {
		db := storeTestDB(t)
		run := &extensionsBootstrapRun{
			ID:     "run-abc",
			Status: bootstrapRunRunning,
			Hosts: []extensionsBootstrapHost{
				{Host: "node00", Steps: []extensionsBootstrapStep{step(distributeKeyFileStep, bootstrapStepPending, 0)}},
				{Host: "node01", Steps: []extensionsBootstrapStep{step(distributeKeyFileStep, bootstrapStepPending, 0)}},
			},
		}
		stub := newSEPStub(t, http.StatusOK, `{"id": "run-abc", "status": "running"}`)
		logger, hook := logrustest.NewNullLogger()
		svc := (&Service{db: db, l: logger.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")

		cancelled := svc.dispatchHost(asService(t.Context()), run, "node01", distributeKeyFileStep)

		assert.False(t, cancelled)
		assert.Empty(t, hook.AllEntries())
		require.Len(t, stub.calls, 1)
		assert.Equal(t, "/api/apps/om_bootstrap/runs/run-abc/hosts/node01/steps/distribute_keyfile:dispatch", stub.calls[0].path)
		secret, err := models.FindOmBootstrapSecretByRunID(db.Querier, "run-abc")
		require.NoError(t, err)
		assert.NotEmpty(t, secret.KeyFile.Reveal())
		assert.Contains(t, stub.calls[0].body, secret.KeyFile.Reveal())
	})

	t.Run("cancels the run, and starts nothing else on that tick, instead of handing a host a new keyFile", func(t *testing.T) {
		db := storeTestDB(t)
		run := `{"id": "run-abc", "status": "running", "install_method": "packages", "os": "ubuntu",
		  "mongodb_version": "7.0.8", "replica_set_name": "rs-test", "started_at": "2026-01-01T00:00:00Z", "run_steps": [],
		  "hosts": [
		    {"host": "node00", "steps": [{"name": "distribute_keyfile", "status": "succeeded", "attempt_count": 1}]},
		    {"host": "node01", "steps": [{"name": "distribute_keyfile", "status": "pending", "attempt_count": 0}]},
		    {"host": "node02", "steps": [{"name": "install_package", "status": "failed", "attempt_count": 1},
		                                 {"name": "distribute_keyfile", "status": "pending", "attempt_count": 0}]},
		    {"host": "node03", "steps": [{"name": "distribute_keyfile", "status": "pending", "attempt_count": 0}]}]}`
		stub := newSEPStub(t, http.StatusOK, run)
		logger, hook := logrustest.NewNullLogger()
		svc := (&Service{db: db, l: logger.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")

		svc.stepBootstrapRun(asService(t.Context()), "run-abc")

		require.Len(t, stub.calls, 2)
		assert.Equal(t, "/api/apps/om_bootstrap/runs/run-abc", stub.calls[0].path)
		assert.Equal(t, "/api/apps/om_bootstrap/runs/run-abc:cancel", stub.calls[1].path)
		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, gone, hook.LastEntry().Message)
		_, err := models.FindOmBootstrapSecretByRunID(db.Querier, "run-abc")
		require.ErrorIs(t, err, models.ErrNotFound)
	})

	t.Run("cancels the run instead of retrying the monitoring user with a new password", func(t *testing.T) {
		db := storeTestDB(t)
		stub := newSEPStub(t, http.StatusOK, `{"id": "run-abc", "status": "running", "cancel_requested": true}`)
		logger, hook := logrustest.NewNullLogger()
		svc := (&Service{db: db, l: logger.WithField("test", t.Name())}).
			WithBootstrapSource(stub.server.URL, "test-token")
		run := &extensionsBootstrapRun{
			ID:       "run-abc",
			Status:   bootstrapRunRunning,
			RunSteps: []extensionsBootstrapStep{step(createMonitoringUserStep, bootstrapStepFailed, 1)},
		}

		svc.dispatchRunStep(asService(t.Context()), run, createMonitoringUserStep)

		require.Len(t, stub.calls, 1)
		assert.Equal(t, "/api/apps/om_bootstrap/runs/run-abc:cancel", stub.calls[0].path)
		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, gone, hook.LastEntry().Message)
		_, err := models.FindOmBootstrapSecretByRunID(db.Querier, "run-abc")
		require.ErrorIs(t, err, models.ErrNotFound)
	})
}
