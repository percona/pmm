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
	"encoding/json"
	"regexp"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// installedReadings gives every member a reading of an installed agent and the cluster a read that found no
// storage, all collected at.
func (r pbmRun) installedReadings(at time.Time) {
	for _, memberID := range r.memberIDs {
		r.reader.facts[memberID] = map[string]any{factPbmHostInstalled: true}
		r.reader.at[memberID] = at
	}
	r.reader.facts[r.clusterID] = map[string]any{factPbmClusterState: pbmStateNotConfigured}
	r.reader.at[r.clusterID] = at
}

// removedReadings gives every member a reading of no agent, collected at.
func (r pbmRun) removedReadings(at time.Time) {
	for _, memberID := range r.memberIDs {
		r.reader.facts[memberID] = map[string]any{factPbmHostInstalled: false}
		r.reader.at[memberID] = at
	}
}

// assertRefreshWarning asserts the refresh step logged its failure once, at Warn, with cause.
func assertRefreshWarning(t *testing.T, hook *logrustest.Hook, cause string) {
	t.Helper()
	var warnings []*logrus.Entry
	for _, entry := range hook.AllEntries() {
		if entry.Level <= logrus.WarnLevel {
			warnings = append(warnings, entry)
		}
	}
	require.Len(t, warnings, 1)
	assert.Equal(t, logrus.WarnLevel, warnings[0].Level)
	assert.Equal(t, "failed to refresh the backup state", warnings[0].Message)
	assert.EqualError(t, warnings[0].Data[logrus.ErrorKey].(error), cause)
}

// mustJSON encodes a step reference.
func mustJSON(t *testing.T, ref pbmStepRef) []byte {
	t.Helper()
	encoded, err := json.Marshal(ref)
	require.NoError(t, err)
	return encoded
}

// storeResult records a probe's result on the step, as the driver does before the next probe.
func storeResult(t *testing.T, db *reform.DB, key string, result []byte) {
	t.Helper()
	_, err := db.Exec("UPDATE om_operation_steps SET result = $1 WHERE idempotency_key = $2", result, key)
	require.NoError(t, err)
}

