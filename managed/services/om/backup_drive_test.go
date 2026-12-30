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
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// scriptedHostSteps answers every host step with the next observation scripted for its kind and records what it was sent.
type scriptedHostSteps struct {
	script map[string][]extensionsPbmHostStepObservation
	sent   []string
	kinds  map[string]string
}

func (s *scriptedHostSteps) dispatchHostStep(_ context.Context, req extensionsPbmHostStepRequest) (*extensionsHostStepResponse, error) {
	s.sent = append(s.sent, req.StepKind)
	s.kinds[req.IdempotencyKey] = req.StepKind
	return accepted(req.IdempotencyKey), nil
}

func (s *scriptedHostSteps) observeHostStep(_ context.Context, submissionID string) (*extensionsPbmHostStepObservation, error) {
	kind := s.kinds[submissionID]
	if len(s.script[kind]) == 0 {
		return nil, errors.New("nothing scripted for " + kind)
	}
	next := s.script[kind][0]
	s.script[kind] = s.script[kind][1:]
	return &next, nil
}

// pbmExecutorOf gives every operation the executor, as the operation the driver read.
type pbmExecutorOf struct {
	executor *pbmStepExecutor
}

func (p pbmExecutorOf) Executor(op *models.OmOperation, _ OperationKind) (StepExecutor, error) {
	executor := *p.executor
	executor.op = op
	return &executor, nil
}

func TestBackupRunDriven(t *testing.T) {
	t.Parallel()
	run := newBackupRun(t)
	_, err := run.db.Exec("UPDATE om_operations SET status = 'checking', params = $1 WHERE id = $2", run.op.Params, run.op.ID)
	require.NoError(t, err)
	now := time.Now().UTC().Truncate(time.Second)
	name := backupNameAt(now)
	ok := func(result *pbmHostStepResult) extensionsPbmHostStepObservation {
		return extensionsPbmHostStepObservation{Status: hostStepObserveOk, Result: result}
	}
	describe := func(status string) extensionsPbmHostStepObservation {
		result := describeResult(status, status)
		result.Name, result.Start = name, new(now.Unix())
		if status == "done" {
			result.LastWrite, result.Finish, result.Size = new(now.Unix()+7), new(now.Unix()+9), new(int64(95351))
		}
		return ok(result)
	}
	unread := extensionsPbmHostStepObservation{Status: hostStepObserveFailed, Reason: new("pbm_unread")}
	manifest := &pbmHostStepResult{}
	manifest.Kind, manifest.NamespacesSource = pbmHostStepManifest, "archive"
	manifest.Namespaces = []backupNamespace{}
	hosts := &scriptedHostSteps{kinds: map[string]string{}, script: map[string][]extensionsPbmHostStepObservation{
		pbmHostStepStatus: {ok(listing("2026-12-09T13:47:28Z")), ok(listing(name, "2026-12-09T13:47:28Z"))},
		pbmHostStepBackupStart: {{
			Status: hostStepObserveFailed, Reason: new("start_unconfirmed"),
			CommandStartedAt: new(now.Unix()), CommandEndedAt: new(now.Unix() + 5),
		}},
		pbmHostStepDescribeBackup: {describe("running"), unread, unread, unread, unread, unread, describe("done")},
		pbmHostStepManifest:       {ok(manifest)},
	}}
	run.executor.backup = hosts
	registry := NewOperationRegistry()
	require.NoError(t, registry.Register(BackupRunKind()))
	runner := NewRunner(run.db, run.executor.l, registry, fakeCheckProvider{}, pbmExecutorOf{run.executor}, &fakeScanRequester{}, nil)
	svc := &Service{db: run.db, operationRegistry: registry, l: run.executor.l}
	// drive ticks until the operation has the status, with no wait between two reads.
	drive := func(want models.OmOperationStatus, between func()) *omv1.Operation {
		for range 40 {
			runner.Tick(t.Context())
			resp, err := svc.GetOperation(t.Context(), &omv1.GetOperationRequest{OperationId: run.op.ID})
			require.NoError(t, err)
			if resp.Operation.Status == string(want) {
				return resp.Operation
			}
			_, err = run.db.Exec("UPDATE om_operation_steps SET result = result - 'read_at' WHERE operation_id = $1", run.op.ID)
			require.NoError(t, err)
			if between != nil {
				between()
			}
		}
		require.Fail(t, "the operation did not become "+string(want))
		return nil
	}

	failed := drive(models.OmOperationFailed, func() {
		_, err := run.db.Exec("UPDATE om_operation_steps SET result = jsonb_set(result, '{failing_since}', to_jsonb(now() - interval '11 minutes')) "+
			"WHERE operation_id = $1 AND result ? 'failing_since'", run.op.ID)
		require.NoError(t, err)
	})
	assert.Equal(t, "pbm_unread", failed.GetFailureReason())
	assert.Equal(t, "PBM's answer could not be read; PBM may still be running the backup. Resume to keep watching it", failed.GetErrorDetail())
	assert.Equal(t, models.OmBackupRunning, run.record(t, name).Status)

	_, err = svc.ResumeOperation(t.Context(), &omv1.ResumeOperationRequest{OperationId: run.op.ID, Version: failed.Version})
	require.NoError(t, err)
	scan := &scanRun{RunID: "scan-1", Status: scanRunSuccess, StartedAt: now}
	run.scans.On("startPbmScan", mock.Anything, run.clusterID, run.runPlan(-1, pbmRefreshStep).idempotencyKey(run.op.ID, 1), pbmTestHosts[1]).
		Return(scan, nil).Once()
	run.scans.On("getScanRun", mock.Anything, "scan-1").Run(func(mock.Arguments) { run.backupsRead(now, 1, 2) }).Return(scan, nil).Once()
	done := drive(models.OmOperationSucceeded, nil)
	assert.Nil(t, done.FailureReason)

	backup := run.record(t, name)
	assert.Equal(t, models.OmBackupDone, backup.Status)
	assert.Equal(t, models.OmBackupOnDemand, backup.Origin)
	assert.Equal(t, run.op.ID, *backup.OperationID)
	assert.Equal(t, now.Add(7*time.Second), *backup.RestoreTo)
	assert.JSONEq(t, `["start_adopted"]`, string(backup.Warnings))
	require.NoError(t, run.db.FindByPrimaryKeyTo(&models.OmBackupManifest{}, backup.ID))
	assert.Equal(t, name, acceptedPrefix(t, run.db, run.clusterID).BackupName)
	assert.Equal(t, []string{pbmHostStepStatus, pbmHostStepBackupStart, pbmHostStepStatus, pbmHostStepDescribeBackup, pbmHostStepManifest},
		slices.Compact(hosts.sent), "the backup is started once")
}
