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
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

type fakeVerifier struct {
	ready bool
	err   error
}

func (f fakeVerifier) Verify(context.Context, *models.OmOperation) (bool, error) {
	return f.ready, f.err
}

func passingCheckSet() CheckSet {
	return CheckSet{
		Facts: []CheckFact{{Name: "ready"}},
		Rules: []BlockingRule{func(CheckContext) RuleResult { return RuleResult{} }},
	}
}

func readyFacts() map[string]any { return map[string]any{"ready": true} }

func driveKind(confirms bool) OperationKind {
	return OperationKind{
		Kind:        "test",
		ConfirmsFor: func(models.OmOperationTrigger) bool { return confirms },
		LockSet: func(op *models.OmOperation) []LockResource {
			return []LockResource{{Kind: "cluster", ID: *op.ClusterID, Mode: models.OmLockExclusive}}
		},
	}
}

func TestDriveCheckingBlockingRuleFails(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := checkingOp(t, db.Querier, clusterID)

	blocking := CheckSet{
		Facts: []CheckFact{{Name: "ready"}},
		Rules: []BlockingRule{func(CheckContext) RuleResult { return RuleResult{Blocked: true, Reason: "not_ready", Path: "member-a"} }},
	}
	outcome, err := driveChecking(t.Context(), db, op, driveKind(false), blocking, map[string]any{"ready": false}, nil, nil, &fakeScanRequester{}, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, CheckFailed, outcome)

	var status, errorFields string
	var errorCode *string
	require.NoError(t, db.QueryRow("SELECT status, error_code, error_fields FROM om_operations WHERE id = $1", op.ID).
		Scan(&status, &errorCode, &errorFields))
	assert.Equal(t, string(models.OmOperationFailed), status)
	require.NotNil(t, errorCode)
	assert.Equal(t, "not_ready", *errorCode)
	assert.JSONEq(t, `{"path": "member-a"}`, errorFields, "the subject the block names is the error's path")
}

func TestDriveCheckingAwaitsConfirmation(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := checkingOp(t, db.Querier, clusterID)

	outcome, err := driveChecking(t.Context(), db, op, driveKind(true), passingCheckSet(), readyFacts(), nil, nil, &fakeScanRequester{}, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, AwaitingConfirmation, outcome)

	var status string
	var digest *string
	require.NoError(t, db.QueryRow("SELECT status, report_digest FROM om_operations WHERE id = $1", op.ID).Scan(&status, &digest))
	assert.Equal(t, string(models.OmOperationAwaitingConfirmation), status)
	assert.NotNil(t, digest)
}

func TestDriveCheckingVerifyGate(t *testing.T) {
	t.Parallel()
	minted := false
	gated := driveKind(true)
	gated.RequiresVerify = func(*models.OmOperation) bool { return true }
	gated.OnVerifyPending = func(*reform.TX, *models.OmOperation) error {
		minted = true
		return nil
	}

	driveVerifyPending := func(t *testing.T, db *reform.DB, verifier VerifyProvider) (*models.OmOperation, StartOutcome) {
		t.Helper()
		op := checkingOp(t, db.Querier, lockCluster(t, db.Querier))
		outcome, err := driveChecking(t.Context(), db, op, gated, passingCheckSet(), readyFacts(), nil, nil, &fakeScanRequester{}, nil, verifier)
		require.NoError(t, err)
		require.Equal(t, CheckVerifyPending, outcome)
		op, _, err = getOperation(db.Querier, op.ID)
		require.NoError(t, err)
		return op, outcome
	}

	t.Run("checks passing enters verify_pending and mints the credential", func(t *testing.T) {
		minted = false
		db := parallelTestDB(t)
		op, _ := driveVerifyPending(t, db, fakeVerifier{ready: false})
		assert.True(t, minted)
		assert.Equal(t, models.OmOperationVerifyPending, op.Status)
	})

	t.Run("an unverified verify_pending operation stays verify_pending", func(t *testing.T) {
		db := parallelTestDB(t)
		op, _ := driveVerifyPending(t, db, fakeVerifier{ready: false})
		outcome, err := driveChecking(t.Context(), db, op, gated, passingCheckSet(), readyFacts(), nil, nil, &fakeScanRequester{}, nil, fakeVerifier{ready: false})
		require.NoError(t, err)
		assert.Equal(t, CheckVerifyPending, outcome)

		var status string
		require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
		assert.Equal(t, string(models.OmOperationVerifyPending), status)
	})

	t.Run("a verified verify_pending operation awaits confirmation", func(t *testing.T) {
		db := parallelTestDB(t)
		op, _ := driveVerifyPending(t, db, fakeVerifier{ready: false})
		outcome, err := driveChecking(t.Context(), db, op, gated, passingCheckSet(), readyFacts(), nil, nil, &fakeScanRequester{}, nil, fakeVerifier{ready: true})
		require.NoError(t, err)
		assert.Equal(t, AwaitingConfirmation, outcome)

		var status string
		require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
		assert.Equal(t, string(models.OmOperationAwaitingConfirmation), status)
	})

	t.Run("a required gate with no verifier errors once verifying", func(t *testing.T) {
		db := parallelTestDB(t)
		op := checkingOp(t, db.Querier, lockCluster(t, db.Querier))
		outcome, err := driveChecking(t.Context(), db, op, gated, passingCheckSet(), readyFacts(), nil, nil, &fakeScanRequester{}, nil, nil)
		require.NoError(t, err)
		require.Equal(t, CheckVerifyPending, outcome)
		op, _, err = getOperation(db.Querier, op.ID)
		require.NoError(t, err)
		_, err = driveChecking(t.Context(), db, op, gated, passingCheckSet(), readyFacts(), nil, nil, &fakeScanRequester{}, nil, nil)
		require.Error(t, err)
	})
}