func TestPbmRefreshStep(t *testing.T) {
	t.Parallel()
	started := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	scan := func(state string) *scanRun {
		return &scanRun{RunID: "scan-1", Status: state, StartedAt: started}
	}

	t.Run("an install waits for readings collected after its scan, then succeeds", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmRefreshStep)
		key := run.step(t, db, plan, nil)
		run.installedReadings(started.Add(-time.Second))
		run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, key+"/0", pbmTestHosts[0]).
			Return(scan(scanRunRunning), nil).Once()
		run.scans.On("getScanRun", mock.Anything, "scan-1").Return(scan(scanRunRunning), nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result, "a running scan has stored no reading yet")
		ref := decodeStepRef(t, resultJSON)
		assert.Equal(t, "scan-1", ref.RunID)
		assert.Equal(t, started, ref.ScanStartedAt.UTC())
		require.NotNil(t, ref.RequestedAt)
		assert.Empty(t, ref.Reason)
		storeResult(t, db, key, resultJSON)

		run.installedReadings(started.Add(time.Second))
		run.reader.at[run.clusterID] = started.Add(-time.Second)
		run.scans.On("getScanRun", mock.Anything, "scan-1").Return(scan(scanRunPartial), nil).Once()
		result, resultJSON, err = run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result,
			"the members alone do not refresh an install, and a cluster reading from before the scan does not count")
		storeResult(t, db, key, resultJSON)

		run.reader.at[run.clusterID] = started.Add(time.Second)
		run.scans.On("getScanRun", mock.Anything, "scan-1").Return(scan(scanRunSuccess), nil).Once()
		result, resultJSON, err = run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
		assert.Equal(t, "scan-1", decodeStepRef(t, resultJSON).RunID, "a later probe reads the scan it requested, never a new one")
	})

	t.Run("an uninstall reads the members without a cluster read", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmUninstallKind)
		plan := run.runPlan(-1, pbmRefreshStep)
		key := run.step(t, db, plan, nil)
		run.removedReadings(started.Add(time.Second))
		run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, key+"/0", "").
			Return(scan(scanRunRunning), nil).Once()
		run.scans.On("getScanRun", mock.Anything, "scan-1").Return(scan(scanRunSuccess), nil).Once()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
	})

	t.Run("does not read the readings while the scan runs", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmRefreshStep)
		key := run.step(t, db, plan, pbmStepRef{RunID: "scan-1", ScanStartedAt: &started, RequestedAt: new(time.Now())})
		run.installedReadings(started.Add(time.Second))
		run.scans.On("getScanRun", mock.Anything, "scan-1").Return(scan(scanRunRunning), nil).Once()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result, "the readings are read once the scan has ended")
	})

	t.Run("requests a new scan at once for a failed run stored without its request time", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmRefreshStep)
		key := run.step(t, db, plan, pbmStepRef{RunID: "scan-1", ScanStartedAt: &started, RequestedAt: new(time.Now())})
		run.scans.On("getScanRun", mock.Anything, "scan-1").Return(scan("failed"), nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		ref := decodeStepRef(t, resultJSON)
		assert.Equal(t, 1, ref.Dispatch)
		assert.Empty(t, ref.RunID)
	})

	t.Run("succeeds without a scan when no member took a host step", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmUninstallKind)
		params := pbmParamsOf(run.op)
		for i := range params.Members {
			params.Members[i].HostStep = false
		}
		encoded, err := json.Marshal(params)
		require.NoError(t, err)
		run.op.Params = encoded
		plan := run.runPlan(-1, pbmRefreshStep)
		key := run.step(t, db, plan, nil)

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
	})

	t.Run("fails once the wait is over, with the reason the operation shows", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmRefreshStep)
		key := run.step(t, db, plan, pbmStepRef{
			RunID: "scan-1", ScanStartedAt: &started, RequestedAt: new(time.Now().Add(-pbmRefreshWait - time.Second)),
		})
		run.scans.On("getScanRun", mock.Anything, "scan-1").Return(scan(scanRunRunning), nil).Once()
		logger, hook := logrustest.NewNullLogger()
		logger.SetLevel(logrus.DebugLevel)
		run.executor.l = logrus.NewEntry(logger)

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, pbmReasonStateNotRefreshed, decodeStepRef(t, resultJSON).Reason)
		assertRefreshWarning(t, hook, "scan scan-1 is running with no reading collected since it started")

		_, err = db.Exec("UPDATE om_operation_steps SET status = $1, result = $2, finished_at = now() WHERE idempotency_key = $3",
			models.OmStepFailed, resultJSON, key)
		require.NoError(t, err)
		run.op.Status, run.op.ErrorCode = models.OmOperationFailed, new(string(StepResultFailed))
		detail, host := pbmFailure(db.Querier, logrus.WithField("test", t.Name()), run.op)
		require.NotNil(t, detail)
		assert.Equal(t, "PBM was installed and verified, but the backup state could not be refreshed", *detail)
		assert.Nil(t, host, "the refresh runs on the replica set, not on a member")
	})

	t.Run("succeeds past the wait when the readings arrived", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmRefreshStep)
		key := run.step(t, db, plan, pbmStepRef{
			RunID: "scan-1", ScanStartedAt: &started, RequestedAt: new(time.Now().Add(-pbmRefreshWait - time.Second)),
		})
		run.installedReadings(started.Add(time.Second))
		run.scans.On("getScanRun", mock.Anything, "scan-1").Return(scan(scanRunSuccess), nil).Once()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
	})

	// pastFloor stores a probe's result as if its scan had been requested a request floor ago.
	pastFloor := func(t *testing.T, db *reform.DB, key string, resultJSON []byte) {
		t.Helper()
		ref := decodeStepRef(t, resultJSON)
		require.NotNil(t, ref.ScanRequestedAt)
		ref.ScanRequestedAt = new(time.Now().Add(-checkScanFloor - time.Second))
		storeResult(t, db, key, mustJSON(t, ref))
	}

	t.Run("requests no new scan within the floor after a failed one, then does", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmRefreshStep)
		key := run.step(t, db, plan, nil)
		run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, key+"/0", pbmTestHosts[0]).
			Return(scan(scanRunRunning), nil).Once()
		run.scans.On("getScanRun", mock.Anything, "scan-1").Return(scan("failed"), nil).Times(3)

		var resultJSON []byte
		for range 2 {
			var result StepResultKind
			var err error
			result, resultJSON, err = run.executor.Run(t.Context(), plan, key)
			require.NoError(t, err)
			assert.Equal(t, StepResultTimedOut, result)
			ref := decodeStepRef(t, resultJSON)
			assert.Equal(t, "scan-1", ref.RunID, "the failed scan stays the step's scan within the floor")
			assert.Zero(t, ref.Dispatch)
			storeResult(t, db, key, resultJSON)
		}
		windowStart := decodeStepRef(t, resultJSON).RequestedAt
		require.NotNil(t, windowStart)

		pastFloor(t, db, key, resultJSON)
		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		ref := decodeStepRef(t, resultJSON)
		assert.Equal(t, 1, ref.Dispatch)
		assert.Empty(t, ref.RunID)
		assert.Nil(t, ref.ScanStartedAt)
		assert.Nil(t, ref.ScanRequestedAt)
		require.NotNil(t, ref.RequestedAt)
		assert.True(t, windowStart.Equal(*ref.RequestedAt), "the window still starts at the first request")
		storeResult(t, db, key, resultJSON)

		later := &scanRun{RunID: "scan-2", Status: scanRunRunning, StartedAt: started.Add(time.Minute)}
		run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, key+"/1", pbmTestHosts[0]).
			Return(later, nil).Once()
		run.scans.On("getScanRun", mock.Anything, "scan-2").Return(later, nil).Once()
		result, resultJSON, err = run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		ref = decodeStepRef(t, resultJSON)
		assert.Equal(t, "scan-2", ref.RunID)
		assert.NotNil(t, ref.ScanRequestedAt)
	})

	for _, state := range []string{scanRunPartial, scanRunFailed, scanRunSkipped} {
		t.Run("requests a new scan when the scan is "+state+", and fails once the wait is over", func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			run := newPbmRun(t, db, pbmInstallKind)
			plan := run.runPlan(-1, pbmRefreshStep)
			key := run.step(t, db, plan, nil)
			run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, key+"/0", pbmTestHosts[0]).
				Return(scan(scanRunRunning), nil).Once()
			run.scans.On("getScanRun", mock.Anything, "scan-1").Return(scan(state), nil).Twice()
			logger, hook := logrustest.NewNullLogger()
			logger.SetLevel(logrus.DebugLevel)
			run.executor.l = logrus.NewEntry(logger)

			result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
			require.NoError(t, err)
			assert.Equal(t, StepResultTimedOut, result)
			pastFloor(t, db, key, resultJSON)
			result, resultJSON, err = run.executor.Run(t.Context(), plan, key)
			require.NoError(t, err)
			assert.Equal(t, StepResultTimedOut, result, "a scan that ended inside the wait is tried again")
			ref := decodeStepRef(t, resultJSON)
			assert.Equal(t, 1, ref.Dispatch)
			assert.Empty(t, ref.RunID)
			assert.Empty(t, ref.Reason)
			require.Len(t, hook.AllEntries(), 2)
			for _, entry := range hook.AllEntries() {
				assert.Equal(t, logrus.DebugLevel, entry.Level, "a retry logs below Warn")
			}
			hook.Reset()

			ref.RequestedAt = new(time.Now().Add(-pbmRefreshWait - time.Second))
			storeResult(t, db, key, mustJSON(t, ref))
			again := &scanRun{RunID: "scan-2", Status: state, StartedAt: started.Add(time.Minute)}
			run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, key+"/1", pbmTestHosts[0]).
				Return(again, nil).Once()
			run.scans.On("getScanRun", mock.Anything, "scan-2").Return(again, nil).Once()
			result, resultJSON, err = run.executor.Run(t.Context(), plan, key)
			require.NoError(t, err)
			assert.Equal(t, StepResultFailed, result)
			assert.Equal(t, pbmReasonStateNotRefreshed, decodeStepRef(t, resultJSON).Reason)
			assertRefreshWarning(t, hook, "scan scan-2 ended "+state)
		})
	}

	t.Run("succeeds on a new scan after a failed one inside the wait", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmRefreshStep)
		key := run.step(t, db, plan, nil)
		run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, key+"/0", pbmTestHosts[0]).
			Return(scan(scanRunRunning), nil).Once()
		run.scans.On("getScanRun", mock.Anything, "scan-1").Return(scan("failed"), nil).Twice()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		pastFloor(t, db, key, resultJSON)
		result, resultJSON, err = run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		storeResult(t, db, key, resultJSON)

		later := started.Add(time.Minute)
		run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, key+"/1", pbmTestHosts[0]).
			Return(&scanRun{RunID: "scan-2", Status: scanRunRunning, StartedAt: later}, nil).Once()
		run.scans.On("getScanRun", mock.Anything, "scan-2").
			Return(&scanRun{RunID: "scan-2", Status: scanRunSuccess, StartedAt: later}, nil).Once()
		run.installedReadings(later.Add(time.Second))
		result, resultJSON, err = run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
		assert.Equal(t, "scan-2", decodeStepRef(t, resultJSON).RunID)
	})

	t.Run("retries a scan it could not request until the wait is over", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmRefreshStep)
		key := run.step(t, db, plan, nil)
		unreachable := status.Error(codes.Unavailable, "PMM Extensions is unreachable: connection refused")
		run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, key+"/0", pbmTestHosts[0]).
			Return(nil, unreachable).Twice()
		logger, hook := logrustest.NewNullLogger()
		logger.SetLevel(logrus.DebugLevel)
		run.executor.l = logrus.NewEntry(logger)

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		ref := decodeStepRef(t, resultJSON)
		assert.Empty(t, ref.RunID)
		assert.Zero(t, ref.Dispatch, "a request that failed is sent again under its key")
		require.NotNil(t, ref.RequestedAt)
		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, logrus.DebugLevel, hook.LastEntry().Level, "a retry logs below Warn")
		hook.Reset()

		ref.RequestedAt = new(time.Now().Add(-pbmRefreshWait - time.Second))
		storeResult(t, db, key, mustJSON(t, ref))
		result, resultJSON, err = run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, pbmReasonStateNotRefreshed, decodeStepRef(t, resultJSON).Reason)
		assertRefreshWarning(t, hook, "rpc error: code = Unavailable desc = PMM Extensions is unreachable: connection refused")
	})

	t.Run("requests under a new key once a refused request's run reads failed", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmRefreshStep)
		key := run.step(t, db, plan, nil)
		queueDown := status.Error(codes.Unavailable, "Could not queue the scan: PMM Extensions' task queue is not answering")
		run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, key+"/0", pbmTestHosts[0]).
			Return(nil, queueDown).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Zero(t, decodeStepRef(t, resultJSON).Dispatch)
		storeResult(t, db, key, resultJSON)

		run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, key+"/0", pbmTestHosts[0]).
			Return(scan("failed"), nil).Once()
		run.scans.On("getScanRun", mock.Anything, "scan-1").Return(scan("failed"), nil).Twice()
		result, resultJSON, err = run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result, "the refused key returns the failed run it recorded")
		ref := decodeStepRef(t, resultJSON)
		assert.Equal(t, "scan-1", ref.RunID, "the floor runs from the retry that returned the recorded run")
		assert.Zero(t, ref.Dispatch)
		pastFloor(t, db, key, resultJSON)
		result, resultJSON, err = run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
		assert.Equal(t, 1, decodeStepRef(t, resultJSON).Dispatch)
		storeResult(t, db, key, resultJSON)

		later := started.Add(time.Minute)
		run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, key+"/1", pbmTestHosts[0]).
			Return(&scanRun{RunID: "scan-2", Status: scanRunRunning, StartedAt: later}, nil).Once()
		run.scans.On("getScanRun", mock.Anything, "scan-2").
			Return(&scanRun{RunID: "scan-2", Status: scanRunSuccess, StartedAt: later}, nil).Once()
		run.installedReadings(later.Add(time.Second))
		result, _, err = run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result)
	})

	t.Run("a resume restarts the wait under a new key", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmRefreshStep)
		requested := time.Now().Add(-pbmRefreshWait - time.Second)
		key := run.step(t, db, plan, pbmStepRef{RunID: "scan-1", ScanStartedAt: &started, RequestedAt: &requested})
		run.op.DeadlineAt = new(time.Now().Add(pbmDeadline))
		later := started.Add(time.Hour)
		run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, key+"/1", pbmTestHosts[0]).
			Return(&scanRun{RunID: "scan-2", Status: scanRunRunning, StartedAt: later}, nil).Once()
		run.scans.On("getScanRun", mock.Anything, "scan-2").
			Return(&scanRun{RunID: "scan-2", Status: scanRunRunning, StartedAt: later}, nil).Once()

		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result, "the window restarted with the resume")
		ref := decodeStepRef(t, resultJSON)
		assert.Equal(t, "scan-2", ref.RunID)
		assert.Equal(t, 1, ref.Dispatch)
		require.NotNil(t, ref.RequestedAt)
		assert.True(t, ref.RequestedAt.After(requested))
		storeResult(t, db, key, resultJSON)

		run.installedReadings(later.Add(time.Second))
		run.scans.On("getScanRun", mock.Anything, "scan-2").
			Return(&scanRun{RunID: "scan-2", Status: scanRunSuccess, StartedAt: later}, nil).Once()
		result, _, err = run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultOk, result, "a probe after the restart keeps its scan")
	})

	t.Run("a configure with storage key steps keeps its scan until it is resumed", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newKeyRun(t, db, true)
		plan := run.runPlan(-1, pbmRefreshStep)
		confirmed := time.Now().Add(-5 * time.Minute)
		run.op.DeadlineAt = new(confirmed.Add(PbmConfigureKind(run.reg).deadline(run.op)))
		requested, applied := time.Now().Add(-time.Minute), confirmed.Add(time.Minute)
		key := run.step(t, db, plan, pbmStepRef{
			RunID: "scan-1", ScanStartedAt: &started, ScanRequestedAt: &requested, RequestedAt: &requested, AppliedAt: &applied, Reader: pbmTestHosts[0],
		})
		run.scans.On("getScanRun", mock.Anything, "scan-1").
			Return(&scanRun{RunID: "scan-1", Status: scanRunRunning, StartedAt: started}, nil).Twice()
		for range 2 {
			result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
			require.NoError(t, err)
			assert.Equal(t, StepResultTimedOut, result)
			assert.Equal(t, "scan-1", decodeStepRef(t, resultJSON).RunID)
			storeResult(t, db, key, resultJSON)
		}

		run.op.DeadlineAt = new(time.Now().Add(PbmConfigureKind(run.reg).deadline(run.op)))
		run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, key+"/1", pbmTestHosts[0]).
			Return(&scanRun{RunID: "scan-2", Status: scanRunRunning, StartedAt: started}, nil).Once()
		run.scans.On("getScanRun", mock.Anything, "scan-2").
			Return(&scanRun{RunID: "scan-2", Status: scanRunRunning, StartedAt: started}, nil).Once()
		_, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, "scan-2", decodeStepRef(t, resultJSON).RunID)
	})

	t.Run("keeps waiting while the readings cannot be read, then fails", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmRefreshStep)
		key := run.step(t, db, plan, pbmStepRef{RunID: "scan-1", ScanStartedAt: &started, RequestedAt: new(time.Now())})
		run.installedReadings(started.Add(time.Second))
		run.reader.errs = map[string]error{run.clusterID: status.Error(codes.Unavailable, "PMM Extensions is unreachable: connection refused")}
		run.scans.On("getScanRun", mock.Anything, "scan-1").Return(scan(scanRunSuccess), nil).Twice()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)

		storeResult(t, db, key, mustJSON(t, pbmStepRef{
			RunID: "scan-1", ScanStartedAt: &started, RequestedAt: new(time.Now().Add(-pbmRefreshWait - time.Second)),
		}))
		result, resultJSON, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultFailed, result)
		assert.Equal(t, pbmReasonStateNotRefreshed, decodeStepRef(t, resultJSON).Reason)
	})

	t.Run("keeps waiting while the scan cannot be read", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		run := newPbmRun(t, db, pbmInstallKind)
		plan := run.runPlan(-1, pbmRefreshStep)
		key := run.step(t, db, plan, pbmStepRef{RunID: "scan-1", ScanStartedAt: &started, RequestedAt: new(time.Now())})
		run.scans.On("getScanRun", mock.Anything, "scan-1").
			Return(nil, status.Error(codes.Unavailable, "PMM Extensions is unreachable: connection refused")).Once()

		result, _, err := run.executor.Run(t.Context(), plan, key)
		require.NoError(t, err)
		assert.Equal(t, StepResultTimedOut, result)
	})
}

func TestPbmRefreshResume(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newPbmRun(t, db, pbmInstallKind)
	kind := PbmInstallKind()
	require.NoError(t, acquireLocks(db.Querier, run.op.ID, kind.LockSet(run.op)))
	epoch := acquireLease(t, db.Querier, "driver")
	plans := kind.Steps(run.op)
	refresh := plans[len(plans)-1]
	require.Equal(t, pbmRefreshStep, refresh.Step)
	for _, plan := range plans[:len(plans)-1] {
		run.step(t, db, plan, nil)
	}
	_, err := db.Exec("UPDATE om_operation_steps SET status = $1 WHERE operation_id = $2", models.OmStepSucceeded, run.op.ID)
	require.NoError(t, err)

	run.removedReadings(time.Now().Add(-time.Hour))
	summary, _, err := buildPbmSummary(t.Context(), run.reader, db.Querier, run.clusterID, time.Now())
	require.NoError(t, err)
	assert.Equal(t, pbmStateNotInstalled, summary.State, "the reading before the install")

	first, second := refresh.idempotencyKey(run.op.ID, 1), refresh.idempotencyKey(run.op.ID, 2)+"/0"
	firstStart := time.Now().UTC().Add(-time.Minute)
	run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, first+"/0", pbmTestHosts[0]).
		Return(&scanRun{RunID: "scan-1", Status: scanRunRunning, StartedAt: firstStart}, nil).Once()
	run.scans.On("getScanRun", mock.Anything, "scan-1").
		Return(&scanRun{RunID: "scan-1", Status: scanRunRunning, StartedAt: firstStart}, nil).Once()

	outcome, err := driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepPending, outcome)
	storeResult(t, db, first, mustJSON(t, pbmStepRef{
		RunID: "scan-1", ScanStartedAt: &firstStart, RequestedAt: new(time.Now().Add(-pbmRefreshWait - time.Second)),
	}))
	run.scans.On("getScanRun", mock.Anything, "scan-1").
		Return(&scanRun{RunID: "scan-1", Status: "failed", StartedAt: firstStart}, nil).Once()

	outcome, err = driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepFailed, outcome)
	op, _, err := getOperation(db.Querier, run.op.ID)
	require.NoError(t, err)
	require.Equal(t, models.OmOperationFailed, op.Status)
	detail, _ := pbmFailure(db.Querier, logrus.WithField("test", t.Name()), op)
	require.NotNil(t, detail)
	assert.Equal(t, "PBM was installed and verified, but the backup state could not be refreshed", *detail)

	resumed, err := resumeOperation(t.Context(), db, op, op.Version, kind)
	require.NoError(t, err)
	require.True(t, resumed)

	secondStart := time.Now().UTC()
	run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, second, pbmTestHosts[0]).
		Return(&scanRun{RunID: "scan-2", Status: scanRunRunning, StartedAt: secondStart}, nil).Once()
	run.scans.On("getScanRun", mock.Anything, "scan-2").
		Run(func(mock.Arguments) { run.installedReadings(secondStart.Add(time.Second)) }).
		Return(&scanRun{RunID: "scan-2", Status: scanRunSuccess, StartedAt: secondStart}, nil).Once()

	outcome, err = driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepSucceeded, outcome)
	outcome, err = driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunOperationSucceeded, outcome)

	var attempts []int
	rows, err := db.Query("SELECT attempt FROM om_operation_steps WHERE operation_id = $1 AND step = $2 ORDER BY attempt",
		run.op.ID, pbmRefreshStep)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var attempt int
		require.NoError(t, rows.Scan(&attempt))
		attempts = append(attempts, attempt)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []int{1, 2}, attempts, "the resume reran the refresh alone, as a new attempt")
	assert.Equal(t, len(plans)+1, stepCount(t, db, run.op.ID))

	summary, _, err = buildPbmSummary(t.Context(), run.reader, db.Querier, run.clusterID, time.Now())
	require.NoError(t, err)
	assert.Equal(t, pbmStateNotConfigured, summary.State, "the summary reads the install's state as soon as it succeeded")
}