func TestDriveCheckingRunsWithoutConfirmation(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := checkingOp(t, db.Querier, clusterID)

	outcome, err := driveChecking(t.Context(), db, op, driveKind(false), passingCheckSet(), readyFacts(), nil, nil, &fakeScanRequester{}, fakeCheckProvider{set: passingCheckSet(), facts: readyFacts()}, nil)
	require.NoError(t, err)
	assert.Equal(t, StartedRunning, outcome)

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
	assert.Equal(t, string(models.OmOperationRunning), status)
	assert.Equal(t, 1, heldLocks(t, db, op.ID))
}

func TestDriveCheckingRechecksReadinessUnderLock(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := checkingOp(t, db.Querier, clusterID)

	set := CheckSet{
		Facts: []CheckFact{{Name: "ready"}},
		Rules: []BlockingRule{func(c CheckContext) RuleResult {
			if c.Facts["ready"] != true {
				return RuleResult{Blocked: true, Reason: "not_ready"}
			}
			return RuleResult{}
		}},
	}
	drifted := fakeCheckProvider{set: set, facts: map[string]any{"ready": false}}
	outcome, err := driveChecking(t.Context(), db, op, driveKind(false), set, readyFacts(), nil, nil, &fakeScanRequester{}, drifted, nil)
	require.NoError(t, err)
	assert.Equal(t, StartStaleInput, outcome, "the under-lock re-check catches readiness that drifted since the pre-lock read")

	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM om_operations WHERE id = $1", op.ID).Scan(&status))
	assert.Equal(t, string(models.OmOperationChecking), status)
	assert.Equal(t, 0, heldLocks(t, db, op.ID), "a bounced start releases the locks it took")
}

func TestDriveCheckingRequestsRescanWhenStale(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := checkingOp(t, db.Querier, clusterID)
	op.ReportDigest = new("stale-digest")

	fake := &fakeScanRequester{}
	outcome, err := driveChecking(t.Context(), db, op, driveKind(false), passingCheckSet(), readyFacts(), nil, nil, fake, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, CheckRescanRequested, outcome)
	assert.Len(t, fake.requests, 1)
}

func TestDriveCheckingRequestsRescanWhenOverAge(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := checkingOp(t, db.Querier, clusterID)

	checkSet := CheckSet{
		Facts: []CheckFact{{Name: "ready", MaxAge: time.Minute}},
		Rules: []BlockingRule{func(CheckContext) RuleResult { return RuleResult{} }},
	}
	digest, err := computeReportDigest(checkSet, readyFacts())
	require.NoError(t, err)
	op.ReportDigest = &digest

	fake := &fakeScanRequester{}
	outcome, err := driveChecking(t.Context(), db, op, driveKind(false), checkSet, readyFacts(), map[string]time.Duration{"ready": time.Hour}, nil, fake, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, CheckRescanRequested, outcome)
	assert.Len(t, fake.requests, 1)
}