func TestPbmRefreshResumeAfterTimeout(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	run := newPbmRun(t, db, pbmInstallKind)
	kind := PbmInstallKind()
	require.NoError(t, acquireLocks(db.Querier, run.op.ID, kind.LockSet(run.op)))
	epoch := acquireLease(t, db.Querier, "driver")
	plans := kind.Steps(run.op)
	refresh := plans[len(plans)-1]
	for _, plan := range plans[:len(plans)-1] {
		run.step(t, db, plan, nil)
	}
	_, err := db.Exec("UPDATE om_operation_steps SET status = $1 WHERE operation_id = $2", models.OmStepSucceeded, run.op.ID)
	require.NoError(t, err)

	key := refresh.idempotencyKey(run.op.ID, 1)
	firstStart := time.Now().UTC().Add(-pbmRefreshWait - time.Minute)
	run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, key+"/0", pbmTestHosts[0]).
		Return(&scanRun{RunID: "scan-1", Status: scanRunRunning, StartedAt: firstStart}, nil).Once()
	run.scans.On("getScanRun", mock.Anything, "scan-1").
		Return(&scanRun{RunID: "scan-1", Status: scanRunRunning, StartedAt: firstStart}, nil).Once()
	outcome, err := driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepPending, outcome)
	storeResult(t, db, key, mustJSON(t, pbmStepRef{RunID: "scan-1", ScanStartedAt: &firstStart, RequestedAt: &firstStart}))

	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return failRunningOperation(tx, run.op, kind, reasonOperationTimedOut, epoch)
	}))
	op, _, err := getOperation(db.Querier, run.op.ID)
	require.NoError(t, err)
	detail, host := pbmFailure(db.Querier, logrus.WithField("test", t.Name()), op)
	require.NotNil(t, detail, "a timeout in the refresh says the install itself is done")
	assert.Equal(t, "PBM was installed and verified, but the backup state could not be refreshed", *detail)
	assert.Nil(t, host)

	resumed, err := resumeOperation(t.Context(), db, op, op.Version, kind)
	require.NoError(t, err)
	require.True(t, resumed)
	run.executor.op, _, err = getOperation(db.Querier, run.op.ID)
	require.NoError(t, err)

	secondStart := time.Now().UTC()
	run.scans.On("startClusterScan", mock.Anything, run.clusterID, scanProfileManaged, key+"/1", pbmTestHosts[0]).
		Return(&scanRun{RunID: "scan-2", Status: scanRunRunning, StartedAt: secondStart}, nil).Once()
	run.scans.On("getScanRun", mock.Anything, "scan-2").
		Run(func(mock.Arguments) { run.installedReadings(secondStart.Add(time.Second)) }).
		Return(&scanRun{RunID: "scan-2", Status: scanRunSuccess, StartedAt: secondStart}, nil).Once()
	outcome, err = driveRunning(t.Context(), db, run.op.ID, kind, run.executor, epoch)
	require.NoError(t, err)
	assert.Equal(t, RunStepSucceeded, outcome, "the re-probe after the resume scans again instead of failing on the old wait")
	assert.Equal(t, len(plans), stepCount(t, db, run.op.ID), "the resume re-probed the step it timed out in")
}