func TestDriveCheckingWaitsForPostResumeScan(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := checkingOp(t, db.Querier, clusterID)
	resumedAt := time.Now()
	_, err := db.Exec("UPDATE om_operations SET rescan_requested_at = $1 WHERE id = $2", resumedAt, op.ID)
	require.NoError(t, err)
	op.RescanRequestedAt = &resumedAt

	fake := &fakeScanRequester{}
	ages := map[string]time.Duration{"ready": time.Hour}
	outcome, err := driveChecking(t.Context(), db, op, driveKind(true), passingCheckSet(), readyFacts(), ages, nil, fake, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, CheckRescanRequested, outcome, "a resume waits for a reading collected after it, not one left over from before")
	assert.Len(t, fake.requests, 1)

	var requestedAt *time.Time
	require.NoError(t, db.QueryRow("SELECT rescan_requested_at FROM om_operations WHERE id = $1", op.ID).Scan(&requestedAt))
	assert.NotNil(t, requestedAt, "the request stands until a post-resume reading arrives")
}

func TestDriveCheckingJudgesAfterPostResumeScan(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := checkingOp(t, db.Querier, clusterID)
	resumedAt := time.Now().Add(-time.Hour)
	_, err := db.Exec("UPDATE om_operations SET rescan_requested_at = $1 WHERE id = $2", resumedAt, op.ID)
	require.NoError(t, err)
	op.RescanRequestedAt = &resumedAt

	fake := &fakeScanRequester{}
	ages := map[string]time.Duration{"ready": time.Second}
	outcome, err := driveChecking(t.Context(), db, op, driveKind(true), passingCheckSet(), readyFacts(), ages, nil, fake, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, AwaitingConfirmation, outcome, "a reading collected after the resume is judged")
	assert.Empty(t, fake.requests)

	var requestedAt *time.Time
	require.NoError(t, db.QueryRow("SELECT rescan_requested_at FROM om_operations WHERE id = $1", op.ID).Scan(&requestedAt))
	assert.Nil(t, requestedAt, "the request is cleared once a post-resume reading arrives")
}

// fakeCheckScans answers each check scan request with the run state set for its key, running by default.
type fakeCheckScans struct {
	states  map[string]string
	keys    []string
	err     error
	failKey string
}

func (f *fakeCheckScans) requestCheckScan(_, _, idempotencyKey string) (*scanRun, error) {
	if f.err != nil {
		return nil, f.err
	}
	if idempotencyKey == f.failKey {
		return nil, errors.New("extensions unavailable")
	}
	f.keys = append(f.keys, idempotencyKey)
	return &scanRun{RunID: "run-" + idempotencyKey, Status: cmp.Or(f.states[idempotencyKey], scanRunRunning)}, nil
}

func TestCheckScans(t *testing.T) {
	t.Parallel()
	start := time.Now()
	paced := func() (*checkScans, *fakeCheckScans, *time.Time) {
		fake := &fakeCheckScans{states: map[string]string{}}
		clock := start
		scans := newCheckScans(fake)
		scans.now = func() time.Time { return clock }
		return scans, fake, &clock
	}

	t.Run("asks again for a report no sooner than the floor", func(t *testing.T) {
		t.Parallel()
		scans, fake, clock := paced()
		require.NoError(t, scans.RequestScan("op", "test_check", "op:1"))
		*clock = start.Add(checkScanFloor - time.Second)
		require.NoError(t, scans.RequestScan("op", "test_check", "op:1"))
		assert.Equal(t, []string{"op:1"}, fake.keys)

		*clock = start.Add(checkScanFloor)
		require.NoError(t, scans.RequestScan("op", "test_check", "op:1"))
		require.NoError(t, scans.RequestScan("op", "test_check", "op:2"))
		assert.Equal(t, []string{"op:1", "op:1", "op:2"}, fake.keys, "another report is asked for at once")
	})

	for _, state := range []string{scanRunSuccess, scanRunPartial, scanRunFailed, scanRunSkipped} {
		t.Run("a scan that ended "+state+" is followed at once by one under a new key", func(t *testing.T) {
			t.Parallel()
			scans, fake, clock := paced()
			fake.states["op:1"] = state
			require.NoError(t, scans.RequestScan("op", "test_check", "op:1"))
			next := fmt.Sprintf("op:1/%d", start.Unix())
			assert.Equal(t, []string{"op:1", next}, fake.keys)

			*clock = start.Add(checkScanFloor / 2)
			require.NoError(t, scans.RequestScan("op", "test_check", "op:1"))
			*clock = start.Add(checkScanFloor)
			require.NoError(t, scans.RequestScan("op", "test_check", "op:1"))
			assert.Equal(t, []string{"op:1", next, next}, fake.keys, "the new key stands while its scan runs")

			fake.states[next] = state
			*clock = start.Add(2 * checkScanFloor)
			require.NoError(t, scans.RequestScan("op", "test_check", "op:1"))
			assert.Equal(t, []string{"op:1", next, next, next, fmt.Sprintf("op:1/%d", clock.Unix())}, fake.keys,
				"the new key's scan ending is followed by another")
		})
	}

	t.Run("a scan that is running keeps its key", func(t *testing.T) {
		t.Parallel()
		scans, fake, clock := paced()
		require.NoError(t, scans.RequestScan("op", "test_check", "op:1"))
		*clock = start.Add(checkScanFloor)
		require.NoError(t, scans.RequestScan("op", "test_check", "op:1"))
		assert.Equal(t, []string{"op:1", "op:1"}, fake.keys)
	})

	t.Run("a failed request under the new key is made again at once", func(t *testing.T) {
		t.Parallel()
		scans, fake, _ := paced()
		fake.states["op:1"] = scanRunSuccess
		next := fmt.Sprintf("op:1/%d", start.Unix())
		fake.failKey = next
		require.EqualError(t, scans.RequestScan("op", "test_check", "op:1"), "extensions unavailable")
		fake.failKey = ""
		require.NoError(t, scans.RequestScan("op", "test_check", "op:1"))
		assert.Equal(t, []string{"op:1", "op:1", next}, fake.keys)
	})

	t.Run("a request that failed is made again at once", func(t *testing.T) {
		t.Parallel()
		scans, fake, _ := paced()
		fake.err = errors.New("extensions unavailable")
		require.EqualError(t, scans.RequestScan("op", "test_check", "op:1"), "extensions unavailable")
		fake.err = nil
		require.NoError(t, scans.RequestScan("op", "test_check", "op:1"))
		assert.Equal(t, []string{"op:1"}, fake.keys)
	})

	t.Run("forgets a report the driver stopped asking for", func(t *testing.T) {
		t.Parallel()
		scans, _, clock := paced()
		require.NoError(t, scans.RequestScan("op", "test_check", "op:1"))
		*clock = start.Add(checkScanForget + time.Second)
		require.NoError(t, scans.RequestScan("op", "test_check", "op:2"))
		assert.Equal(t, []string{"op:2"}, slices.Collect(maps.Keys(scans.last)))
	})
}