func TestPbmTimeoutFailure(t *testing.T) {
	t.Parallel()
	timedOut := func(t *testing.T, db *reform.DB, kind string, steps ...models.OmStepStatus) *models.OmOperation {
		t.Helper()
		run := newPbmRun(t, db, kind)
		run.op.Status, run.op.ErrorCode = models.OmOperationFailed, new(reasonOperationTimedOut)
		for i, stepStatus := range steps {
			step := pbmRefreshStep
			if stepStatus == "" {
				step, stepStatus = pbmVerifyStep, models.OmStepUnknown
			}
			require.NoError(t, db.Insert(&models.OmOperationStep{
				ID: uuid.New().String(), OperationID: run.op.ID, TargetKind: models.OmStepTargetReplicaSet,
				TargetID: run.replicaSetID, Phase: pbmRunPhase, Step: step, Attempt: int32(i + 1),
				IdempotencyKey: uuid.New().String(), Status: stepStatus, Epoch: 3,
			}))
		}
		return run.op
	}

	t.Run("names the refresh an uninstall timed out in", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		op := timedOut(t, db, pbmUninstallKind, models.OmStepFailed, models.OmStepUnknown)
		detail, host := pbmFailure(db.Querier, logrus.WithField("test", t.Name()), op)
		require.NotNil(t, detail)
		assert.Equal(t, "PBM was removed and its user dropped, but the backup state could not be refreshed", *detail)
		assert.Nil(t, host)
	})

	t.Run("nothing for a timeout before the refresh", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		op := timedOut(t, db, pbmInstallKind, "")
		detail, host := pbmFailure(db.Querier, logrus.WithField("test", t.Name()), op)
		assert.Nil(t, detail)
		assert.Nil(t, host)
	})

	t.Run("nothing once the refresh succeeded", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		op := timedOut(t, db, pbmInstallKind, models.OmStepFailed, models.OmStepSucceeded)
		detail, _ := pbmFailure(db.Querier, logrus.WithField("test", t.Name()), op)
		assert.Nil(t, detail)
	})

	for name, tc := range map[string]struct {
		applies []models.OmStepStatus
		want    string
	}{
		"names the refresh a configure timed out in after its apply": {
			applies: []models.OmStepStatus{models.OmStepSucceeded},
			want:    "PBM was configured, but the backup state could not be refreshed",
		},
		"names the refresh after the apply a resume reopened": {
			applies: []models.OmStepStatus{models.OmStepSucceeded, models.OmStepSucceeded},
			want:    "PBM was configured, but the backup state could not be refreshed",
		},
		"nothing for a configure that timed out applying again": {
			applies: []models.OmStepStatus{models.OmStepSucceeded, models.OmStepPlanned},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			op := timedOut(t, db, pbmConfigureKind, models.OmStepFailed)
			for i, stepStatus := range tc.applies {
				require.NoError(t, db.Insert(&models.OmOperationStep{
					ID: uuid.New().String(), OperationID: op.ID, TargetKind: models.OmStepTargetReplicaSet,
					TargetID: pbmParamsOf(op).ReplicaSetID, Phase: pbmRunPhase, Step: pbmConfigApplyStep, Attempt: int32(i + 1),
					IdempotencyKey: uuid.New().String(), Status: stepStatus, Epoch: 3,
				}))
			}
			detail, _ := pbmFailure(db.Querier, logrus.WithField("test", t.Name()), op)
			if tc.want == "" {
				assert.Nil(t, detail)
				return
			}
			require.NotNil(t, detail)
			assert.Equal(t, tc.want, *detail)
		})
	}

	t.Run("names the backup agents a configure still waited for", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		op := timedOut(t, db, pbmConfigureKind, models.OmStepUnknown)
		_, err := db.Exec("UPDATE om_operation_steps SET result = $1 WHERE operation_id = $2",
			encodeJSON(pbmStepRef{Nodes: []string{"node-b:27018"}}), op.ID)
		require.NoError(t, err)
		cause := pbmFailureOf(db.Querier, logrus.WithField("test", t.Name()), op)
		assert.Equal(t, pbmReasonAgentsNotOk, cause.reason)
		require.NotNil(t, cause.detail)
		assert.Equal(t, "PBM was configured, but PBM last reported that pbm-agent is not ok on node-b:27018; check that mongod and pbm-agent run there or, "+
			"if a host is gone for good, remove that host from the replica set, then resume", *cause.detail)
	})

	refreshQuery := "SELECT (SELECT status FROM om_operation_steps WHERE operation_id = $1 AND step = $2 ORDER BY attempt DESC LIMIT 1), " +
		"(SELECT result FROM om_operation_steps WHERE operation_id = $1 AND step = $2 ORDER BY attempt DESC LIMIT 1), " +
		"(SELECT status FROM om_operation_steps WHERE operation_id = $1 AND step = $3 ORDER BY dispatched_at DESC NULLS LAST, attempt DESC LIMIT 1)"
	timedOutOp := &models.OmOperation{
		ID: "op-1", Kind: pbmInstallKind, Status: models.OmOperationFailed, ErrorCode: new(reasonOperationTimedOut),
	}

	t.Run("nothing, logged once, when the refresh step cannot be read", func(t *testing.T) {
		db, mock := mockDB(t)
		mock.ExpectQuery(regexp.QuoteMeta(refreshQuery)).WithArgs("op-1", pbmRefreshStep, pbmConfigApplyStep).WillReturnError(errConnectionReset)
		logger, hook := logrustest.NewNullLogger()

		detail, host := pbmFailure(db.Querier, logrus.NewEntry(logger), timedOutOp)
		assert.Nil(t, detail)
		assert.Nil(t, host)
		require.Len(t, hook.AllEntries(), 1)
		entry := hook.LastEntry()
		assert.Equal(t, logrus.WarnLevel, entry.Level)
		assert.Equal(t, "failed to read the refresh step of a timed-out operation", entry.Message)
		assert.Equal(t, "op-1", entry.Data["operation_id"])
		assert.Equal(t, errConnectionReset, entry.Data[logrus.ErrorKey])
	})

	t.Run("nothing, and no log, when no refresh step ran", func(t *testing.T) {
		db, mock := mockDB(t)
		mock.ExpectQuery(regexp.QuoteMeta(refreshQuery)).WithArgs("op-1", pbmRefreshStep, pbmConfigApplyStep).
			WillReturnRows(sqlmock.NewRows([]string{"refresh", "result", "apply"}).AddRow(nil, nil, nil))
		logger, hook := logrustest.NewNullLogger()

		detail, host := pbmFailure(db.Querier, logrus.NewEntry(logger), timedOutOp)
		assert.Nil(t, detail)
		assert.Nil(t, host)
		assert.Empty(t, hook.AllEntries())
	})
}