func TestRunnerRescansACheckThatEndedPartial(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	op := checkingOp(t, db.Querier, clusterID)
	kind := driveKind(true)
	kind.CheckSet = func(*models.OmOperation) CheckSet {
		return CheckSet{Facts: []CheckFact{{Name: "ready", MaxAge: time.Minute}}}
	}
	kind.Subjects = func(*models.OmOperation) []CheckSubject {
		return []CheckSubject{{Kind: subjectKindMember, Key: "member-a"}, {Kind: subjectKindMember, Key: "member-b"}}
	}
	reg := NewOperationRegistry()
	require.NoError(t, reg.Register(kind))
	reader := &fakeFactReader{
		check: "test_check",
		facts: map[string]map[string]any{"member-a": readyFacts(), "member-b": readyFacts()},
		at:    map[string]time.Time{"member-a": time.Now(), "member-b": time.Now().Add(-time.Hour)},
	}
	fake := &fakeCheckScans{states: map[string]string{}}
	scans := newCheckScans(fake)
	clock := time.Now()
	scans.now = func() time.Time { return clock }
	runner := NewRunner(db, logrus.WithField("test", t.Name()), reg, newFactCheckProvider(reader), pendingStepExecutorProvider{}, scans, nil)
	_, version := opStatus(t, db, op.ID)
	reportKey := fmt.Sprintf("%s:%d", op.ID, version)
	// ticks drives the runner on its two-second cadence for the given time.
	ticks := func(d time.Duration) {
		for range d / defaultRunnerInterval {
			runner.Tick(t.Context())
			clock = clock.Add(defaultRunnerInterval)
		}
	}

	ticks(checkScanFloor)
	assert.Equal(t, []string{reportKey}, fake.keys, "one request while its scan runs")
	fake.states[reportKey] = scanRunPartial
	ticks(checkScanFloor)
	require.Len(t, fake.keys, 3, "the request after the floor finds the scan ended and asks under a new key at once")
	assert.Equal(t, reportKey, fake.keys[1])
	assert.Regexp(t, "^"+reportKey+"/[0-9]+$", fake.keys[2])
	status, _ := opStatus(t, db, op.ID)
	assert.Equal(t, string(models.OmOperationChecking), status)

	reader.at["member-b"] = time.Now()
	runner.Tick(t.Context())
	status, _ = opStatus(t, db, op.ID)
	assert.Equal(t, string(models.OmOperationAwaitingConfirmation), status, "the member read again lets the check pass")
	assert.Len(t, fake.keys, 3)
}