// newSummaryRefresh is an operation whose steps before the refresh are done, in its running state.
func newSummaryRefresh(t *testing.T, kind OperationKind, deadline time.Duration) (backupRun, StepPlan, int64) {
	t.Helper()
	db := parallelTestDB(t)
	run := backupRun{pbmRun: newPbmRun(t, db, kind.Kind), db: db}
	plans := kind.Steps(run.op)
	refresh := plans[len(plans)-1]
	require.Equal(t, pbmRefreshStep, refresh.Step)
	for _, plan := range plans[:len(plans)-1] {
		insertStepResult(t, db, run.op, plan.Step, models.OmStepSucceeded, pbmStepRef{})
	}
	run.op.DeadlineAt = new(time.Now().UTC().Add(deadline))
	require.NoError(t, db.Save(run.op))
	return run, refresh, acquireLease(t, db.Querier, "driver")
}

// backupsRead gives the cluster a read of the backup state by a member that counts backups.
func (r backupRun) backupsRead(at time.Time, member, count int) {
	r.reader.facts[r.clusterID] = map[string]any{
		factPbmClusterState: pbmStateRead, factPbmClusterReader: pbmTestHosts[member], factPbmClusterBackupCount: float64(count),
	}
	r.reader.at[r.clusterID] = at
}

func TestSummaryRefresh(t *testing.T) {
	t.Parallel()
	for _, kind := range []OperationKind{
		{Kind: backupRunKind, Steps: backupRunSteps}, {Kind: backupDeleteKind, Steps: backupDeleteSteps}, {Kind: restoreRunKind, Steps: restoreRunSteps},
	} {
		t.Run("a "+kind.Kind+" whose work is done succeeds with a new summary", func(t *testing.T) {
			t.Parallel()
			run, refresh, epoch := newSummaryRefresh(t, kind, time.Hour)
			started := time.Now().UTC()
			run.backupsRead(started.Add(-time.Minute), 1, 1)
			key := refresh.idempotencyKey(run.op.ID, 1)
			run.scans.On("startPbmScan", mock.Anything, run.clusterID, key, pbmTestHosts[1]).
				Return(&scanRun{RunID: "scan-1", Status: scanRunRunning, StartedAt: started}, nil).Once()
			outcome, err := driveRunning(t.Context(), run.db, run.op.ID, kind, run.executor, epoch)
			require.NoError(t, err)
			require.Equal(t, RunStepPending, outcome)

			run.scans.On("getScanRun", mock.Anything, "scan-1").Return(&scanRun{RunID: "scan-1", Status: scanRunRunning}, nil).Once()
			outcome, err = driveRunning(t.Context(), run.db, run.op.ID, kind, run.executor, epoch)
			require.NoError(t, err)
			require.Equal(t, RunStepPending, outcome)

			run.scans.On("getScanRun", mock.Anything, "scan-1").Run(func(mock.Arguments) { run.backupsRead(started, 1, 2) }).
				Return(&scanRun{RunID: "scan-1", Status: scanRunSuccess}, nil).Once()
			outcome, err = driveRunning(t.Context(), run.db, run.op.ID, kind, run.executor, epoch)
			require.NoError(t, err)
			require.Equal(t, RunStepSucceeded, outcome)
			op, _, err := getOperation(run.db.Querier, run.op.ID)
			require.NoError(t, err)
			assert.Equal(t, models.OmOperationRunning, op.Status)
			summary, _, err := buildPbmSummary(t.Context(), run.reader, run.db.Querier, run.clusterID, time.Now())
			require.NoError(t, err)
			assert.EqualValues(t, 2, summary.BackupCount, "the count is new before the operation has succeeded")

			outcome, err = driveRunning(t.Context(), run.db, run.op.ID, kind, run.executor, epoch)
			require.NoError(t, err)
			assert.Equal(t, RunOperationSucceeded, outcome)
		})
	}
}

func TestSummaryRefreshNeverFails(t *testing.T) {
	t.Parallel()
	started := time.Now().UTC()
	scan := func(state string) *scanRun { return &scanRun{RunID: "scan-1", Status: state, StartedAt: started} }
	for name, tc := range map[string]struct {
		noMember bool
		// startErr fails the request and getErr the look at the scan, both until the wait is over.
		startErr, getErr, readErr error
		// ends is how the scan ends, after the time waited.
		ends   *scanRun
		waited time.Duration
		state  string
		cause  string
	}{
		"while PMM Extensions is away":      {startErr: errConnectionReset, cause: "connection reset"},
		"when PMM Extensions goes away":     {getErr: errConnectionReset, cause: "connection reset"},
		"when the reading cannot be read":   {ends: scan(scanRunSuccess), readErr: errConnectionReset, cause: "connection reset"},
		"when the scan failed":              {ends: scan(scanRunFailed), cause: "scan scan-1 is failed with no reading collected since it started"},
		"when the scan takes too long":      {ends: scan(scanRunRunning), waited: pbmSummaryRefreshWait, cause: "scan scan-1 is running with no reading collected since it started"},
		"when the scan could not read PBM":  {ends: scan(scanRunSuccess), state: pbmStateUnreadable, cause: "scan scan-1 could not read PBM"},
		"when no member can read the state": {noMember: true, cause: "no member can read the backup state"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run, refresh, _ := newSummaryRefresh(t, BackupRunKind(), time.Hour)
			logger, hook := logrustest.NewNullLogger()
			run.executor.l = logrus.NewEntry(logger)
			run.backupsRead(started.Add(-time.Minute), 1, 1)
			if tc.noMember {
				params := pbmParamsOf(run.op)
				for i := range params.Members {
					params.Members[i].HostStep = false
				}
				run.op.Params = encodeJSON(params)
			}
			key := run.begin(t, refresh.Step)
			waited := func(d time.Duration) {
				run.change(t, key, func(ref *pbmStepRef) { ref.RequestedAt = new(ref.RequestedAt.Add(-d)) })
			}
			asked := 1
			if tc.startErr != nil {
				asked = 3
			}
			if !tc.noMember {
				run.scans.On("startPbmScan", mock.Anything, run.clusterID, key, pbmTestHosts[1]).Return(scan(scanRunRunning), tc.startErr).Times(asked)
			}
			kind, ref := run.tick(t, refresh.Step, key)
			if tc.ends != nil || tc.getErr != nil {
				require.Equal(t, StepResultTimedOut, kind)
				asked = 1
				if tc.getErr != nil || tc.readErr != nil {
					asked = 3
				}
				run.scans.On("getScanRun", mock.Anything, "scan-1").Return(tc.ends, tc.getErr).Times(asked)
				run.reader.errs = map[string]error{run.clusterID: tc.readErr}
				if tc.state != "" {
					run.backupsRead(started, 1, 1)
					run.reader.facts[run.clusterID][factPbmClusterState] = tc.state
				}
				waited(tc.waited)
				kind, ref = run.tick(t, refresh.Step, key)
			}
			if tc.startErr != nil || tc.getErr != nil || tc.readErr != nil {
				for _, d := range []time.Duration{pbmSummaryRefreshWait / 2, pbmSummaryRefreshWait / 2} {
					require.Equal(t, StepResultTimedOut, kind, "it tries again")
					assert.Empty(t, ref.Reason)
					waited(d)
					kind, ref = run.tick(t, refresh.Step, key)
				}
			}
			assert.Equal(t, StepResultOk, kind)
			assert.Equal(t, pbmReasonStateNotRefreshed, ref.Reason)
			require.Len(t, hook.AllEntries(), 1)
			assert.Equal(t, logrus.WarnLevel, hook.LastEntry().Level)
			assert.EqualError(t, hook.LastEntry().Data[logrus.ErrorKey].(error), tc.cause)
		})
	}
}

func TestSummaryRefreshAsksAgain(t *testing.T) {
	t.Parallel()
	started := time.Now().UTC()
	run, refresh, _ := newSummaryRefresh(t, BackupRunKind(), time.Hour)
	run.backupsRead(started.Add(-time.Minute), 1, 1)
	key := run.begin(t, refresh.Step)
	run.scans.On("startPbmScan", mock.Anything, run.clusterID, key, pbmTestHosts[1]).Return(nil, errConnectionReset).Once()
	kind, _ := run.tick(t, refresh.Step, key)
	require.Equal(t, StepResultTimedOut, kind)

	run.scans.On("startPbmScan", mock.Anything, run.clusterID, key, pbmTestHosts[1]).
		Return(&scanRun{RunID: "scan-1", Status: scanRunRunning, StartedAt: started}, nil).Once()
	kind, _ = run.tick(t, refresh.Step, key)
	require.Equal(t, StepResultTimedOut, kind)

	run.backupsRead(started, 1, 2)
	run.scans.On("getScanRun", mock.Anything, "scan-1").Return(&scanRun{RunID: "scan-1", Status: scanRunSuccess}, nil).Once()
	kind, ref := run.tick(t, refresh.Step, key)
	assert.Equal(t, StepResultOk, kind)
	assert.Empty(t, ref.Reason)
}

func TestSummaryRefreshLeftByAShutdown(t *testing.T) {
	t.Parallel()
	run, refresh, _ := newSummaryRefresh(t, BackupRunKind(), time.Hour)
	key := run.begin(t, refresh.Step)
	ctx, cancel := context.WithCancel(t.Context())
	run.scans.On("startPbmScan", mock.Anything, run.clusterID, key, pbmTestHosts[1]).
		Run(func(mock.Arguments) { cancel() }).Return(nil, context.Canceled).Once()
	_, _, err := run.executor.Run(ctx, refresh, key)
	require.ErrorIs(t, err, context.Canceled, "the next leader asks again under the same key")
}

func TestSummaryRefreshHasNoDeadline(t *testing.T) {
	t.Parallel()
	run, refresh, epoch := newSummaryRefresh(t, BackupRunKind(), -time.Second)
	runner := NewRunner(run.db, run.executor.l, NewOperationRegistry(), nil, nil, nil, nil)
	key := run.begin(t, refresh.Step)
	run.scans.On("startPbmScan", mock.Anything, run.clusterID, key, pbmTestHosts[1]).Return(nil, errConnectionReset).Twice()
	for range 2 {
		run.tick(t, refresh.Step, key)
		runner.failExpired(t.Context(), epoch)
		op, _, err := getOperation(run.db.Querier, run.op.ID)
		require.NoError(t, err)
		assert.Equal(t, models.OmOperationRunning, op.Status)
		assert.Nil(t, op.DeadlineAt)
		// A resume gives the operation a deadline again.
		_, err = run.db.Exec("UPDATE om_operations SET deadline_at = now() WHERE id = $1", run.op.ID)
		require.NoError(t, err)
	}
}

func TestSummaryRefreshNeedsTheDeadlineCleared(t *testing.T) {
	t.Parallel()
	db, mock := mockDB(t)
	failNext(mock, "UPDATE om_operations SET deadline_at = NULL")
	executor := &pbmStepExecutor{db: db, op: &models.OmOperation{ID: "op-1", DeadlineAt: new(time.Now())}}
	_, _, err := executor.runSummaryRefresh(t.Context(), "key", pbmParams{}, pbmStepRef{})
	require.ErrorContains(t, err, "failed to clear the deadline of operation op-1")
}

func TestSummaryReader(t *testing.T) {
	t.Parallel()
	run := newBackupRun(t)
	params := pbmParamsOf(run.op)
	assert.Equal(t, pbmTestHosts[1], run.executor.summaryReader(t.Context(), params), "without a read, not the primary")
	run.backupsRead(time.Now(), 0, 1)
	assert.Equal(t, pbmTestHosts[0], run.executor.summaryReader(t.Context(), params), "the member that read it last")
	run.reader.facts[run.clusterID][factPbmClusterState] = pbmStateUnreadable
	assert.Equal(t, pbmTestHosts[1], run.executor.summaryReader(t.Context(), params), "not one whose read failed")
	run.backupsRead(time.Now(), 0, 1)
	params.Members[0].HostStep = false
	assert.Equal(t, pbmTestHosts[1], run.executor.summaryReader(t.Context(), params), "not one that PMM runs nothing on")
}
