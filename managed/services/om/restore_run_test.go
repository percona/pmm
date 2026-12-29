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
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// restoreSim plays the hosts, PBM and MongoDB for a restore: a step acts once per key and answers a repeat the same.
type restoreSim struct {
	state     restoreState
	mode      int
	canSwitch bool
	inventory *clusterInventory
	// script is what PBM's record of the restore becomes, one per reading once it was sent; the last one stays.
	script []restoreRecord
	// answer overrides the outcome of a step kind; one that returns nil lets the step act.
	answer map[string]func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation
	// lose fails the first send of every step after it acted, as when PMM stops before it stored the answer.
	lose bool
	// behind is how far the hosts' clocks are behind PMM's.
	behind time.Duration
	// foreign is how many backup agents of other users run on each host.
	foreign int
	// keepsLogins says that users can log in after the restore as before, and written are those a step wrote.
	keepsLogins bool
	restored    bool
	written     []string
	// agentsSince is when the backup agents run since, by the hosts' clocks.
	agentsSince int64

	lost     map[string]bool
	outcomes map[string]*extensionsPbmHostStepObservation
	requests []extensionsPbmHostStepRequest
	name     string

	// away are the nodes without a connected pmm-agent, keys the first request under each key, one that was refused included,
	// and conflicts how many requests came under the key of another, of which a test expects wantConflicts.
	away                     map[string]bool
	keys                     map[string]extensionsPbmHostStepRequest
	conflicts, wantConflicts int
	// refuses says whether PMM Extensions answer a request with a conflict, and whether they submitted it before that; refused are the keys.
	refuses func(req extensionsPbmHostStepRequest) (conflict, submitted bool)
	refused []string
}

func simEnds(status, reason string, result *pbmHostStepResult) *extensionsPbmHostStepObservation {
	obs := &extensionsPbmHostStepObservation{Status: status, Result: result}
	if reason != "" {
		obs.Reason = &reason
	}
	return obs
}

func simFails(reason string) func(extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
	return func(extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
		return simEnds(hostStepObserveFailed, reason, nil)
	}
}

// failsOn is an answer that no step on the node gets through.
func failsOn(nodeID string) func(extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
	return func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
		if req.NodeID != nodeID {
			return nil
		}
		return simEnds(hostStepObserveFailed, "no_connection", nil)
	}
}

// simLogin is a member's answer to a login.
func simLogin(req extensionsPbmHostStepRequest, loggedIn, primary bool) *extensionsPbmHostStepObservation {
	result := &pbmHostStepResult{Username: req.Params.Username, LoggedIn: &loggedIn, Primary: &primary}
	result.Kind = pbmHostStepUserLogin
	return simEnds(hostStepObserveOk, "", result)
}

func (s *restoreSim) dispatchHostStep(_ context.Context, req extensionsPbmHostStepRequest) (*extensionsHostStepResponse, error) {
	first, known := s.keys[req.IdempotencyKey]
	switch {
	case !known:
		s.keys[req.IdempotencyKey] = req
	case first.StepKind != req.StepKind:
		s.conflicts++
		return nil, status.Error(codes.Aborted, "the idempotency key already names another step")
	case first.NodeID != req.NodeID || string(encodeJSON(first.Params)) != string(encodeJSON(req.Params)):
		s.conflicts++
		return nil, status.Error(codes.Aborted, "the dispatch was refused: a stale leader epoch, a drifted descriptor, or a cancelled key")
	}
	conflict, submitted := false, false
	if s.refuses != nil {
		conflict, submitted = s.refuses(req)
	}
	if conflict {
		s.refused = append(s.refused, req.IdempotencyKey)
		if submitted && s.outcomes[req.IdempotencyKey] == nil {
			s.requests = append(s.requests, req)
			s.outcomes[req.IdempotencyKey] = s.act(req)
		}
		return nil, status.Error(codes.Aborted, "the dispatch was refused")
	}
	if s.outcomes[req.IdempotencyKey] == nil && s.away[req.NodeID] {
		return &extensionsHostStepResponse{Refusal: &hostStepRefusal{Kind: "blocked", Reason: hostStepRefusalTargetUnavailable}}, nil
	}
	if s.outcomes[req.IdempotencyKey] == nil {
		s.requests = append(s.requests, req)
		s.outcomes[req.IdempotencyKey] = s.act(req)
	}
	if s.lose && !s.lost[req.IdempotencyKey] {
		s.lost[req.IdempotencyKey] = true
		return nil, errConnectionReset
	}
	return accepted(req.IdempotencyKey), nil
}

func (s *restoreSim) observeHostStep(_ context.Context, submissionID string) (*extensionsPbmHostStepObservation, error) {
	obs := s.outcomes[submissionID]
	if obs == nil {
		return nil, errors.New("unknown submission " + submissionID)
	}
	return obs, nil
}

func (s *restoreSim) act(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
	answer := s.answer[req.StepKind]
	if answer != nil {
		obs := answer(req)
		if obs != nil {
			return obs
		}
	}
	result := &pbmHostStepResult{}
	switch req.StepKind {
	case pbmHostStepStatus:
		result = listing(testBackupName)
		result.Running = s.running()
	case pbmHostStepDescribeBackup:
		result = describedBackup()
	case pbmHostStepInventory:
		result = inventoryResult(s.inventory)
	case pbmHostStepWriteBlock:
		before := s.mode
		switch req.Params.Action {
		case writeBlockOn:
			s.mode = 2
		case writeBlockOff:
			s.mode = writeBlockModeOff
		}
		result = writesAre(before, s.mode, s.canSwitch)
	case pbmHostStepRestoreState:
		result.RestoreState = s.read()
	case pbmHostStepRestoreStart:
		if s.clock() >= req.Params.SendBefore {
			return simEnds(hostStepObserveFailed, restoreReasonTooLate, nil)
		}
		s.send(req.Params.Name)
		s.restored = true
		result.Name = s.name
	case pbmHostStepRestoreWithdraw:
		s.state.Commands = slices.DeleteFunc(s.state.Commands, func(command restoreCommand) bool { return command.Name == req.Params.Name })
	case pbmHostStepAgentRestart:
		if req.Params.Action == agentActionRestart {
			s.agentsSince = time.Now().Unix() + 1000
		}
		result.AgentProcess = &agentProcess{Running: true, StartedAt: new(s.agentsSince), ReadAt: time.Now().Unix(), ForeignProcesses: s.foreign}
	case pbmHostStepUsersUpsert:
		s.written = append(s.written, req.Params.Username)
		result.Username = req.Params.Username
	case pbmHostStepUserLogin:
		// A restore takes every login until the user is written again.
		return simLogin(req, s.keepsLogins || !s.restored || slices.Contains(s.written, req.Params.Username), true)
	default:
		return simEnds(hostStepObserveFailed, "unknown_step", nil)
	}
	result.Kind = req.StepKind
	return simEnds(hostStepObserveOk, "", result)
}

// send puts a restore command in PBM.
func (s *restoreSim) send(backup string) {
	// PBM replaces the lock of a dead operation.
	s.state.Locks = []restoreLock{}
	number := len(s.state.Commands) + 1
	s.name = fmt.Sprintf("2026-12-26T10:31:%02d.178024080Z", number)
	s.state.Commands = append([]restoreCommand{{
		ID: fmt.Sprintf("command-%d", number), Name: s.name, Backup: backup, SentAt: time.Now().Unix(),
	}}, s.state.Commands...)
}

// running names the restore whose lock is there as PBM's status does, by its backup.
func (s *restoreSim) running() *backupRunning {
	i := slices.IndexFunc(s.state.Locks, func(lock restoreLock) bool { return lock.Type == pbmLockRestore })
	if i < 0 {
		return nil
	}
	running := &backupRunning{Type: pbmLockRestore, Stalled: !s.state.fresh(s.state.Locks[i].HeartbeatAt, restoreSilentAfter)}
	for _, record := range s.state.Records {
		if record.ID == s.state.Locks[i].ID {
			running.Name = record.Backup
		}
	}
	return running
}

// clock returns the time by the hosts' clocks.
func (s *restoreSim) clock() int64 { return time.Now().Add(-s.behind).Unix() }

// read moves PBM's record on and returns the state, a minute later by cluster time.
func (s *restoreSim) read() *restoreState {
	s.state.ClusterTime += 60
	i := slices.IndexFunc(s.state.Commands, func(command restoreCommand) bool { return s.name != "" && command.Name == s.name })
	if i >= 0 && len(s.script) > 0 {
		record := s.script[0]
		if len(s.script) > 1 {
			s.script = s.script[1:]
		}
		record.ID, record.Name, record.Backup = s.state.Commands[i].ID, s.name, s.state.Commands[i].Backup
		if record.Status == "starting" {
			// PBM has not read the backup yet.
			record.Backup = ""
		}
		if record.HeartbeatAt == nil {
			record.HeartbeatAt = new(s.state.ClusterTime)
		}
		s.state.Commands[i].HasRecord = true
		s.state.Records = slices.DeleteFunc(s.state.Records, func(other restoreRecord) bool { return other.Name == s.name })
		s.state.Records = append(s.state.Records, record)
	}
	s.state.ReadAt = s.clock()
	state := s.state
	state.Commands, state.Records, state.Locks = slices.Clone(state.Commands), slices.Clone(state.Records), slices.Clone(state.Locks)
	return &state
}

// resync does what PBM's resync does to the restores: their records go and their commands stay.
func (s *restoreSim) resync() {
	s.state.Records = []restoreRecord{}
	for i := range s.state.Commands {
		s.state.Commands[i].HasRecord = false
	}
}

// count returns how many different steps of a kind reached a host, by action when one is given.
func (s *restoreSim) count(kind string, action ...string) int {
	n := 0
	for _, req := range s.requests {
		if req.StepKind == kind && (len(action) == 0 || req.Params.Action == action[0]) {
			n++
		}
	}
	return n
}

// restoreRunTest is a restore that a test drives through the runner.
type restoreRunTest struct {
	backupRun

	sim     *restoreSim
	scanner *restoreScanner
	runner  *Runner
	svc     *Service
	updater *fakeStateUpdater
	// agentID is a monitoring agent of the first member that logs in to MongoDB.
	agentID string
	// resumeSchedules is what the person who confirms the restore chooses for the scheduled backups.
	resumeSchedules *bool
}

// testBackupSettings are the settings of backups.
func testBackupSettings(t *testing.T) *models.OmSettingsRegistry {
	t.Helper()
	registry := models.NewOmSettingsRegistry()
	require.NoError(t, registerBackupSettings(registry, true))
	return registry
}

// restoreScanner answers the reads of the backup state that a restore asks for, and notes whether writes were blocked then.
type restoreScanner struct {
	backupStateScanner

	t       *testing.T
	r       *restoreRunTest
	readers []string
	blocked []bool
	status  string
	// away is how many requests fail first.
	away int
}

func (s *restoreScanner) startPbmScan(_ context.Context, clusterID, key, reader string) (*scanRun, error) {
	assert.Equal(s.t, s.r.clusterID, clusterID)
	s.readers, s.blocked = append(s.readers, reader), append(s.blocked, s.r.blocked(s.t))
	if len(s.readers) <= s.away {
		return nil, errConnectionReset
	}
	return &scanRun{RunID: key, Status: scanRunRunning, StartedAt: time.Now()}, nil
}

func (s *restoreScanner) getScanRun(_ context.Context, runID string) (*scanRun, error) {
	return &scanRun{RunID: runID, Status: cmp.Or(s.status, scanRunSuccess)}, nil
}

// newRestoreRun is a restore at its beginning, on hosts where it goes well.
func newRestoreRun(t *testing.T) *restoreRunTest {
	t.Helper()
	run := newRestoreCheckOn(t, parallelTestDB(t))
	run.applyTestStorage(t)
	run.recordTestManifest(t, nil)
	r := &restoreRunTest{backupRun: run, updater: &fakeStateUpdater{}, sim: &restoreSim{
		state: restoreState{
			Member: "node-a:27018", ReplicaSet: "rs0", ClusterTime: 1796900000, Commands: []restoreCommand{}, Records: []restoreRecord{},
			Locks: []restoreLock{}, Members: testInventory(t).Members, Clients: []inventoryClient{},
		},
		mode: writeBlockModeOff, canSwitch: true, inventory: testInventory(t),
		script: []restoreRecord{{Status: "starting"}, {Status: "running", DataDropped: true}, {Status: pbmRestoreDone, DataDropped: true}},
		answer: map[string]func(extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation{},
		lost:   map[string]bool{}, away: map[string]bool{}, keys: map[string]extensionsPbmHostStepRequest{},
		outcomes: map[string]*extensionsPbmHostStepObservation{}, agentsSince: time.Now().Unix() - 3600,
	}}
	t.Cleanup(func() { assert.Equal(t, r.sim.wantConflicts, r.sim.conflicts, "requests under the key of another") })
	pmmAgent, err := models.CreatePMMAgent(run.db.Querier, run.nodeIDs[0], nil)
	require.NoError(t, err)
	agent, err := models.CreateAgent(run.db.Querier, models.MongoDBExporterType, &models.CreateAgentParams{
		PMMAgentID: pmmAgent.AgentID, ServiceID: pbmParamsOf(run.op).Members[0].ServiceID, Username: "pmm_monitor", Password: "monitor-secret",
	})
	require.NoError(t, err)
	r.agentID = agent.AgentID
	r.scanner = &restoreScanner{t: t, r: r}
	r.executor.backup, r.executor.stateUpdater, r.executor.scans = r.sim, r.updater, r.scanner
	registry := NewOperationRegistry()
	for _, kind := range []OperationKind{RestoreRunKind(testBackupSettings(t)), AllowWritesKind()} {
		require.NoError(t, registry.Register(kind))
	}
	r.runner = NewRunner(r.db, r.executor.l, registry, fakeCheckProvider{}, pbmExecutorOf{r.executor}, &fakeScanRequester{}, nil)
	r.svc = &Service{db: r.db, operationRegistry: registry, settingsRegistry: testBackupSettings(t), l: r.executor.l}
	r.plan(t, r.op)
	return r
}

// monitor adds a monitoring agent that logs in to the first member as a user.
func (r *restoreRunTest) monitor(t *testing.T, username string) string {
	t.Helper()
	return r.monitorWith(t, username, "monitor-secret")
}

// monitorWith adds a monitoring agent that logs in to the first member as a user with a password.
func (r *restoreRunTest) monitorWith(t *testing.T, username, password string) string {
	t.Helper()
	first, err := models.FindAgentByID(r.db.Querier, r.agentID)
	require.NoError(t, err)
	agent, err := models.CreateAgent(r.db.Querier, models.QANMongoDBProfilerAgentType, &models.CreateAgentParams{
		PMMAgentID: *first.PMMAgentID, ServiceID: *first.ServiceID, Username: username, Password: password,
	})
	require.NoError(t, err)
	return agent.AgentID
}

// plan turns an operation into a restore of the test's backup that waits for its checks.
func (r *restoreRunTest) plan(t *testing.T, op *models.OmOperation) {
	t.Helper()
	params := pbmParamsOf(op)
	params.Restore = &restoreRunParams{CheckID: uuid.NewString(), Databases: r.sim.inventory.Databases}
	op.Params = encodeJSON(params)
	_, err := r.db.Exec("UPDATE om_operations SET kind = $1, status = 'checking', started_at = NULL, params = $2 WHERE id = $3",
		restoreRunKind, op.Params, op.ID)
	require.NoError(t, err)
	require.NoError(t, r.db.Insert(&models.OmRestore{
		OperationID: op.ID, ClusterID: r.clusterID, BackupID: params.Check.BackupID, BackupName: params.Check.Name, State: models.OmRestorePlanned,
	}))
	r.op, r.reader.check = op, restoreRunProfile
}

// another plans one more restore of the same backup, after the first ended.
func (r *restoreRunTest) another(t *testing.T) {
	t.Helper()
	op := *r.op
	op.ID, op.Version, op.Status, op.CreatedAt = uuid.NewString(), 1, models.OmOperationChecking, models.Now()
	require.NoError(t, r.db.Insert(&op))
	require.NoError(t, r.db.Insert(&models.OmRestoreCheck{OperationID: op.ID, BackupID: pbmParamsOf(&op).Check.BackupID, ClusterID: r.clusterID}))
	r.plan(t, &op)
}

// drive ticks the operation until it has the status, and confirms it on the way.
func (r *restoreRunTest) drive(t *testing.T, want models.OmOperationStatus) *omv1.Operation {
	t.Helper()
	for range 150 {
		r.runner.Tick(t.Context())
		op := r.operation(t)
		if op.Status == string(want) {
			return op
		}
		switch models.OmOperationStatus(op.Status) {
		case models.OmOperationAwaitingConfirmation:
			_, err := r.svc.ConfirmOperation(t.Context(), &omv1.ConfirmOperationRequest{
				OperationId: op.Id, Version: op.Version, ConfirmPhrase: r.phrase(t), ResumeBackupSchedules: r.resumeSchedules,
			})
			require.NoError(t, err)
		case models.OmOperationFailed, models.OmOperationSucceeded:
			require.Fail(t, "the restore ended as "+op.Status, "%s: %s", op.GetFailureReason(), op.GetErrorDetail())
		default:
		}
		r.passes(t, 0)
	}
	require.Fail(t, "the restore did not become "+string(want), "%s", encodeJSON(r.progress(t)))
	return nil
}

// driveTo ticks the operation until its step has the phase.
func (r *restoreRunTest) driveTo(t *testing.T, step, phase string) {
	t.Helper()
	for range 100 {
		var current string
		err := r.db.QueryRow("SELECT step FROM om_operation_steps WHERE operation_id = $1 AND status NOT IN ('succeeded', 'failed')", r.op.ID).Scan(&current)
		if err == nil && current == step && r.progress(t).Phase == phase {
			return
		}
		r.runner.Tick(t.Context())
		op := r.operation(t)
		if op.Status == string(models.OmOperationAwaitingConfirmation) {
			_, err = r.svc.ConfirmOperation(t.Context(), &omv1.ConfirmOperationRequest{
				OperationId: op.Id, Version: op.Version, ConfirmPhrase: r.phrase(t), ResumeBackupSchedules: r.resumeSchedules,
			})
			require.NoError(t, err)
		}
		r.passes(t, 0)
	}
	require.Fail(t, "the restore did not reach "+step+" "+phase, "%s", encodeJSON(r.progress(t)))
}

func (r *restoreRunTest) operation(t *testing.T) *omv1.Operation {
	t.Helper()
	resp, err := r.svc.GetOperation(t.Context(), &omv1.GetOperationRequest{OperationId: r.op.ID})
	require.NoError(t, err)
	return resp.Operation
}

func (r *restoreRunTest) phrase(t *testing.T) *string {
	t.Helper()
	op, _, err := getOperation(r.db.Querier, r.op.ID)
	require.NoError(t, err)
	return op.ConfirmPhrase
}

func (r *restoreRunTest) restore(t *testing.T) *models.OmRestore {
	t.Helper()
	restore, err := findRestore(r.db.Querier, r.op.ID)
	require.NoError(t, err)
	return restore
}

func (r *restoreRunTest) progress(t *testing.T) *restoreProgress {
	t.Helper()
	progress, err := restoreProgressOf(r.restore(t))
	require.NoError(t, err)
	return progress
}

// passes lets time pass for the restore: its reads are due and its waits are that much older.
func (r *restoreRunTest) passes(t *testing.T, d time.Duration) {
	t.Helper()
	restore, progress := r.restore(t), r.progress(t)
	progress.Ref.ReadAt = nil
	due := time.Now().UTC().Add(-backupReadSoon)
	if progress.Ref.LastRefusal != nil && progress.Ref.LastRefusal.After(due) {
		progress.Ref.LastRefusal = &due
	}
	for _, at := range []**time.Time{&progress.PhaseSince, &progress.SentAt, &progress.ReadyAt, &progress.StatusSince} {
		if *at != nil {
			*at = new((*at).Add(-d))
		}
	}
	restore.Progress = encodeJSON(progress)
	require.NoError(t, r.db.Update(restore))
}

// change changes what the steps of the restore kept.
func (r *restoreRunTest) change(t *testing.T, change func(progress *restoreProgress)) {
	t.Helper()
	restore, progress := r.restore(t), r.progress(t)
	change(progress)
	restore.Progress = encodeJSON(progress)
	require.NoError(t, r.db.Update(restore))
}

// reaches lets time pass until the restore is in the phase.
func (r *restoreRunTest) reaches(t *testing.T, phase string) {
	t.Helper()
	for range 60 {
		if r.progress(t).Phase == phase {
			return
		}
		r.passes(t, 3*time.Minute)
		r.runner.Tick(t.Context())
	}
	require.Fail(t, "the restore did not reach the phase", phase)
}

// createsLate has an application create the database "late"; answers given before do not have it.
func (r *restoreRunTest) createsLate() {
	inventory := *r.sim.inventory
	inventory.Databases = append(slices.Clone(inventory.Databases), inventoryDatabase{Name: "late"})
	inventory.DatabaseCount++
	r.sim.inventory = &inventory
}

// databasesAge makes the last list of the databases that much older.
func (r *restoreRunTest) databasesAge(t *testing.T, d time.Duration) {
	t.Helper()
	restore, progress := r.restore(t), r.progress(t)
	progress.DatabasesAt = new(progress.DatabasesAt.Add(-d))
	restore.Progress = encodeJSON(progress)
	require.NoError(t, r.db.Update(restore))
}

// reportedDatabases returns the databases the restore's own report names.
func (r *restoreRunTest) reportedDatabases(t *testing.T) []string {
	t.Helper()
	report, err := r.svc.GetRestoreCheck(t.Context(), &omv1.GetRestoreCheckRequest{OperationId: r.op.ID})
	require.NoError(t, err)
	names := make([]string, 0, len(report.Comparison.DatabasesDropped))
	for _, database := range report.Comparison.DatabasesDropped {
		names = append(names, database.Name)
	}
	return names
}

// failsLate ticks the operation until it failed, with minutes between the ticks.
func (r *restoreRunTest) failsLate(t *testing.T) *omv1.Operation {
	t.Helper()
	for range 60 {
		op := r.operation(t)
		if op.Status == string(models.OmOperationFailed) {
			return op
		}
		r.passes(t, 6*time.Minute)
		r.runner.Tick(t.Context())
	}
	require.Fail(t, "the restore did not fail", "%s", encodeJSON(r.progress(t)))
	return nil
}

func (r *restoreRunTest) resume(t *testing.T) error {
	t.Helper()
	_, err := r.svc.ResumeOperation(t.Context(), &omv1.ResumeOperationRequest{OperationId: r.op.ID, Version: r.operation(t).Version})
	return err
}

// abandonAsShown abandons the restore without a wish for the write block and checks that GetRestore had said what happens.
func (r *restoreRunTest) abandonAsShown(t *testing.T, reason string) *omv1.AbandonOperationResponse {
	t.Helper()
	shown, err := r.svc.GetRestore(t.Context(), &omv1.GetRestoreRequest{OperationId: r.op.ID})
	require.NoError(t, err)
	assert.Equal(t, reason, shown.WriteBlockStaysReason)
	resp, err := r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
		OperationId: r.op.ID, Version: r.operation(t).Version, ConfirmPhrase: r.phrase(t),
	})
	require.NoError(t, err)
	assert.Equal(t, shown.AbandonAllowsWrites, resp.AllowWritesOperationId != "")
	assert.Equal(t, shown.WriteBlockStaysReason != "", resp.WriteBlockKept)
	after, err := r.svc.GetRestore(t.Context(), &omv1.GetRestoreRequest{OperationId: r.op.ID})
	require.NoError(t, err)
	assert.False(t, after.AbandonAllowsWrites)
	assert.Empty(t, after.WriteBlockStaysReason)
	return resp
}

// allowWrites has a person lift the write block and runs the lift to its end.
func (r *restoreRunTest) allowWrites(t *testing.T) *omv1.AllowWritesResponse {
	t.Helper()
	resp, err := r.svc.AllowWrites(callerContext(t), &omv1.AllowWritesRequest{ClusterId: r.clusterID})
	require.NoError(t, err)
	r.runner.Tick(t.Context())
	lift, _, err := getOperation(r.db.Querier, resp.OperationId)
	require.NoError(t, err)
	_, err = r.svc.ConfirmOperation(t.Context(), &omv1.ConfirmOperationRequest{
		OperationId: lift.ID, Version: lift.Version, ConfirmPhrase: lift.ConfirmPhrase,
	})
	require.NoError(t, err)
	for range 10 {
		r.runner.Tick(t.Context())
	}
	lift, _, err = getOperation(r.db.Querier, lift.ID)
	require.NoError(t, err)
	require.Equal(t, models.OmOperationSucceeded, lift.Status)
	return resp
}

func (r *restoreRunTest) agentIsOff(t *testing.T) bool {
	t.Helper()
	agent, err := models.FindAgentByID(r.db.Querier, r.agentID)
	require.NoError(t, err)
	return agent.Disabled
}

func (r *restoreRunTest) blocked(t *testing.T) bool {
	t.Helper()
	block, err := findWriteBlock(r.db.Querier, r.clusterID)
	require.NoError(t, err)
	return block != nil
}

func warningCodes(findings []restoreFinding) []string {
	codes := make([]string, 0, len(findings))
	for _, finding := range findings {
		codes = append(codes, finding.Code)
	}
	return codes
}

func noticeCodes(resp *omv1.GetRestoreResponse) []string {
	codes := make([]string, 0, len(resp.Notices))
	for _, notice := range resp.Notices {
		codes = append(codes, notice.Code)
	}
	return codes
}

func TestRestoreRunGoesWell(t *testing.T) {
	t.Parallel()
	for name, lose := range map[string]bool{"in one go": false, "although PMM stops after every send": true} {
		t.Run("restores once and lets everyone in again "+name, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.sim.lose = lose
			r.driveTo(t, restoreObserveStep, phaseWatch)
			assert.True(t, r.blocked(t))
			assert.Equal(t, 2, r.sim.mode)
			assert.True(t, r.agentIsOff(t))

			done := r.drive(t, models.OmOperationSucceeded)
			assert.Nil(t, done.FailureReason)
			assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart), "the restore is sent once")
			assert.Equal(t, 1, r.sim.count(pbmHostStepWriteBlock, writeBlockOn))
			assert.Equal(t, writeBlockModeOff, r.sim.mode)
			assert.False(t, r.blocked(t))
			assert.False(t, r.agentIsOff(t))
			assert.NotEmpty(t, r.updater.requested)
			assert.Equal(t, 0, heldLocks(t, r.db, r.op.ID))
			assert.False(t, attentionUp(t, r.db, r.clusterID, AttentionRestoreIncomplete))
			restore := r.restore(t)
			assert.Equal(t, models.OmRestoreDone, restore.State)
			assert.True(t, restore.DataDropped)
			assert.Nil(t, restore.AgentsOff)
			assert.Equal(t, []string{restoreWarningAccounts}, warningCodes(r.progress(t).Warnings))
			assert.Equal(t, []bool{false}, r.scanner.blocked, "the backup state is read once, after writes are allowed again")

			var users []string
			for _, req := range r.sim.requests {
				if req.StepKind == pbmHostStepUsersUpsert {
					users = append(users, req.Params.Username+" "+req.Params.RolesMode)
					assert.Equal(t, "exec-0", req.Target)
				}
			}
			assert.Equal(t, []string{automationUsername + " replace", "pmm_monitor add"}, users)
			var stored string
			require.NoError(t, r.db.QueryRow("SELECT string_agg(coalesce(s.result::text, ''), '') || (SELECT string_agg(progress::text, '') FROM om_restores) "+
				"FROM om_operation_steps s WHERE operation_id = $1", r.op.ID).Scan(&stored))
			assert.NotContains(t, stored, "monitor-secret")

			resp, err := r.svc.GetRestore(t.Context(), &omv1.GetRestoreRequest{OperationId: r.op.ID})
			require.NoError(t, err)
			assert.Equal(t, omv1.RestoreState_RESTORE_STATE_DONE, resp.State)
			assert.Equal(t, omv1.RestoreComparisonResult_RESTORE_COMPARISON_RESULT_MATCHES_COMPARED, resp.Comparison.Result)
			assert.Equal(t, []string{"stop_applications", "users_go_back"}, noticeCodes(resp))
			assert.Len(t, resp.Databases, 2)
			assert.False(t, resp.MayBeWriting)
		})
	}
}

// stopsAfterSave makes PMM stop once after each new place a restore saved, before the runner stores the step's result.
type stopsAfterSave struct {
	pbmExecutorOf

	stopped map[string]bool
}

func (s stopsAfterSave) Executor(op *models.OmOperation, _ OperationKind) (StepExecutor, error) {
	executor := *s.executor
	executor.op = op
	return stoppingExecutor{pbmStepExecutor: &executor, stopped: s.stopped}, nil
}

type stoppingExecutor struct {
	*pbmStepExecutor

	stopped map[string]bool
}

func (s stoppingExecutor) Run(ctx context.Context, plan StepPlan, idempotencyKey string) (StepResultKind, []byte, error) {
	kind, result, err := s.pbmStepExecutor.Run(ctx, plan, idempotencyKey)
	if err != nil {
		return kind, result, err
	}
	restore, err := findRestore(s.db.Querier, s.op.ID)
	if err != nil {
		return "", nil, err
	}
	progress, err := restoreProgressOf(restore)
	if err != nil {
		return "", nil, err
	}
	place := fmt.Sprintf("%s %s %d %s", plan.Step, progress.Phase, progress.Member, progress.Ref.SubmissionID)
	if progress.Attempt == idempotencyKey && !s.stopped[place] {
		s.stopped[place] = true
		return "", nil, errors.New("PMM stopped")
	}
	return kind, result, nil
}

func TestRestoreRunWithoutANewReading(t *testing.T) {
	t.Parallel()
	for name, scanner := range map[string]restoreScanner{
		"as the scan failed": {status: scanRunFailed},
		"as the scan failed after PMM Extensions was away": {away: 2, status: scanRunFailed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.scanner.away, r.scanner.status = scanner.away, scanner.status
			r.drive(t, models.OmOperationSucceeded)
			assert.Len(t, r.scanner.readers, scanner.away+1)
			assert.Equal(t, models.OmRestoreDone, r.restore(t).State)
			assert.False(t, attentionUp(t, r.db, r.clusterID, AttentionRestoreIncomplete))
		})
	}
}

func TestRestoreRunStops(t *testing.T) {
	t.Parallel()
	// stops is a restore during which PMM stops after every save.
	stops := func(t *testing.T) *restoreRunTest {
		t.Helper()
		r := newRestoreRun(t)
		r.runner.executors = stopsAfterSave{pbmExecutorOf: pbmExecutorOf{r.executor}, stopped: map[string]bool{}}
		return r
	}
	targets := func(r *restoreRunTest, kind, action string) []string {
		var targets []string
		for _, req := range r.sim.requests {
			if req.StepKind == kind && req.Params.Action == action {
				targets = append(targets, req.Target+req.Params.Username)
			}
		}
		return targets
	}
	both := []string{"exec-0", "exec-1"}

	t.Run("each step reaches each member once when it goes well", func(t *testing.T) {
		t.Parallel()
		r := stops(t)
		r.sim.send("2026-12-01T00:00:00Z")
		r.sim.name, r.sim.agentsSince = "", time.Now().Unix()+3600
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, both, targets(r, pbmHostStepAgentRestart, agentActionRead))
		assert.Equal(t, []string{"exec-0"}, targets(r, pbmHostStepRestoreStart, ""))
		assert.Equal(t, []string{"exec-0" + automationUsername, "exec-0pmm_monitor"}, targets(r, pbmHostStepUsersUpsert, ""))
		assert.Equal(t, 1, r.sim.count(pbmHostStepWriteBlock, writeBlockOn))
		assert.False(t, r.blocked(t))
	})

	t.Run("every agent is restarted before a dead one counts as lost", func(t *testing.T) {
		t.Parallel()
		r := stops(t)
		r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}, {Status: "running", DataDropped: true, HeartbeatAt: new(int64(1))}}
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "restore_lost", failed.GetFailureReason())
		assert.Equal(t, both, targets(r, pbmHostStepAgentRestart, agentActionRestart))
		assert.Equal(t, 2, r.sim.count(pbmHostStepUsersUpsert))
	})

	t.Run("every agent is restarted before one that was withdrawn counts as not started", func(t *testing.T) {
		t.Parallel()
		r := stops(t)
		r.sim.script = nil
		r.driveTo(t, restoreStartStep, phaseConfirm)
		failed := r.failsLate(t)
		assert.Equal(t, "restore_not_started", failed.GetFailureReason())
		assert.Equal(t, both, targets(r, pbmHostStepAgentRestart, agentActionRestart))
		assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreWithdraw))
	})

	t.Run("a PMM that no longer leads stores nothing", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.driveTo(t, restoreObserveStep, phaseWatch)
		r.runner.Tick(t.Context())
		r.passes(t, 0)
		before := r.restore(t).Progress
		r.sim.answer[pbmHostStepRestoreState] = func(extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			_, err := r.db.Exec("UPDATE om_leader_lease SET epoch = epoch + 1, holder = 'another'")
			assert.NoError(t, err)
			return nil
		}
		r.runner.Tick(t.Context())
		assert.JSONEq(t, string(before), string(r.restore(t).Progress))
		delete(r.sim.answer, pbmHostStepRestoreState)
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
	})
}

func TestRestoreRunBeforeTheSend(t *testing.T) {
	t.Parallel()
	t.Run("a database nobody agreed to drop ends it before anything changes", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		params := pbmParamsOf(r.op)
		params.Restore.Databases = params.Restore.Databases[:1]
		_, err := r.db.Exec("UPDATE om_operations SET params = $1 WHERE id = $2", encodeJSON(params), r.op.ID)
		require.NoError(t, err)
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "databases_changed", failed.GetFailureReason())
		assert.Zero(t, r.sim.count(pbmHostStepWriteBlock))
		assert.Equal(t, models.OmRestorePlanned, r.restore(t).State)
	})

	for name, tc := range map[string]struct {
		cannotBlock bool
		// late is when an application creates a database: in the phase of the step before PMM reads the databases again.
		step, phase string
	}{
		"before PMM blocks writes":      {step: restoreGuardOnStep, phase: phaseSwitch},
		"where PMM cannot block writes": {cannotBlock: true, step: restoreStartStep, phase: phaseDatabases},
	} {
		t.Run("a database made after the check ends it, "+name, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.sim.canSwitch = !tc.cannotBlock
			r.driveTo(t, tc.step, tc.phase)
			r.createsLate()
			failed := r.drive(t, models.OmOperationFailed)
			assert.Equal(t, "databases_changed", failed.GetFailureReason())
			assert.Equal(t, "the cluster has a database that was not there when the restore was checked, so the restore was not started; "+
				"nothing was restored. Restore again: the new check shows it", failed.GetErrorDetail())
			assert.Zero(t, r.sim.count(pbmHostStepRestoreStart))
			assert.Equal(t, models.OmRestorePlanned, r.restore(t).State)
			assert.Contains(t, r.reportedDatabases(t), "late")
			require.Error(t, r.resume(t))

			(&ScanScheduler{db: r.db, l: logrus.WithField("test", t.Name())}).reconcileRestores(t.Context())
			for range 10 {
				r.runner.Tick(t.Context())
			}
			assert.Equal(t, writeBlockModeOff, r.sim.mode)
			assert.False(t, r.blocked(t))
		})
	}

	for name, cut := range map[string]func(*clusterInventory){
		"the list is cut":                   func(i *clusterInventory) { i.DatabasesTruncated = true },
		"the count is larger than the list": func(i *clusterInventory) { i.DatabaseCount++ },
		"the cut list has a new database too": func(i *clusterInventory) {
			i.Databases, i.DatabasesTruncated = append(slices.Clone(i.Databases), inventoryDatabase{Name: "late"}), true
		},
	} {
		// cutsList makes the cluster answer with a list of databases that is not complete.
		cutsList := func(r *restoreRunTest) {
			inventory := *r.sim.inventory
			cut(&inventory)
			r.sim.inventory = &inventory
		}
		t.Run("databases PMM cannot read end it before anything changes, "+name, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			cutsList(r)
			failed := r.drive(t, models.OmOperationFailed)
			assert.Equal(t, "restore_not_ready", failed.GetFailureReason())
			assert.Equal(t, "the cluster or the backup is not ready for a restore (cluster_databases_cut), so nothing was changed; the restore's "+
				"check says more. Restore again once that is solved", failed.GetErrorDetail())
			assert.Zero(t, r.sim.count(pbmHostStepWriteBlock))
		})
		t.Run("databases PMM cannot read right before the send end it, "+name, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.driveTo(t, restoreStartStep, phaseDatabases)
			cutsList(r)
			failed := r.drive(t, models.OmOperationFailed)
			assert.Equal(t, "cluster_databases_cut", failed.GetFailureReason())
			assert.Equal(t, "this cluster has more databases than PMM can read, so PMM cannot say which ones the restore would delete; "+
				"nothing was restored. Restore again once it has fewer, or abandon this restore", failed.GetErrorDetail())
			assert.Zero(t, r.sim.count(pbmHostStepRestoreStart))
			assert.Equal(t, models.OmRestorePlanned, r.restore(t).State)
			report, err := r.svc.GetRestoreCheck(t.Context(), &omv1.GetRestoreCheckRequest{OperationId: r.op.ID})
			require.NoError(t, err)
			assert.False(t, report.Restorable)
		})
	}

	t.Run("a database made while PMM was away ends it", func(t *testing.T) {
		t.Parallel()
		for name, phase := range map[string]string{"before the clock is read": phaseClock, "before the send": phaseSend} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				r := newRestoreRun(t)
				r.driveTo(t, restoreStartStep, phase)
				r.createsLate()
				r.databasesAge(t, 15*time.Minute)
				failed := r.drive(t, models.OmOperationFailed)
				assert.Equal(t, "databases_changed", failed.GetFailureReason())
				assert.Zero(t, r.sim.count(pbmHostStepRestoreStart))
				assert.Contains(t, r.reportedDatabases(t), "late")
			})
		}
	})

	t.Run("a backup that is in doubt right before the send ends it", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.driveTo(t, restoreStartStep, phaseSend)
		_, err := r.svc.db.Exec("UPDATE om_backups SET warnings = '[\"delete_sent\"]'")
		require.NoError(t, err)
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "backup_doubtful", failed.GetFailureReason())
		assert.Equal(t, "PMM no longer knows whether all files of the backup are there; the list of backups says why. Nothing was restored. "+
			"Abandon this restore and choose another backup", failed.GetErrorDetail())
		assert.Zero(t, r.sim.count(pbmHostStepRestoreStart))
		assert.Equal(t, models.OmRestorePlanned, r.restore(t).State)
	})

	t.Run("a list of the databases that is hours old starts nothing", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.driveTo(t, restoreStartStep, phaseDatabases)
		r.runner.Tick(t.Context())
		require.NotEmpty(t, r.progress(t).Ref.SubmissionID)
		r.createsLate()
		r.ages(t, 5*time.Hour)
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, restoreReasonTooSlow, failed.GetFailureReason())
		assert.Zero(t, r.sim.count(pbmHostStepRestoreStart))
	})

	t.Run("a new try of the start reads the databases again", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepRestoreStart] = func(extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			r.createsLate()
			return simEnds(hostStepObserveFailed, restoreReasonTooLate, nil)
		}
		assert.Equal(t, "databases_changed", r.drive(t, models.OmOperationFailed).GetFailureReason())
		assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
	})

	for reason, text := range map[string]string{
		restoreReasonInventoryUnreadable: "PMM could not read which databases the cluster has",
		restoreReasonInventoryTimedOut:   "reading which databases the cluster has took too long",
	} {
		t.Run("starts nothing without the databases: "+reason, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.driveTo(t, restoreStartStep, phaseDatabases)
			r.sim.answer[pbmHostStepInventory] = simFails(reason)
			failed := r.drive(t, models.OmOperationFailed)
			assert.Equal(t, reason, failed.GetFailureReason())
			assert.Equal(t, text+", so the restore was not started; nothing was restored. Restore again once that is solved", failed.GetErrorDetail())
			assert.Zero(t, r.sim.count(pbmHostStepRestoreStart))
		})
	}

	t.Run("goes on without a block where MongoDB cannot block writes", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.canSwitch = false
		r.drive(t, models.OmOperationSucceeded)
		assert.Zero(t, r.sim.count(pbmHostStepWriteBlock, writeBlockOn))
		assert.Contains(t, warningCodes(r.progress(t).Warnings), writeBlockReasonUnavailable)
	})

	t.Run("knows its block though its row is gone", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepWriteBlock] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			if req.Params.Action == writeBlockOn {
				_, err := r.db.Exec("DELETE FROM om_write_blocks")
				assert.NoError(t, err)
			}
			return nil
		}
		r.driveTo(t, restoreStartStep, phaseRead)
		block, err := findWriteBlock(r.db.Querier, r.clusterID)
		require.NoError(t, err)
		require.NotNil(t, block)
		assert.Equal(t, r.op.ID, block.OperationID)
		assert.NotNil(t, block.OnSince)
		assert.WithinDuration(t, time.Now(), block.IntendedAt, time.Minute)
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, writeBlockModeOff, r.sim.mode)
	})

	t.Run("PMM's own lift keeps the record of a block that a late switch can still turn on", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepWriteBlock] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			if req.Params.Action == writeBlockOn {
				return simEnds(hostStepObserveFailed, writeBlockReasonFailed, nil)
			}
			return nil
		}
		r.drive(t, models.OmOperationFailed)
		scheduler := &ScanScheduler{db: r.db, l: logrus.WithField("test", t.Name())}
		lifts := func() int {
			scheduler.reconcileRestores(t.Context())
			for range 10 {
				r.runner.Tick(t.Context())
			}
			return r.sim.count(pbmHostStepWriteBlock, writeBlockOff)
		}
		assert.Equal(t, 1, lifts())
		block, err := findWriteBlock(r.db.Querier, r.clusterID)
		require.NoError(t, err)
		require.NotNil(t, block)
		assert.Nil(t, block.OnSince)

		_, err = r.db.Exec("UPDATE om_operations SET finished_at = finished_at - interval '6 minutes' WHERE kind = $1", allowWritesKind)
		require.NoError(t, err)
		_, err = r.db.Exec("UPDATE om_write_blocks SET intended_at = intended_at - interval '10 minutes'")
		require.NoError(t, err)
		assert.Equal(t, 1, lifts(), "one is enough until a scan finds the block on")
		_, err = r.db.Exec("UPDATE om_write_blocks SET on_since = now()")
		require.NoError(t, err)
		assert.Equal(t, 2, lifts())
		assert.True(t, r.blocked(t), "another switch of the restore can still arrive")
		_, err = r.db.Exec("UPDATE om_operations SET finished_at = finished_at - interval '6 minutes' WHERE kind = $1", allowWritesKind)
		require.NoError(t, err)
		_, err = r.db.Exec("UPDATE om_write_blocks SET intended_at = intended_at - interval '10 minutes'")
		require.NoError(t, err)
		assert.Equal(t, 2, lifts())
	})

	t.Run("leaves a block that is not PMM's alone", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.mode = 2
		r.drive(t, models.OmOperationSucceeded)
		assert.Zero(t, r.sim.count(pbmHostStepWriteBlock, writeBlockOn))
		assert.Zero(t, r.sim.count(pbmHostStepWriteBlock, writeBlockOff))
		assert.Equal(t, 2, r.sim.mode)
		assert.Contains(t, warningCodes(r.progress(t).Warnings), "write_block_not_ours")
	})

	warningOf := func(r *restoreRunTest, code string) string {
		for _, warning := range r.progress(t).Warnings {
			if warning.Code == code {
				return warning.Text
			}
		}
		return ""
	}

	for name, tc := range map[string]struct {
		enforced string
		code     string
		text     string
	}{
		"blocks writes where authentication is not enforced, and says whom that does not hold back": {
			enforced: "false", code: "write_block_partial",
			text: "the cluster does not enforce authentication, so PMM blocked the writes of clients that did not log in, but a client that " +
				"logged in may still have written; what it wrote during the restore can be in the cluster",
		},
		"blocks writes where it could not read whether authentication is enforced, and says so": {
			enforced: "null", code: "write_block_unknown",
			text: "PMM blocked the writes of applications, but could not find out whether that held every client back; on a cluster that does not " +
				"enforce authentication, what a client that logged in wrote during the restore can be in it",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.sim.answer[pbmHostStepWriteBlock] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
				// Only the switch's own answer counts, as the primary can be another one by then.
				if req.Params.Action == writeBlockOn {
					r.sim.mode = 2
					return simEnds(hostStepObserveOk, "", writesAreWithAuth(1, 2, true, tc.enforced))
				}
				return nil
			}
			r.drive(t, models.OmOperationSucceeded)
			assert.Equal(t, 1, r.sim.count(pbmHostStepWriteBlock, writeBlockOn))
			assert.Equal(t, 1, r.sim.count(pbmHostStepWriteBlock, writeBlockOff))
			assert.Equal(t, tc.text, warningOf(r, tc.code))
		})
	}

	t.Run("says of a block that was on already whom that may let through", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.mode = 2
		blockWrites(t, r.db, r.clusterID, r.op.ID, models.Now())
		r.sim.answer[pbmHostStepWriteBlock] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			if req.Params.Action == writeBlockRead {
				return simEnds(hostStepObserveOk, "", writesAreWithAuth(2, 2, true, "false"))
			}
			return nil
		}
		r.drive(t, models.OmOperationSucceeded)
		assert.Zero(t, r.sim.count(pbmHostStepWriteBlock, writeBlockOn))
		assert.NotEmpty(t, warningOf(r, "write_block_partial"))
	})

	t.Run("says only that PMM cannot block writes when it may not, whatever the authentication", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepWriteBlock] = func(extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			return simEnds(hostStepObserveOk, "", writesAreWithAuth(1, 1, false, "false"))
		}
		r.drive(t, models.OmOperationSucceeded)
		assert.NotEmpty(t, warningOf(r, "write_block_unavailable"))
		assert.Empty(t, warningOf(r, "write_block_partial"))
	})

	t.Run("a refused start changes nothing, and PMM lets everyone in again by itself", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepRestoreStart] = simFails(pbmReasonPbmBusy)
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "pbm_busy", failed.GetFailureReason())
		assert.Equal(t, "PBM is running another operation on the cluster, so the restore was not started; nothing was restored. Restore again once that "+
			"is solved", failed.GetErrorDetail())
		assert.Equal(t, models.OmRestorePlanned, r.restore(t).State)
		assert.True(t, r.blocked(t))

		scheduler := &ScanScheduler{db: r.db, l: logrus.WithField("test", t.Name()), stateUpdater: r.updater}
		scheduler.reconcileRestores(t.Context())
		assert.False(t, r.agentIsOff(t))
		lift, err := openAllowWrites(r.db.Querier, r.clusterID)
		require.NoError(t, err)
		require.NotEmpty(t, lift)
		assertStatus(t, r.resume(t), codes.FailedPrecondition, "cluster "+r.clusterID+" is busy with cluster.allow_writes operation "+lift)
		scheduler.reconcileRestores(t.Context())
		for range 10 {
			r.runner.Tick(t.Context())
		}
		assert.False(t, r.blocked(t))
		assert.Equal(t, writeBlockModeOff, r.sim.mode)

		delete(r.sim.answer, pbmHostStepRestoreStart)
		sent := len(r.sim.requests)
		assertStatus(t, r.resume(t), codes.FailedPrecondition, "restore "+r.op.ID+" never started and cannot be resumed; restore again, or abandon it")
		for range 10 {
			r.runner.Tick(t.Context())
		}
		assert.Equal(t, string(models.OmOperationFailed), r.operation(t).Status)
		assert.Len(t, r.sim.requests, sent, "applications write again, so nothing reaches the cluster")
		r.another(t)
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, 2, r.sim.count(pbmHostStepRestoreStart), "a refused start and the one that restored")
	})

	for name, tc := range map[string]struct {
		fails   string
		reasons []string
		partly  bool
		text    string
		mode    int
	}{
		"a switch of the write block that may have worked says so": {
			fails: writeBlockOn, reasons: []string{pbmReasonClusterUnreadable}, mode: 2,
			text: "PMM could not reach the primary, so the restore was not started, but writes may be blocked; " +
				"PMM allows them again by itself. Restore again, or abandon this restore",
		},
		"one on a partly restored cluster says that the block stays": {
			fails: writeBlockOn, reasons: []string{pbmReasonClusterUnreadable}, partly: true, mode: 2,
			text: "PMM could not reach the primary, so the restore was not started, but writes may be blocked; " +
				"they stay so until somebody allows writes. Restore again, or abandon this restore",
		},
		"one whose end is unknown says so too": {
			fails: writeBlockOn, reasons: []string{pbmReasonStepLost}, mode: 2,
			text: "PMM does not know whether MongoDB switched the write block, so the restore was not started, but writes may be blocked; " +
				"PMM allows them again by itself. Restore again, or abandon this restore",
		},
		"one that may have worked is not forgotten when a later one changes nothing": {
			fails: writeBlockOn, reasons: []string{pbmReasonStepLost, writeBlockReasonUnavailable}, mode: 2,
			text: "PMM may not switch the write block, so the restore was not started, but writes may be blocked; " +
				"PMM allows them again by itself. Restore again, or abandon this restore",
		},
		"one that PMM may not make changed nothing": {
			fails: writeBlockOn, reasons: []string{writeBlockReasonUnavailable}, mode: writeBlockModeOff,
			text: "PMM may not switch the write block, so the restore was not started; nothing was changed. Restore again, or abandon this restore",
		},
		"one without a login changed nothing": {
			fails: writeBlockOn, reasons: []string{pbmReasonLoginFailed}, mode: writeBlockModeOff,
			text: "PMM could not log in to the cluster, so the restore was not started; nothing was changed. Restore again, or abandon this restore",
		},
		"one without a primary changed nothing": {
			fails: writeBlockOn, reasons: []string{restoreFindingNoPrimary}, mode: writeBlockModeOff,
			text: "the replica set has no primary, so the restore was not started; nothing was changed. Restore again, or abandon this restore",
		},
		"a write block that could not be read changed nothing": {
			fails: writeBlockRead, reasons: []string{pbmReasonClusterUnreadable}, mode: writeBlockModeOff,
			text: "PMM could not reach the primary, so the restore was not started; nothing was changed. Restore again, or abandon this restore",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			if tc.partly {
				require.NoError(t, raiseOnCluster(r.db.Querier, r.clusterID, AttentionRestoreIncomplete, time.Now()))
			}
			answers := 0
			r.sim.answer[pbmHostStepWriteBlock] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
				if req.Params.Action != tc.fails {
					return nil
				}
				r.sim.mode = tc.mode
				reason := tc.reasons[min(answers, len(tc.reasons)-1)]
				answers++
				return simEnds(hostStepObserveFailed, reason, nil)
			}
			r.driveTo(t, restoreGuardOnStep, phaseUsers)
			failed := r.failsLate(t)
			assert.Equal(t, tc.reasons[len(tc.reasons)-1], failed.GetFailureReason())
			assert.Equal(t, tc.text, failed.GetErrorDetail())
			assert.Equal(t, tc.mode, r.sim.mode)
			block, err := findWriteBlock(r.db.Querier, r.clusterID)
			require.NoError(t, err)
			assert.Equal(t, tc.fails == writeBlockOn, block != nil)
			assert.False(t, attentionUp(t, r.db, r.clusterID, AttentionWritesBlocked), "PMM did not see it on")

			scheduler := &ScanScheduler{db: r.db, l: logrus.WithField("test", t.Name()), stateUpdater: r.updater}
			scheduler.reconcileRestores(t.Context())
			lift, err := openAllowWrites(r.db.Querier, r.clusterID)
			require.NoError(t, err)
			assert.Equal(t, tc.fails == writeBlockOn && !tc.partly, lift != "")
		})
	}

	t.Run("looks for the primary again when it moved", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepRestoreStart] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			if req.Target == "exec-1" {
				return nil
			}
			r.sim.state.Member = "node-b:27018"
			return simEnds(hostStepObserveFailed, restoreReasonNotPrimary, nil)
		}
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, 2, r.sim.count(pbmHostStepRestoreStart))
	})

	t.Run("a member that cannot be read is named when only it keeps an old command from being ruled out", func(t *testing.T) {
		t.Parallel()
		for name, tc := range map[string]struct {
			kept, cannotBlock bool
			writes            string
		}{
			"PMM allows writes": {writes: "PMM allows writes again by itself. "},
			"a kept block":      {kept: true, writes: "PMM's write block stays on until a restore succeeds or somebody allows writes. "},
			"no block":          {cannotBlock: true},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				r := newRestoreRun(t)
				down := pbmParamsOf(r.op).Members[1]
				r.sim.canSwitch = !tc.cannotBlock
				r.sim.send("2026-12-01T00:00:00Z")
				r.sim.name, r.sim.agentsSince = "", time.Now().Unix()+3600
				r.sim.answer[pbmHostStepAgentRestart] = failsOn(down.NodeID)
				if tc.kept {
					r.driveTo(t, restoreStartStep, phaseRead)
					_, err := r.db.Exec("UPDATE om_restores SET progress = jsonb_set(progress, '{keep_block}', 'true') WHERE operation_id = $1", r.op.ID)
					require.NoError(t, err)
				}
				failed := r.drive(t, models.OmOperationFailed)
				assert.Equal(t, "restore_waiting", failed.GetFailureReason())
				assert.Equal(t, "PMM could not read pbm-agent on "+down.Host+", so it cannot rule out that a restore that waits in PBM still runs. "+
					"This restore was not started; nothing was restored. "+tc.writes+"Restore again once PMM can read every member", failed.GetErrorDetail())
				assert.Zero(t, r.sim.count(pbmHostStepRestoreStart))

				// PMM stopped after it stored the verdict and before it stored the step's end.
				_, err := r.db.Exec("UPDATE om_operation_steps SET status = 'running', finished_at = NULL, result = NULL "+
					"WHERE operation_id = $1 AND step = $2", r.op.ID, restoreStartStep)
				require.NoError(t, err)
				_, err = r.db.Exec("UPDATE om_operations SET status = 'running', finished_at = NULL WHERE id = $1", r.op.ID)
				require.NoError(t, err)
				assert.Equal(t, failed.GetErrorDetail(), r.drive(t, models.OmOperationFailed).GetErrorDetail())
			})
		}

		t.Run("not when PBM's commands cannot be read either", func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.sim.send("2026-12-01T00:00:00Z")
			r.sim.name, r.sim.agentsSince = "", time.Now().Unix()+3600
			r.sim.answer[pbmHostStepAgentRestart] = failsOn(pbmParamsOf(r.op).Members[1].NodeID)
			r.driveTo(t, restoreStartStep, phaseAgents)
			r.sim.answer[pbmHostStepRestoreState] = simFails("no_connection")
			failed := r.drive(t, models.OmOperationFailed)
			assert.Equal(t, "restore_waiting", failed.GetFailureReason())
			assert.Contains(t, failed.GetErrorDetail(), "a restore waits in PBM that was sent outside PMM")
		})

		t.Run("not when another agent may take it too", func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.sim.send("2026-12-01T00:00:00Z")
			r.sim.name = ""
			r.sim.answer[pbmHostStepAgentRestart] = failsOn(pbmParamsOf(r.op).Members[1].NodeID)
			assert.Contains(t, r.drive(t, models.OmOperationFailed).GetErrorDetail(), "a restore waits in PBM that was sent outside PMM")
		})
	})

	t.Run("a command that an agent may still take blocks it", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.send("2026-12-01T00:00:00Z")
		r.sim.name = ""
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "restore_waiting", failed.GetFailureReason())
		assert.Equal(t, "a restore waits in PBM that was sent outside PMM or whose record is gone, and it may still run; restarting pbm-agent on "+
			"every member settles it, so the restore was not started; nothing was restored. Restore again once that is solved", failed.GetErrorDetail())
		assert.Zero(t, r.sim.count(pbmHostStepRestoreStart))

		r.sim.agentsSince = time.Now().Unix() + 3600
		r.another(t)
		r.drive(t, models.OmOperationSucceeded)
		for _, req := range r.sim.requests {
			if req.StepKind == pbmHostStepRestoreStart {
				assert.Equal(t, []string{"command-1"}, req.Params.SettledCommands)
			}
		}
	})
}

func TestRestoreRunAfterAResync(t *testing.T) {
	t.Parallel()
	r := newRestoreRun(t)
	r.sim.lose = true
	r.drive(t, models.OmOperationSucceeded)
	// Applying the backup settings ends with a resync.
	r.sim.resync()
	r.sim.name = ""
	r.another(t)
	r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}, {Status: pbmRestoreDone, DataDropped: true}}
	r.drive(t, models.OmOperationSucceeded)
	assert.Equal(t, 2, r.sim.count(pbmHostStepRestoreStart))
	assert.Zero(t, r.sim.count(pbmHostStepAgentRestart), "a command PMM saw recorded asks no agent")
	for _, req := range r.sim.requests {
		if req.StepKind == pbmHostStepRestoreStart && len(req.Params.SettledCommands) > 0 {
			assert.Equal(t, []string{"command-1"}, req.Params.SettledCommands)
		}
	}
	recorded := &models.OmRestoreCommands{}
	require.NoError(t, r.db.FindByPrimaryKeyTo(recorded, r.clusterID))
	assert.JSONEq(t, `["command-2", "command-1"]`, string(recorded.Recorded))

	// A command that is gone from PBM is forgotten.
	r.sim.state.Commands = []restoreCommand{}
	r.another(t)
	r.drive(t, models.OmOperationSucceeded)
	require.NoError(t, r.db.Reload(recorded))
	assert.JSONEq(t, `["command-1"]`, string(recorded.Recorded))
}

func TestRestoreRunLostStart(t *testing.T) {
	t.Parallel()
	// unconfirmed answers a start as the host does when it cannot tell, after it sent or did not send.
	unconfirmed := func(r *restoreRunTest, sends int) {
		r.sim.answer[pbmHostStepRestoreStart] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			for range sends {
				r.sim.send(req.Params.Name)
			}
			obs := simEnds(hostStepObserveFailed, restoreReasonUnconfirmed, nil)
			// The times are of a repeat, long after the send.
			obs.CommandStartedAt, obs.CommandEndedAt = new(time.Now().Unix()+500), new(time.Now().Unix()+501)
			return obs
		}
	}

	t.Run("takes over the one command that is new", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		unconfirmed(r, 1)
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
	})

	t.Run("more than one is ambiguous, and nothing is deleted or sent", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		unconfirmed(r, 2)
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "start_ambiguous", failed.GetFailureReason())
		assert.Equal(t, models.OmRestoreUnknown, r.restore(t).State)
		assert.Zero(t, r.sim.count(pbmHostStepRestoreWithdraw))
		require.NoError(t, r.resume(t))
		r.failsLate(t)
		assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
	})

	t.Run("none within the time a start can take was not started", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		unconfirmed(r, 0)
		r.driveTo(t, restoreStartStep, phaseLookup)
		for range 4 {
			r.runner.Tick(t.Context())
			r.passes(t, 0)
		}
		assert.Equal(t, string(models.OmOperationRunning), r.operation(t).Status, "a start can still show")
		failed := r.failsLate(t)
		assert.Equal(t, "restore_not_started", failed.GetFailureReason())
		assertStatus(t, r.resume(t), codes.FailedPrecondition, "restore "+r.op.ID+" never started and cannot be resumed; restore again, or abandon it")
		assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
	})

	t.Run("a lost job was not started once a reading after the host's deadline shows nothing", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepRestoreStart] = simFails(pbmReasonStepLost)
		r.driveTo(t, restoreStartStep, phaseLookup)
		r.passes(t, 9*time.Minute)
		for range 6 {
			r.runner.Tick(t.Context())
			r.passes(t, 0)
		}
		assert.False(t, r.progress(t).ReadLate, "the host can still send it")
		r.passes(t, time.Minute)
		reads := r.sim.count(pbmHostStepRestoreState)
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "restore_not_started", failed.GetFailureReason())
		assert.GreaterOrEqual(t, r.sim.count(pbmHostStepRestoreState), reads+1, "a reading that began before does not count")
		assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
	})

	for name, sign := range map[string]func(*restoreSim){
		"command": func(s *restoreSim) { s.send("2026-12-01T00:00:00Z") },
		"record": func(s *restoreSim) {
			s.state.Records = append(s.state.Records, restoreRecord{Name: "2026-12-26T10:31:09.178024080Z", Status: pbmRestoreError})
		},
		"lock": func(s *restoreSim) {
			s.state.Locks = append(s.state.Locks, restoreLock{ID: "command-9", Type: pbmLockRestore})
		},
	} {
		t.Run("a lost job stays unknown while a new "+name+" is there", func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.sim.answer[pbmHostStepRestoreStart] = func(extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
				sign(r.sim)
				r.sim.name = ""
				return simEnds(hostStepObserveFailed, pbmReasonStepLost, nil)
			}
			r.driveTo(t, restoreStartStep, phaseLookup)
			failed := r.failsLate(t)
			assert.Equal(t, "start_unknown", failed.GetFailureReason())
			restore := r.restore(t)
			assert.Equal(t, models.OmRestoreUnknown, restore.State)
			assert.False(t, restore.Settled())
			require.NoError(t, r.resume(t))
			r.failsLate(t)
			assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
		})
	}

	t.Run("a resume looks for a start that may have been sent and sends nothing", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.driveTo(t, restoreStartStep, phaseSend)
		restore, progress := r.restore(t), r.progress(t)
		progress.Submits, progress.SentAt = 1, new(time.Now().UTC())
		restore.State, restore.Progress = models.OmRestoreSending, encodeJSON(progress)
		require.NoError(t, r.db.Update(restore))
		_, err := r.db.Exec("UPDATE om_operations SET deadline_at = now() - interval '1 minute' WHERE id = $1", r.op.ID)
		require.NoError(t, err)
		r.drive(t, models.OmOperationFailed)
		sent := r.sim.count(pbmHostStepRestoreStart)
		require.NoError(t, r.resume(t))
		r.driveTo(t, restoreStartStep, phaseLookup)
		failed := r.failsLate(t)
		assert.Equal(t, "restore_not_started", failed.GetFailureReason())
		assert.Equal(t, sent, r.sim.count(pbmHostStepRestoreStart))
	})

	for _, reason := range []string{restoreReasonNotPrimary, restoreReasonTooLate} {
		t.Run("a resume does not send anew a start that ended with "+reason, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.sim.answer[pbmHostStepRestoreStart] = func(extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
				return simEnds(hostStepObserveInFlight, "", nil)
			}
			r.driveTo(t, restoreStartStep, phaseSend)
			for r.progress(t).Ref.SubmissionID == "" {
				r.runner.Tick(t.Context())
			}
			_, err := r.db.Exec("UPDATE om_operations SET deadline_at = now() - interval '1 minute' WHERE id = $1", r.op.ID)
			require.NoError(t, err)
			r.drive(t, models.OmOperationFailed)
			r.sim.outcomes[r.progress(t).Ref.SubmissionID] = simEnds(hostStepObserveFailed, reason, nil)
			delete(r.sim.answer, pbmHostStepRestoreStart)
			require.NoError(t, r.resume(t))
			failed := r.failsLate(t)
			assert.Equal(t, reason, failed.GetFailureReason())
			assert.Equal(t, models.OmRestorePlanned, r.restore(t).State)
			assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
		})
	}

	t.Run("a refusal after a lost answer does not count, as another run may have sent it", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.lose = true
		r.sim.answer[pbmHostStepRestoreStart] = simFails(pbmReasonPbmBusy)
		r.driveTo(t, restoreStartStep, phaseLookup)
		assert.Equal(t, models.OmRestoreSending, r.restore(t).State)
		assert.Equal(t, 2, r.progress(t).Submits)
		failed := r.failsLate(t)
		assert.Equal(t, "restore_not_started", failed.GetFailureReason())
		assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
	})

	starts := func(r *restoreRunTest) []extensionsPbmHostStepRequest {
		return slices.DeleteFunc(slices.Clone(r.sim.requests), func(req extensionsPbmHostStepRequest) bool {
			return req.StepKind != pbmHostStepRestoreStart
		})
	}

	t.Run("the time to send it before is of the host's clock, and is the same for a repeat", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.lose, r.sim.behind = true, time.Hour
		before := r.sim.clock()
		r.drive(t, models.OmOperationSucceeded)
		sent := starts(r)
		require.Len(t, sent, 1)
		assert.InDelta(t, before+300, sent[0].Params.SendBefore, 60)
	})

	t.Run("one that reached the host too late is sent anew with another time", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		late := true
		r.sim.answer[pbmHostStepRestoreStart] = func(extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			if !late {
				return nil
			}
			late, r.sim.behind = false, -time.Hour
			return simEnds(hostStepObserveFailed, restoreReasonTooLate, nil)
		}
		r.drive(t, models.OmOperationSucceeded)
		sent := starts(r)
		require.Len(t, sent, 2)
		assert.NotEqual(t, sent[0].IdempotencyKey, sent[1].IdempotencyKey)
		assert.Greater(t, sent[1].Params.SendBefore, sent[0].Params.SendBefore+3000)
	})

	t.Run("one that is always too late was not started", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepRestoreStart] = simFails(restoreReasonTooLate)
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "start_too_late", failed.GetFailureReason())
		assert.Equal(t, "the start reached the host too late every time, by that host's clock, so the restore was not started; nothing was "+
			"restored. Restore again once that is solved", failed.GetErrorDetail())
		assert.Equal(t, models.OmRestorePlanned, r.restore(t).State)
		assert.Equal(t, 1+restoreMaxRetries, r.sim.count(pbmHostStepRestoreStart))
	})

	t.Run("the clock is read again when it is too old to send", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.driveTo(t, restoreStartStep, phaseSend)
		r.passes(t, 5*time.Minute)
		r.runner.Tick(t.Context())
		assert.Equal(t, phaseRead, r.progress(t).Phase)
		assert.Empty(t, starts(r))
		r.drive(t, models.OmOperationSucceeded)
		assert.Len(t, starts(r), 1)
	})

	t.Run("the host whose clock was read is the one that gets the start", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.driveTo(t, restoreStartStep, phaseClock)
		r.sim.state.Member = "node-b:27018"
		r.drive(t, models.OmOperationSucceeded)
		sent := starts(r)
		require.Len(t, sent, 1)
		assert.Equal(t, "exec-1", sent[0].Target)
		last := slices.IndexFunc(r.sim.requests, func(req extensionsPbmHostStepRequest) bool { return req.StepKind == pbmHostStepRestoreStart })
		assert.Equal(t, "exec-1", r.sim.requests[last-1].Target)
	})

	t.Run("warns of a backup agent of another user", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.script, r.sim.foreign = nil, 1
		r.driveTo(t, restoreStartStep, phaseConfirm)
		r.failsLate(t)
		assert.Contains(t, r.progress(t).Warnings, restoreFinding{Code: "foreign_pbm_agents", Text: "pbm-agent also runs on node-a as a user " +
			"PMM does not manage, and PMM does not restart that one; if it belongs to this cluster, stop it, as it can take a restore"})
	})

	t.Run("a command no agent takes is withdrawn before the agents are restarted", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.script = nil
		r.driveTo(t, restoreStartStep, phaseConfirm)
		failed := r.failsLate(t)
		assert.Equal(t, "restore_not_started", failed.GetFailureReason())
		assert.Equal(t, "PBM did not start the restore. Nothing was changed. Restore again, or abandon this restore", failed.GetErrorDetail())
		var kinds []string
		for _, req := range r.sim.requests {
			if req.StepKind == pbmHostStepRestoreWithdraw || req.Params.Action == agentActionRestart {
				kinds = append(kinds, req.StepKind+" "+req.Target)
			}
		}
		assert.Equal(t, []string{"pbm_restore_withdraw", "pbm_agent_restart exec-0", "pbm_agent_restart exec-1"},
			append([]string{kinds[0][:len("pbm_restore_withdraw")]}, kinds[1:]...))
	})

	t.Run("a command that cannot be deleted is settled by the restarts", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.script = nil
		r.sim.answer[pbmHostStepRestoreWithdraw] = simFails(restoreReasonNoWithdraw)
		r.driveTo(t, restoreStartStep, phaseConfirm)
		failed := r.failsLate(t)
		assert.Equal(t, "restore_not_started", failed.GetFailureReason())
		last := r.sim.requests[len(r.sim.requests)-2]
		assert.Equal(t, []string{"command-1"}, last.Params.SettledCommands)
	})

	t.Run("a restore that starts while it is withdrawn goes on", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		script := r.sim.script
		r.sim.script = nil
		r.sim.answer[pbmHostStepRestoreWithdraw] = func(extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			r.sim.script = script
			return simEnds(hostStepObserveFailed, restoreReasonStarted, nil)
		}
		r.driveTo(t, restoreStartStep, phaseConfirm)
		r.passes(t, 3*time.Minute)
		r.drive(t, models.OmOperationSucceeded)
	})

	t.Run("an agent that cannot be restarted leaves it unknown", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.script = nil
		r.sim.answer[pbmHostStepAgentRestart] = simFails("agent_not_started")
		r.driveTo(t, restoreStartStep, phaseConfirm)
		failed := r.failsLate(t)
		assert.Equal(t, "start_unknown", failed.GetFailureReason())
	})
}

func TestRestoreRunThatFails(t *testing.T) {
	t.Parallel()
	t.Run("before it dropped data", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.script = []restoreRecord{{Status: "starting"}, {Status: pbmRestoreError, ErrorCode: new("backup_unreadable")}}
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "restore_failed", failed.GetFailureReason())
		assert.Equal(t, "PBM could not read the backup's files. PBM had not begun to drop data. Restore again, or abandon this restore",
			failed.GetErrorDetail())
		assert.False(t, attentionUp(t, r.db, r.clusterID, AttentionRestoreIncomplete))
		assert.Zero(t, r.sim.count(pbmHostStepUsersUpsert))
	})

	t.Run("after it dropped data brings PMM's users back and keeps the block until someone allows writes", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}, {
			Status: pbmRestoreError, DataDropped: true, ErrorCode: new("namespace_failed"), ErrorNamespace: new("shop.orders"),
		}}
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "restore_failed", failed.GetFailureReason())
		assert.Equal(t, "The restore stopped on an error in one namespace, which the restore's report names. The cluster is "+
			"only partly restored. Restore this or another backup to repair it", failed.GetErrorDetail())
		assert.True(t, attentionUp(t, r.db, r.clusterID, AttentionRestoreIncomplete))
		assert.Equal(t, 2, r.sim.count(pbmHostStepUsersUpsert))
		resp, err := r.svc.GetRestore(t.Context(), &omv1.GetRestoreRequest{OperationId: r.op.ID})
		require.NoError(t, err)
		assert.Equal(t, "shop.orders", resp.ErrorNamespace)

		scheduler := &ScanScheduler{db: r.db, l: logrus.WithField("test", t.Name())}
		scheduler.reconcileRestores(t.Context())
		assert.False(t, r.agentIsOff(t))
		lift, err := openAllowWrites(r.db.Querier, r.clusterID)
		require.NoError(t, err)
		assert.Empty(t, lift, "PMM does not lift the block of a cluster that is only partly restored")
		assert.True(t, r.blocked(t))

		failed = r.operation(t)
		_, err = r.svc.CancelOperation(t.Context(), &omv1.CancelOperationRequest{OperationId: r.op.ID, Version: failed.Version})
		assertStatus(t, err, codes.FailedPrecondition, "restore "+r.op.ID+" has begun; abandon it instead")
		abandoned, err := r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
			OperationId: r.op.ID, Version: failed.Version, ConfirmPhrase: r.phrase(t),
		})
		require.NoError(t, err)
		assert.Empty(t, abandoned.AllowWritesOperationId)
		assert.True(t, abandoned.WriteBlockKept)
		scheduler.reconcileRestores(t.Context())
		lift, err = openAllowWrites(r.db.Querier, r.clusterID)
		require.NoError(t, err)
		assert.Empty(t, lift, "abandoning keeps the block unless told otherwise")
		assert.True(t, r.blocked(t))
	})

	t.Run("abandoned right after a lift that failed opens another one", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.script = []restoreRecord{{Status: pbmRestoreError, DataDropped: true}}
		failed := r.drive(t, models.OmOperationFailed)
		tried := *r.op
		tried.ID, tried.Kind, tried.Status, tried.FinishedAt = uuid.NewString(), allowWritesKind, models.OmOperationAbandoned, new(models.Now())
		require.NoError(t, r.db.Insert(&tried))
		abandoned, err := r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
			OperationId: r.op.ID, Version: failed.Version, ConfirmPhrase: r.phrase(t), AllowWrites: new(true),
		})
		require.NoError(t, err)
		lift, err := openAllowWrites(r.db.Querier, r.clusterID)
		require.NoError(t, err)
		require.NotEmpty(t, lift)
		assert.Equal(t, lift, abandoned.AllowWritesOperationId)
		assert.False(t, abandoned.WriteBlockKept)
	})

	t.Run("abandoned while a lift is open leaves it to that one", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.script = []restoreRecord{{Status: pbmRestoreError, DataDropped: true}}
		failed := r.drive(t, models.OmOperationFailed)
		lift, err := r.svc.AllowWrites(callerContext(t), &omv1.AllowWritesRequest{ClusterId: r.clusterID})
		require.NoError(t, err)
		for _, allow := range []*bool{nil, new(false)} {
			_, err = r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
				OperationId: r.op.ID, Version: failed.Version, ConfirmPhrase: r.phrase(t), AllowWrites: allow,
			})
			assertStatus(t, err, codes.FailedPrecondition, "cluster "+r.clusterID+" is busy with cluster.allow_writes operation "+lift.OperationId)
			assert.Equal(t, "failed", r.operation(t).Status)
		}
		abandoned, err := r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
			OperationId: r.op.ID, Version: failed.Version, ConfirmPhrase: r.phrase(t), AllowWrites: new(true),
		})
		require.NoError(t, err)
		assert.Equal(t, lift.OperationId, abandoned.AllowWritesOperationId)
		open, err := openAllowWrites(r.db.Querier, r.clusterID)
		require.NoError(t, err)
		assert.Equal(t, lift.OperationId, open)
	})

	t.Run("abandoned with the block left on", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.script = []restoreRecord{{Status: pbmRestoreError, DataDropped: true}}
		failed := r.drive(t, models.OmOperationFailed)
		_, err := r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
			OperationId: r.op.ID, Version: failed.Version, ConfirmPhrase: r.phrase(t), AllowWrites: new(false),
		})
		require.NoError(t, err)
		lift, err := openAllowWrites(r.db.Querier, r.clusterID)
		require.NoError(t, err)
		assert.Empty(t, lift)
		assert.True(t, r.blocked(t))
	})

	t.Run("a dead one is lost only after its agent was restarted", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.state.Locks = []restoreLock{}
		r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}, {Status: "running", DataDropped: true, HeartbeatAt: new(int64(1))}}
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "restore_lost", failed.GetFailureReason())
		assert.Equal(t, "The restore stopped without an end and the cluster is only partly restored. Restore this or another backup to repair it",
			failed.GetErrorDetail())
		assert.Equal(t, models.OmRestoreLost, r.restore(t).State)
		assert.Equal(t, 2, r.sim.count(pbmHostStepAgentRestart, agentActionRestart), "every agent when no lock names one")
	})

	t.Run("a dead one's lock names the one agent to restart", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}, {Status: "running", DataDropped: true, HeartbeatAt: new(int64(1))}}
		r.driveTo(t, restoreObserveStep, phaseWatch)
		r.sim.state.Locks = []restoreLock{{ID: "command-1", Type: pbmLockRestore, Node: "node-b:27018", HeartbeatAt: new(int64(1))}}
		r.drive(t, models.OmOperationFailed)
		var restarted []string
		for _, req := range r.sim.requests {
			if req.Params.Action == agentActionRestart {
				restarted = append(restarted, req.Target)
			}
		}
		assert.Equal(t, []string{"exec-1"}, restarted)
	})

	t.Run("a dead one whose host is gone may go on, and a resume tries again", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}, {Status: "running", DataDropped: true, HeartbeatAt: new(int64(1))}}
		r.sim.answer[pbmHostStepAgentRestart] = simFails("agent_not_started")
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "restore_lost", failed.GetFailureReason())
		assert.Contains(t, failed.GetErrorDetail(), "so the restore may go on. Resume once the host is back")
		assert.Equal(t, models.OmRestoreUnfenced, r.restore(t).State)
		delete(r.sim.answer, pbmHostStepAgentRestart)
		require.NoError(t, r.resume(t))
		r.drive(t, models.OmOperationFailed)
		assert.Equal(t, models.OmRestoreLost, r.restore(t).State)
	})

	t.Run("one whose record is gone ends once its agent was restarted", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.script = []restoreRecord{{Status: "running"}}
		r.driveTo(t, restoreObserveStep, phaseWatch)
		r.runner.Tick(t.Context())
		r.passes(t, 0)
		r.sim.script = nil
		r.sim.resync()
		r.sim.state.Commands = []restoreCommand{}
		r.sim.state.Locks = []restoreLock{{ID: "command-1", Type: pbmLockRestore, Node: "node-b:27018", HeartbeatAt: new(r.sim.state.ClusterTime + 3600)}}
		for range 12 {
			r.runner.Tick(t.Context())
			r.passes(t, 0)
		}
		assert.Equal(t, phaseWatch, r.progress(t).Phase, "a live lock shows that it goes on")
		assert.Zero(t, r.progress(t).GoneReads)

		r.sim.state.Locks = []restoreLock{}
		r.driveTo(t, restoreObserveStep, phaseReread)
		r.sim.state.Locks = []restoreLock{{ID: "command-1", Type: pbmLockRestore, HeartbeatAt: new(r.sim.state.ClusterTime + 60)}}
		r.driveTo(t, restoreObserveStep, phaseWatch)
		assert.Equal(t, models.OmRestoreRunning, r.restore(t).State, "a lock that came to life shows that it goes on")
		assert.Zero(t, r.progress(t).GoneReads)

		r.sim.state.Locks = []restoreLock{}
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "restore_record_gone", failed.GetFailureReason())
		assert.Equal(t, "PBM no longer has a record of the restore, as after a resync by hand, so PMM cannot tell how it ended. Treat the cluster "+
			"as only partly restored. Restore this or another backup to repair it", failed.GetErrorDetail())
		assert.Equal(t, models.OmRestoreLost, r.restore(t).State)
		assert.Equal(t, 4, r.sim.count(pbmHostStepAgentRestart, agentActionRestart), "both agents, twice")
		assert.True(t, attentionUp(t, r.db, r.clusterID, AttentionRestoreIncomplete))
		assert.Contains(t, r.sim.written, automationUsername)
	})

	t.Run("one that hangs names the member it waits for", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}}
		r.driveTo(t, restoreObserveStep, phaseWatch)
		r.sim.state.Members[1].Healthy = false
		watch := func(after time.Duration) {
			for range 2 {
				r.passes(t, after)
				r.runner.Tick(t.Context())
			}
		}
		watch(0)
		assert.Equal(t, "running", r.progress(t).Status)
		assert.Empty(t, r.progress(t).WaitsFor, "not before it hangs")
		watch(11 * time.Minute)
		resp, err := r.svc.GetRestore(t.Context(), &omv1.GetRestoreRequest{OperationId: r.op.ID})
		require.NoError(t, err)
		assert.Equal(t, "node-b:27018", resp.WaitsFor)
		assert.True(t, resp.MayBeWriting)
	})

	t.Run("one that was not sent leaves the block on while an earlier one left the cluster partly restored", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		require.NoError(t, raiseOnCluster(r.db.Querier, r.clusterID, AttentionRestoreIncomplete, time.Now()))
		r.sim.answer[pbmHostStepRestoreStart] = simFails(pbmReasonPbmBusy)
		r.drive(t, models.OmOperationFailed)
		(&ScanScheduler{db: r.db, l: logrus.WithField("test", t.Name())}).reconcileRestores(t.Context())
		lift, err := openAllowWrites(r.db.Querier, r.clusterID)
		require.NoError(t, err)
		assert.Empty(t, lift)
		assert.False(t, r.agentIsOff(t))
	})

	t.Run("a primary that cannot be read ends nothing", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.driveTo(t, restoreObserveStep, phaseWatch)
		r.sim.answer[pbmHostStepRestoreState] = simFails(pbmReasonClusterUnreadable)
		for range 40 {
			r.runner.Tick(t.Context())
			r.passes(t, 0)
		}
		assert.Equal(t, string(models.OmOperationRunning), r.operation(t).Status)
		delete(r.sim.answer, pbmHostStepRestoreState)
		r.drive(t, models.OmOperationSucceeded)
	})
}

func TestRestoreRunAfterTheRestore(t *testing.T) {
	t.Parallel()
	t.Run("only the users are repeated when they fail", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepUsersUpsert] = simFails(restoreReasonUsersNotRestored)
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "users_not_restored", failed.GetFailureReason())
		assert.Equal(t, "The data was restored, but PMM cannot log in to the cluster yet. Resume to try again", failed.GetErrorDetail())
		delete(r.sim.answer, pbmHostStepUsersUpsert)
		require.NoError(t, r.resume(t))
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, 1, r.sim.count(pbmHostStepRestoreStart))
	})

	written := func(r *restoreRunTest) []string {
		var users []string
		for _, req := range r.sim.requests {
			if req.StepKind == pbmHostStepUsersUpsert {
				users = append(users, req.Params.Username)
			}
		}
		return users
	}

	leftOut := func(names string) string {
		return "PMM did not bring back these monitoring users, as it could log in as them before the restore with no password it has, or " +
			"they have none in the admin database: " + names + "; check that they can log in"
	}
	leftOutText := func(t *testing.T, r *restoreRunTest) string {
		t.Helper()
		resp, err := r.svc.GetRestore(t.Context(), &omv1.GetRestoreRequest{OperationId: r.op.ID})
		require.NoError(t, err)
		for _, warning := range resp.Warnings {
			if warning.Code == "monitoring_user_left_out" {
				return warning.Text
			}
		}
		return ""
	}

	t.Run("a monitoring user who can still log in is left as it is", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.keepsLogins = true
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, []string{automationUsername}, written(r))
		assert.Equal(t, 2, r.sim.count(pbmHostStepUserLogin), "once before the restore and once after it")
		assert.Equal(t, []string{restoreWarningAccounts}, warningCodes(r.progress(t).Warnings))
	})

	t.Run("a monitoring user who could not log in before is not brought back", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepUserLogin] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			return simLogin(req, false, true)
		}
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, []string{automationUsername}, written(r))
		assert.Equal(t, leftOut("pmm_monitor"), leftOutText(t, r))
		assert.NotContains(t, string(r.restore(t).Progress), "pmm_monitor", "the row names no user")
		_, err := r.db.Exec("DELETE FROM agents WHERE agent_id = $1", r.agentID)
		require.NoError(t, err)
		assert.Equal(t, leftOut(r.agentID), leftOutText(t, r))
	})

	t.Run("the answer for a user whose agent is gone counts for no other", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		second := r.monitor(t, "pmm_second")
		var asked []string
		r.sim.answer[pbmHostStepUserLogin] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			asked = append(asked, req.Params.Username)
			if len(asked) > 1 {
				return simLogin(req, false, true)
			}
			gone := map[string]string{"pmm_monitor": r.agentID, "pmm_second": second}[req.Params.Username]
			_, err := r.db.Exec("DELETE FROM agents WHERE agent_id = $1", gone)
			require.NoError(t, err)
			return simLogin(req, true, true)
		}
		r.drive(t, models.OmOperationSucceeded)
		require.Len(t, asked, 2)
		assert.NotEqual(t, asked[0], asked[1])
		assert.Equal(t, []string{automationUsername}, written(r))
		assert.Equal(t, leftOut(asked[1]), leftOutText(t, r))
	})

	t.Run("a user added while the restore runs moves no other and is left out", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		added := false
		r.sim.answer[pbmHostStepUsersUpsert] = func(extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			if !added {
				added = true
				for _, name := range []string{"a", "b", "c", "d"} {
					r.monitor(t, name)
				}
			}
			return nil
		}
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, []string{automationUsername, "pmm_monitor"}, written(r))
		for _, name := range []string{"a", "b", "c", "d"} {
			assert.Contains(t, leftOutText(t, r), name)
		}
	})

	t.Run("an answer for the name an agent had before is not used", func(t *testing.T) {
		t.Parallel()
		for _, kind := range []string{pbmHostStepUserLogin, pbmHostStepUsersUpsert} {
			t.Run(kind, func(t *testing.T) {
				t.Parallel()
				r := newRestoreRun(t)
				r.driveTo(t, restoreUsersStep, phaseUsers)
				r.sim.answer[kind] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
					if req.Params.Username == "pmm_monitor" {
						agent, err := models.FindAgentByID(r.db.Querier, r.agentID)
						require.NoError(t, err)
						renamed := r.monitor(t, "renamed")
						other, err := models.FindAgentByID(r.db.Querier, renamed)
						assert.NoError(t, err)
						agent.Username = other.Username
						assert.NoError(t, r.db.Delete(other))
						assert.NoError(t, models.UpdateAgent(r.db.Querier, agent))
					}
					return nil
				}
				r.drive(t, models.OmOperationSucceeded)
				assert.NotContains(t, written(r), "renamed")
				assert.Equal(t, leftOut("renamed"), leftOutText(t, r))
			})
		}
	})

	t.Run("agents of one user bring it back when the first of them is gone", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		second := r.monitor(t, "pmm_monitor")
		r.driveTo(t, restoreObserveStep, phaseWatch)
		assert.ElementsMatch(t, []string{r.agentID, second}, r.progress(t).LoggedIn)
		_, err := r.db.Exec("DELETE FROM agents WHERE agent_id = $1", min(r.agentID, second))
		require.NoError(t, err)
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, []string{automationUsername, "pmm_monitor"}, written(r))
	})

	t.Run("of two passwords PMM has for a user the one that works is brought back", func(t *testing.T) {
		t.Parallel()
		for _, right := range []string{"monitor-secret", "other-secret", ""} {
			t.Run(right, func(t *testing.T) {
				t.Parallel()
				r := newRestoreRun(t)
				r.monitorWith(t, "pmm_monitor", "other-secret")
				r.sim.answer[pbmHostStepUserLogin] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
					return simLogin(req, !r.sim.restored && *req.Secret == right, true)
				}
				r.drive(t, models.OmOperationSucceeded)
				if right == "" {
					assert.Equal(t, []string{automationUsername}, written(r))
					assert.Equal(t, leftOut("pmm_monitor"), leftOutText(t, r))
					return
				}
				assert.Equal(t, []string{automationUsername, "pmm_monitor"}, written(r))
				last := slices.IndexFunc(r.sim.requests, func(req extensionsPbmHostStepRequest) bool {
					return req.StepKind == pbmHostStepUsersUpsert && req.Params.Username == "pmm_monitor"
				})
				assert.Equal(t, right, *r.sim.requests[last].Secret)
				assert.Empty(t, leftOutText(t, r))
			})
		}
	})

	t.Run("a user of another database is left out though its namesake came back", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		other, err := models.FindAgentByID(r.db.Querier, r.monitorWith(t, "pmm_monitor", "other-secret"))
		require.NoError(t, err)
		other.MongoDBOptions.AuthenticationDatabase = "shop"
		require.NoError(t, models.UpdateAgent(r.db.Querier, other))
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, []string{automationUsername, "pmm_monitor"}, written(r))
		assert.Equal(t, []string{other.AgentID}, r.progress(t).LeftOut)
		assert.Equal(t, leftOut("pmm_monitor"), leftOutText(t, r))
	})

	t.Run("a login counts only from the primary", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		answers := 0
		r.sim.answer[pbmHostStepUserLogin] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			answers++
			if answers%2 == 1 {
				// A secondary still knows the user after the restore and does not know it before.
				return simLogin(req, r.sim.restored, false)
			}
			return nil
		}
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, 4, answers)
		assert.Equal(t, []string{automationUsername, "pmm_monitor"}, written(r))
		assert.Empty(t, leftOutText(t, r))
	})

	t.Run("a member that is never the primary fails it", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepUserLogin] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			return simLogin(req, true, false)
		}
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "cluster_unreadable", failed.GetFailureReason())
		assert.Zero(t, r.sim.count(pbmHostStepWriteBlock))
	})

	t.Run("a login that cannot be tried says nothing, and changes nothing", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepUserLogin] = simFails(pbmReasonClusterUnreadable)
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "cluster_unreadable", failed.GetFailureReason())
		assert.Equal(t, "PMM could not reach the primary, so the restore was not started; nothing was changed. Restore again, or abandon this restore",
			failed.GetErrorDetail())
		assert.Zero(t, r.sim.count(pbmHostStepWriteBlock))
		delete(r.sim.answer, pbmHostStepUserLogin)
		r.another(t)
		r.driveTo(t, restoreUsersStep, phaseUsers)
		r.sim.answer[pbmHostStepUserLogin] = simFails(pbmReasonClusterUnreadable)
		failed = r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "users_not_restored", failed.GetFailureReason())
		assert.Equal(t, []string{automationUsername}, written(r))
		delete(r.sim.answer, pbmHostStepUserLogin)
		require.NoError(t, r.resume(t))
		r.drive(t, models.OmOperationSucceeded)
		assert.Contains(t, written(r), "pmm_monitor")
	})

	// restored makes the cluster lack a user the backup has once the restore is done.
	restored := func(t *testing.T, change func(*models.OmBackupManifest)) *restoreRunTest {
		t.Helper()
		r := newRestoreRun(t)
		r.driveTo(t, restoreObserveStep, phaseWatch)
		r.sim.inventory = testInventory(t)
		r.sim.inventory.Namespaces = r.sim.inventory.Namespaces[1:]
		r.sim.inventory.NamespaceCount--
		if change != nil {
			_, err := r.db.Exec("DELETE FROM om_backup_manifests")
			require.NoError(t, err)
			r.recordTestManifest(t, change)
		}
		return r
	}

	t.Run("names at risk are shown before it and it does not end without a warning", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		_, err := r.db.Exec(`UPDATE om_backup_manifests SET namespaces_at_risk = '["shop.a"]', restore_may_stop = '["shop.b"]'`)
		require.NoError(t, err)
		resp, err := r.svc.GetRestore(t.Context(), &omv1.GetRestoreRequest{OperationId: r.op.ID})
		require.NoError(t, err)
		assert.Equal(t, []string{"stop_applications", "users_go_back", "namespaces_at_risk", "restore_may_stop"},
			noticeCodes(resp))
		r.drive(t, models.OmOperationSucceeded)
		warnings := r.progress(t).Warnings
		assert.Equal(t, []string{restoreWarningAccounts, restoreWarningUnconfirmed}, warningCodes(warnings))
		assert.Equal(t, "the data of shop.a could not be confirmed, as collections were renamed while the backup ran; check that it is complete",
			warnings[1].Text)
		var results string
		require.NoError(t, r.db.QueryRow("SELECT string_agg(coalesce(result::text, ''), '') FROM om_operation_steps WHERE operation_id = $1",
			r.op.ID).Scan(&results))
		assert.NotContains(t, results, "shop.")
	})

	t.Run("documents that expire do not fail it, and it ends with a warning", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		expiring := strings.Replace(comparedNamespaces, `"bucket_max_span_seconds": 3600}`, `"bucket_max_span_seconds": 3600}, "expire_after_seconds": 60`, 1)
		_, err := r.db.Exec("UPDATE om_backup_manifests SET manifest = $1", expiring)
		require.NoError(t, err)
		r.sim.inventory = testInventory(t)
		r.sim.inventory.Namespaces = decodeNamespaces(t, expiring)
		r.drive(t, models.OmOperationSucceeded)
		warnings := r.progress(t).Warnings
		require.Equal(t, []string{restoreWarningAccounts, restoreFindingExpire}, warningCodes(warnings))
		assert.Equal(t, "documents in shop.metrics expire; MongoDB deletes the ones that expired since the backup, usually within about a minute "+
			"after writes are allowed again, or already during the restore where they are not blocked", warnings[1].Text)
	})

	t.Run("a repeated comparison drops the warning of documents that expire", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		_, err := r.db.Exec("UPDATE om_backup_manifests SET manifest = $1",
			strings.Replace(comparedNamespaces, `"bucket_max_span_seconds": 3600}`, `"bucket_max_span_seconds": 3600}, "expire_after_seconds": 60`, 1))
		require.NoError(t, err)
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "restore_check_failed", failed.GetFailureReason())
		assert.Contains(t, warningCodes(r.progress(t).Warnings), restoreFindingExpire)
		_, err = r.db.Exec("UPDATE om_backup_manifests SET manifest = $1", comparedNamespaces)
		require.NoError(t, err)
		require.NoError(t, r.resume(t))
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, []string{restoreWarningAccounts}, warningCodes(r.progress(t).Warnings))
	})

	t.Run("renames that are not known are shown before it and it ends with a warning", func(t *testing.T) {
		t.Parallel()
		for name, statement := range map[string]string{
			"a manifest without the lists": "UPDATE om_backup_manifests SET namespaces_at_risk = NULL, restore_may_stop = NULL",
			"no manifest":                  "DELETE FROM om_backup_manifests",
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				r := newRestoreRun(t)
				_, err := r.db.Exec(statement)
				require.NoError(t, err)
				resp, err := r.svc.GetRestore(t.Context(), &omv1.GetRestoreRequest{OperationId: r.op.ID})
				require.NoError(t, err)
				require.Len(t, resp.Notices, 4)
				assert.Equal(t, "renames_unknown", resp.Notices[2].Code)
				assert.Equal(t, "restore_may_stop_unknown", resp.Notices[3].Code)
				r.drive(t, models.OmOperationSucceeded)
				warnings := r.progress(t).Warnings
				require.Contains(t, warningCodes(warnings), "renames_unknown")
				assert.Equal(t, "PMM could not tell whether collections were renamed while the backup ran, so it could not confirm that their data "+
					"is complete", warnings[1].Text)
			})
		}
	})

	t.Run("only what can stop it is not known, which it does not warn of afterwards", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		_, err := r.db.Exec("UPDATE om_backup_manifests SET restore_may_stop = NULL")
		require.NoError(t, err)
		resp, err := r.svc.GetRestore(t.Context(), &omv1.GetRestoreRequest{OperationId: r.op.ID})
		require.NoError(t, err)
		require.Len(t, resp.Notices, 3)
		assert.Equal(t, "restore_may_stop_unknown", resp.Notices[2].Code)
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, []string{restoreWarningAccounts}, warningCodes(r.progress(t).Warnings))
	})

	t.Run("risks that cannot be read are an error", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		backupID := pbmParamsOf(r.op).Check.BackupID
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := findBackupRisks(r.db.WithContext(ctx), backupID)
		require.EqualError(t, err, "failed to read the manifest of backup "+backupID+": context canceled")
		_, err = r.db.Exec(`UPDATE om_backup_manifests SET restore_may_stop = '{}'`)
		require.NoError(t, err)
		_, err = r.svc.GetRestore(t.Context(), &omv1.GetRestoreRequest{OperationId: r.op.ID})
		assertStatus(t, err, codes.Internal, "failed to decode the risks of backup "+backupID+
			": json: cannot unmarshal object into Go value of type []string")
	})

	t.Run("a resume keeps the warning of names at risk", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		_, err := r.db.Exec(`UPDATE om_backup_manifests SET namespaces_at_risk = '["shop.a"]'`)
		require.NoError(t, err)
		r.driveTo(t, restoreObserveStep, phaseWatch)
		whole := r.sim.inventory
		r.sim.inventory = testInventory(t)
		r.sim.inventory.Namespaces = r.sim.inventory.Namespaces[1:]
		r.sim.inventory.NamespaceCount--
		r.drive(t, models.OmOperationFailed)
		r.sim.inventory = whole
		require.NoError(t, r.resume(t))
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, []string{restoreWarningAccounts, restoreWarningUnconfirmed}, warningCodes(r.progress(t).Warnings))
	})

	t.Run("a missing namespace fails it even when its data was at risk", func(t *testing.T) {
		t.Parallel()
		r := restored(t, func(m *models.OmBackupManifest) {
			m.NamespacesAtRisk = encodeJSON([]string{testInventory(t).Namespaces[0].Namespace})
		})
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "restore_check_failed", failed.GetFailureReason())
	})

	t.Run("a real difference fails it and names nothing", func(t *testing.T) {
		t.Parallel()
		r := restored(t, nil)
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "restore_check_failed", failed.GetFailureReason())
		assert.Regexp(t, "^PBM finished, but the cluster does not match the backup: 1 missing namespace", failed.GetErrorDetail())
		assert.NotContains(t, failed.GetErrorDetail(), "shop")
		assert.NotNil(t, r.restore(t).Comparison)
		assert.True(t, r.blocked(t))
	})

	during := func(warning string) func(*testing.T, *restoreRunTest) {
		return func(t *testing.T, r *restoreRunTest) {
			t.Helper()
			_, err := r.db.Exec("UPDATE om_backups SET warnings = $1", encodeJSON([]string{warning}))
			require.NoError(t, err)
		}
	}
	noLists := func(m *models.OmBackupManifest) { m.ChangedDuring = nil }
	structureChanged := func(m *models.OmBackupManifest) { m.StructureChangesAfter = new(int32(1)) }
	structureUnknown := func(m *models.OmBackupManifest) { m.StructureChangesAfter = nil }
	fromCluster := func(m *models.OmBackupManifest) {
		m.NamespacesSource, m.StructureChangesAfter = models.OmBackupNamespacesLive, new(int32(1))
	}
	for name, tc := range map[string]struct {
		change func(*models.OmBackupManifest)
		backup func(*testing.T, *restoreRunTest)
		// missing and extra say whether a restore succeeds although the cluster lacks a namespace or has one too many.
		missing, extra bool
	}{
		"nothing is uncertain":                        {},
		"the structure changed after the backup":      {change: structureChanged, extra: true},
		"it is not known whether the structure did":   {change: structureUnknown, extra: true},
		"the accounts changed after the backup":       {change: func(m *models.OmBackupManifest) { m.AccountChangesAfter = new(int32(2)) }},
		"it is not known whether the accounts did":    {change: func(m *models.OmBackupManifest) { m.AccountChangesAfter = nil }},
		"only the lists of the changes are missing":   {change: noLists},
		"collections changed during the backup":       {backup: during(backupWarningDDL)},
		"it is not known whether collections did":     {backup: during(backupWarningDDLUnknown)},
		"they changed and the lists are missing":      {change: noLists, backup: during(backupWarningDDL), extra: true},
		"it is not known and the lists are missing":   {change: noLists, backup: during(backupWarningDDLUnknown), extra: true},
		"the names are the cluster's from afterwards": {change: fromCluster, missing: true, extra: true},
	} {
		ends := func(t *testing.T, r *restoreRunTest, succeed bool, difference string) {
			t.Helper()
			if tc.backup != nil {
				tc.backup(t, r)
			}
			if !succeed {
				failed := r.drive(t, models.OmOperationFailed)
				assert.Equal(t, "restore_check_failed", failed.GetFailureReason())
				assert.Equal(t, "PBM finished, but the cluster does not match the backup: "+difference, failed.GetErrorDetail())
				assert.True(t, attentionUp(t, r.db, r.clusterID, AttentionRestoreIncomplete))
				assert.True(t, r.blocked(t))
				return
			}
			r.drive(t, models.OmOperationSucceeded)
			warnings := r.progress(t).Warnings
			i := slices.IndexFunc(warnings, func(finding restoreFinding) bool { return finding.Code == restoreWarningUncertain })
			require.GreaterOrEqual(t, i, 0)
			assert.Contains(t, warnings[i].Text, "("+difference+")")
			assert.False(t, attentionUp(t, r.db, r.clusterID, AttentionRestoreIncomplete))
			assert.False(t, r.blocked(t))
		}
		t.Run("a missing namespace when "+name, func(t *testing.T) {
			t.Parallel()
			ends(t, restored(t, tc.change), tc.missing, "1 missing namespace")
		})
		t.Run("an extra namespace when "+name, func(t *testing.T) {
			t.Parallel()
			r := restored(t, tc.change)
			r.sim.inventory = testInventory(t)
			r.sim.inventory.Namespaces = append(r.sim.inventory.Namespaces, backupNamespace{Namespace: "shop.extra", Type: "collection"})
			r.sim.inventory.NamespaceCount++
			ends(t, r, tc.extra, "1 extra namespace")
		})
	}

	t.Run("a block that MongoDB does not lift fails it, and a resume lifts it", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepWriteBlock] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			if req.Params.Action == writeBlockOff {
				return simEnds(hostStepObserveFailed, writeBlockReasonFailed, nil)
			}
			return nil
		}
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "write_block_failed", failed.GetFailureReason())
		assert.True(t, r.blocked(t))
		delete(r.sim.answer, pbmHostStepWriteBlock)
		require.NoError(t, r.resume(t))
		r.drive(t, models.OmOperationSucceeded)
		assert.False(t, r.blocked(t))
	})

	for name, fail := range map[string]func(t *testing.T, r *restoreRunTest){
		"a step": func(_ *testing.T, r *restoreRunTest) {
			r.sim.answer[pbmHostStepRestoreStart] = simFails(pbmReasonPbmBusy)
		},
		"its deadline": func(t *testing.T, r *restoreRunTest) {
			t.Helper()
			r.driveTo(t, restoreObserveStep, phaseWatch)
			_, err := r.db.Exec("UPDATE om_operations SET deadline_at = now() - interval '1 minute' WHERE id = $1", r.op.ID)
			require.NoError(t, err)
		},
	} {
		t.Run("one that "+name+" ends shows at once that its block is on, without a scan", func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			fail(t, r)
			r.drive(t, models.OmOperationFailed)
			block, err := findWriteBlock(r.db.Querier, r.clusterID)
			require.NoError(t, err)
			since, err := clusterAttentionSince(r.db.Querier, r.clusterID, AttentionWritesBlocked)
			require.NoError(t, err)
			require.NotNil(t, since)
			assert.Equal(t, block.OnSince.UTC(), since.AsTime())
		})
	}

	t.Run("one that runs, or runs again, does not show its block", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		shown := func() bool { return attentionUp(t, r.db, r.clusterID, AttentionWritesBlocked) }
		r.driveTo(t, restoreObserveStep, phaseWatch)
		assert.True(t, r.blocked(t))
		assert.False(t, shown())
		_, err := r.db.Exec("UPDATE om_operations SET deadline_at = now() - interval '1 minute' WHERE id = $1", r.op.ID)
		require.NoError(t, err)
		r.drive(t, models.OmOperationFailed)
		assert.True(t, shown())
		_, err = r.svc.ResumeOperation(t.Context(), &omv1.ResumeOperationRequest{OperationId: r.op.ID, Version: r.operation(t).Version - 1})
		require.Error(t, err)
		assert.True(t, shown(), "a resume that is refused changes nothing")
		assert.False(t, r.progress(t).Resumed)
		require.NoError(t, r.resume(t))
		assert.True(t, r.blocked(t))
		assert.False(t, shown())
		r.drive(t, models.OmOperationSucceeded)
		assert.False(t, shown())
	})

	t.Run("a member that cannot be read is named when only it keeps an old command from being ruled out", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		down := pbmParamsOf(r.op).Members[1]
		r.driveTo(t, restoreObserveStep, phaseWatch)
		name := r.sim.name
		r.sim.send("2026-12-01T00:00:00Z")
		r.sim.name = name
		r.sim.agentsSince = time.Now().Unix() + 3600
		r.sim.answer[pbmHostStepAgentRestart] = failsOn(down.NodeID)
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "restore_waiting", failed.GetFailureReason())
		assert.True(t, r.blocked(t))
		assert.Equal(t, "PBM finished the restore, but PMM could not read pbm-agent on "+down.Host+", so it cannot rule out that another "+
			"restore, which waits in PBM, still replaces the data. PMM's write block stays on meanwhile. Resume once PMM can read every member again",
			failed.GetErrorDetail())

		delete(r.sim.answer, pbmHostStepAgentRestart)
		require.NoError(t, r.resume(t))
		r.drive(t, models.OmOperationSucceeded)
		assert.False(t, r.blocked(t))
	})

	t.Run("another restore that can still run fails it", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.driveTo(t, restoreObserveStep, phaseWatch)
		name := r.sim.name
		r.sim.send("2026-12-01T00:00:00Z")
		r.sim.name = name
		failed := r.drive(t, models.OmOperationFailed)
		assert.Equal(t, "restore_waiting", failed.GetFailureReason())
		assert.Equal(t, models.OmRestoreDone, r.restore(t).State)
	})
}

func TestMonitoringClient(t *testing.T) {
	for agentType, want := range map[models.AgentType]string{
		models.MongoDBExporterType:         "mongodb_exporter",
		models.QANMongoDBProfilerAgentType: "QAN-mongodb-profiler-a1",
		models.QANMongoDBMongologAgentType: "QAN-mongodb-mongolog-a1",
		models.RTAMongoDBAgentType:         "rta-mongodb-a1",
	} {
		agent := &models.Agent{AgentID: "a1", AgentType: agentType, Username: new(models.AgentUsername("watcher"))}
		application, user := monitoringClient(agent)
		assert.Equal(t, want, application)
		assert.Equal(t, "admin.watcher", user)
		agent.MongoDBOptions.AuthenticationDatabase = "$external"
		_, user = monitoringClient(agent)
		assert.Equal(t, "$external.watcher", user)
	}
}

func TestRestoreRunClients(t *testing.T) {
	t.Parallel()
	nameless, named := inventoryClient{Application: "pbm-agent", Connections: 2}, inventoryClient{Application: "orders", User: "shop.app", Connections: 1}
	liftedDuring := func(t *testing.T, r *restoreRunTest) {
		t.Helper()
		r.sim.answer[pbmHostStepRestoreStart] = func(extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			r.sim.mode = writeBlockModeOff
			return nil
		}
	}
	for name, tc := range map[string]struct {
		clients []inventoryClient
		prepare func(t *testing.T, r *restoreRunTest)
		want    []string
	}{
		"one without a user cannot write past the block": {clients: []inventoryClient{nameless}},
		"one with a user counts, whatever the block":     {clients: []inventoryClient{nameless, named}, want: []string{"orders"}},
		"every one counts when PMM could not block writes": {
			clients: []inventoryClient{nameless, named}, want: []string{"pbm-agent", "orders"},
			prepare: func(_ *testing.T, r *restoreRunTest) { r.sim.canSwitch = false },
		},
		"every one counts when the block is not PMM's": {
			clients: []inventoryClient{nameless}, want: []string{"pbm-agent"},
			prepare: func(_ *testing.T, r *restoreRunTest) { r.sim.mode = 2 },
		},
		"every one counts when somebody lifted the block meanwhile": {
			clients: []inventoryClient{nameless}, want: []string{"pbm-agent"}, prepare: liftedDuring,
		},
		"one without a user cannot write past a block that was on already": {
			clients: []inventoryClient{nameless},
			prepare: func(t *testing.T, r *restoreRunTest) {
				t.Helper()
				r.sim.mode = 2
				blockWrites(t, r.db, r.clusterID, r.op.ID, models.Now())
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.sim.state.Clients = tc.clients
			if tc.prepare != nil {
				tc.prepare(t, r)
			}
			r.drive(t, models.OmOperationSucceeded)
			resp, err := r.svc.GetRestore(t.Context(), &omv1.GetRestoreRequest{OperationId: r.op.ID})
			require.NoError(t, err)
			got := make([]string, 0, len(resp.Clients))
			for _, client := range resp.Clients {
				got = append(got, client.Application)
			}
			assert.ElementsMatch(t, tc.want, got)
			assert.Equal(t, len(tc.want) > 0, slices.Contains(warningCodes(r.progress(t).Warnings), "clients_during_restore"))
		})
	}

	t.Run("PMM's own monitoring does not count, but an application with its user or its name does", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		profiler := r.monitor(t, "pmm_monitor")
		r.sim.state.Clients = []inventoryClient{
			{Application: "mongodb_exporter", User: "admin.pmm_monitor", Connections: 2},
			{Application: "QAN-mongodb-profiler-" + profiler, User: "admin.pmm_monitor", Connections: 1},
			{Application: "reports", User: "admin.pmm_monitor", Connections: 1},
			{Application: "mongodb_exporter", User: "shop.app", Connections: 1},
			{Application: "QAN-mongodb-profiler-another", User: "admin.pmm_monitor", Connections: 1},
		}
		r.sim.inventory.Clients, r.sim.inventory.ClientConnections = r.sim.state.Clients, 6
		r.driveTo(t, restoreStartStep, phaseRead)
		_, reading, err := loadRestoreCheck(r.db.Querier, r.op.ID)
		require.NoError(t, err)
		assert.Equal(t, r.sim.state.Clients[2:], reading.Inventory.Clients)
		assert.Equal(t, int32(3), reading.Inventory.ClientConnections)
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, r.sim.state.Clients[2:], r.progress(t).Clients)
	})

	t.Run("does not warn of PMM's own monitoring alone", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.state.Clients = []inventoryClient{{Application: "mongodb_exporter", User: "admin.pmm_monitor", Connections: 2}}
		r.drive(t, models.OmOperationSucceeded)
		assert.NotContains(t, warningCodes(r.progress(t).Warnings), "clients_during_restore")
	})

	t.Run("every one counts once PMM no longer knows of its block", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.state.Clients = []inventoryClient{nameless}
		r.driveTo(t, restoreUsersStep, phaseUsers)
		_, err := r.db.Exec("DELETE FROM om_write_blocks")
		require.NoError(t, err)
		r.drive(t, models.OmOperationSucceeded)
		assert.Contains(t, warningCodes(r.progress(t).Warnings), "clients_during_restore")
	})

	t.Run("every one counts when the record of the block goes after the comparison", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.state.Clients = []inventoryClient{nameless}
		r.driveTo(t, restoreGuardOffStep, phaseSwitch)
		assert.NotContains(t, warningCodes(r.progress(t).Warnings), "clients_during_restore")
		_, err := r.db.Exec("DELETE FROM om_write_blocks")
		require.NoError(t, err)
		r.drive(t, models.OmOperationSucceeded)
		assert.Contains(t, warningCodes(r.progress(t).Warnings), "clients_during_restore")
	})

	t.Run("PMM forgets its block and stores what it found in one transaction", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		_, err := r.db.Exec(`CREATE FUNCTION check_lift() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM om_restores WHERE operation_id = OLD.operation_id AND progress->>'phase' = 'lifted') THEN
				RAISE EXCEPTION 'the lift was not stored';
			END IF;
			RETURN NULL;
		END $$`)
		require.NoError(t, err)
		_, err = r.db.Exec("CREATE CONSTRAINT TRIGGER lift AFTER DELETE ON om_write_blocks DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_lift()")
		require.NoError(t, err)
		r.drive(t, models.OmOperationSucceeded)
		assert.False(t, r.blocked(t))
	})

	for name, tc := range map[string]struct {
		lifted bool
		want   []string
	}{
		"finds nothing false after PMM's own lift":        {want: []string{"accounts_not_compared"}},
		"keeps the finding after a lift by somebody else": {lifted: true, want: []string{"accounts_not_compared", "clients_during_restore"}},
	} {
		t.Run("a crash right after the lift "+name, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.sim.state.Clients = []inventoryClient{nameless}
			r.driveTo(t, restoreGuardOffStep, phaseSwitch)
			if tc.lifted {
				r.sim.mode = writeBlockModeOff
			}
			r.drive(t, models.OmOperationSucceeded)
			assert.False(t, r.blocked(t))
			_, err := r.db.Exec("UPDATE om_operation_steps SET status = 'running', result = NULL, finished_at = NULL WHERE operation_id = $1 AND step = $2",
				r.op.ID, restoreGuardOffStep)
			require.NoError(t, err)
			_, err = r.db.Exec("UPDATE om_operations SET status = 'running', finished_at = NULL WHERE id = $1", r.op.ID)
			require.NoError(t, err)
			r.drive(t, models.OmOperationSucceeded)
			assert.ElementsMatch(t, tc.want, warningCodes(r.progress(t).Warnings))
		})
	}
}

func TestKeepClients(t *testing.T) {
	p := &restoreProgress{BlockHeld: true}
	for i := range restoreKeptClients {
		p.keepClients([]inventoryClient{{Application: fmt.Sprintf("app-%d", i)}})
	}
	p.keepClients([]inventoryClient{{Application: "one-more"}, {Application: "orders", User: "shop.app"}})
	assert.Len(t, p.Clients, restoreKeptClients)
	assert.Equal(t, []inventoryClient{{Application: "orders", User: "shop.app"}}, p.writers())
	assert.NotContains(t, p.Clients, inventoryClient{Application: "one-more"})
}

func TestJudgeRestore(t *testing.T) {
	const now = int64(1796900000)
	state := func(record *restoreRecord, locks ...restoreLock) *restoreState {
		s := &restoreState{ReadAt: now, Member: "node-a:27018", ClusterTime: now, Commands: []restoreCommand{}, Records: []restoreRecord{}, Locks: locks}
		if locks == nil {
			s.Locks = []restoreLock{}
		}
		if record != nil {
			record.ID, record.Name = "id-1", "r"
			s.Records = append(s.Records, *record)
		}
		return s
	}
	for name, tc := range map[string]struct {
		state   *restoreState
		before  int
		verdict restoreVerdict
		after   int
	}{
		"nothing read":                  {before: 2, verdict: restoreVerdictUnknown},
		"no record":                     {state: state(nil), before: 2, verdict: restoreVerdictUnknown},
		"done":                          {state: state(&restoreRecord{Status: "done"}), verdict: restoreVerdictDone},
		"an error":                      {state: state(&restoreRecord{Status: "error"}), verdict: restoreVerdictFailed},
		"partly done":                   {state: state(&restoreRecord{Status: "partlyDone"}), verdict: restoreVerdictFailed},
		"canceled":                      {state: state(&restoreRecord{Status: "canceled"}), verdict: restoreVerdictFailed},
		"30 seconds old":                {state: state(&restoreRecord{Status: "running", HeartbeatAt: new(now - 30)}), before: 2, verdict: restoreVerdictRunning},
		"31 seconds old":                {state: state(&restoreRecord{Status: "running", HeartbeatAt: new(now - 31)}), before: 2, verdict: restoreVerdictSilent},
		"300 seconds old":               {state: state(&restoreRecord{Status: "running", HeartbeatAt: new(now - 300)}), before: 2, verdict: restoreVerdictSilent},
		"301 seconds old, first":        {state: state(&restoreRecord{Status: "running", HeartbeatAt: new(now - 301)}), verdict: restoreVerdictSilent, after: 1},
		"301 seconds old, third":        {state: state(&restoreRecord{Status: "running", HeartbeatAt: new(now - 301)}), before: 2, verdict: restoreVerdictDead, after: 3},
		"no heartbeat at all":           {state: state(&restoreRecord{Status: "running"}), before: 2, verdict: restoreVerdictSilent},
		"an old record with a new lock": {state: state(&restoreRecord{Status: "running", HeartbeatAt: new(now - 900)}, restoreLock{ID: "id-1", HeartbeatAt: new(now - 5)}), before: 2, verdict: restoreVerdictRunning},
		"a record without its id": {state: &restoreState{
			ReadAt: now, Member: "node-a:27018", ClusterTime: now, Commands: []restoreCommand{{ID: "id-1", Name: "r"}},
			Records: []restoreRecord{{Name: "r", Status: "running", HeartbeatAt: new(now - 900)}}, Locks: []restoreLock{{ID: "id-1", HeartbeatAt: new(now - 5)}},
		}, before: 2, verdict: restoreVerdictRunning},
		"another one's lock": {state: state(&restoreRecord{Status: "running", HeartbeatAt: new(now - 900)}, restoreLock{ID: "id-2", HeartbeatAt: new(now - 5)}), before: 2, verdict: restoreVerdictDead, after: 3},
	} {
		t.Run(name, func(t *testing.T) {
			verdict, after := judgeRestore(tc.state, "r", tc.before)
			assert.Equal(t, tc.verdict, verdict)
			assert.Equal(t, tc.after, after)
		})
	}
}

func TestSettledCommands(t *testing.T) {
	waiting := []restoreCommand{{ID: "a", SentAt: 1000}, {ID: "b", SentAt: 2000}}
	agent := func(started int64) *agentProcess {
		return &agentProcess{Running: true, StartedAt: &started, ReadAt: 5000}
	}
	for name, tc := range map[string]struct {
		agents  []*agentProcess
		settled []string
	}{
		"every agent is younger":                    {agents: []*agentProcess{agent(2061), agent(3000)}, settled: []string{"a", "b"}},
		"one agent started 60 seconds after one":    {agents: []*agentProcess{agent(2060), agent(3000)}, settled: []string{"a"}},
		"one agent is older":                        {agents: []*agentProcess{agent(900), agent(3000)}},
		"a member was not read":                     {agents: []*agentProcess{nil, agent(3000)}},
		"a stopped agent starts after the reading":  {agents: []*agentProcess{{ReadAt: 5000}, agent(3000)}, settled: []string{"a", "b"}},
		"another agent runs on a member":            {agents: []*agentProcess{{Running: true, StartedAt: new(int64(3000)), OtherProcesses: 1, ReadAt: 5000}}},
		"an agent whose start is not known":         {agents: []*agentProcess{{Running: true, ReadAt: 5000}}},
		"no member at all says nothing of an agent": {},
	} {
		t.Run(name, func(t *testing.T) {
			settled, open := settledCommands(waiting, tc.agents)
			assert.Equal(t, tc.settled, settled)
			assert.Len(t, open, len(waiting)-len(settled))
		})
	}
}

func TestRecordedCommands(t *testing.T) {
	state := &restoreState{Commands: []restoreCommand{{ID: "c", HasRecord: true}, {ID: "b"}, {ID: "x"}}}
	assert.Equal(t, []string{"c", "b"}, state.recorded([]string{"b", "a"}), "a is gone from PBM, and x was never recorded")
	state.CommandsTruncated = true
	assert.Equal(t, []string{"c", "b", "a"}, state.recorded([]string{"b", "a"}))
	assert.Equal(t, []restoreCommand{{ID: "x"}}, state.waiting([]string{"b"}))
}

func TestRestoreStateResultDecodes(t *testing.T) {
	var result pbmHostStepResult
	require.NoError(t, json.Unmarshal([]byte(`{"kind": "restore_state", "member": "node-a:27018", "cluster_time": 5, "commands": [], "records": []}`), &result))
	assert.False(t, result.RestoreState.readable(), "locks that were not sent are not no locks")
	require.NoError(t, json.Unmarshal([]byte(`{"kind": "pbm_agent_restart", "running": false, "started_at": null, "read_at": 7}`), &result))
	assert.Equal(t, &agentProcess{ReadAt: 7}, result.AgentProcess)
}

func TestRunRestore(t *testing.T) {
	t.Parallel()
	const current = "2.18.0"
	report := func(change func(*omv1.GetRestoreCheckResponse)) *omv1.GetRestoreCheckResponse {
		r := &omv1.GetRestoreCheckResponse{Restorable: true, Comparison: &omv1.RestoreComparison{
			DatabasesDropped: []*omv1.RestoreDatabase{{Name: "shop", SizeBytes: new(int64(7))}},
		}}
		if change != nil {
			change(r)
		}
		return r
	}
	// checked records a finished check of the backup.
	checked := func(t *testing.T, db *reform.DB, f configureFixture, backupID string, at time.Time, r *omv1.GetRestoreCheckResponse) string {
		t.Helper()
		id := insertReport(t, db, f.clusterID, backupID)
		encoded, err := protojson.Marshal(r)
		require.NoError(t, err)
		_, err = db.Exec("UPDATE om_restore_checks SET report = $1, captured_at = $2 WHERE operation_id = $3", encoded, at, id)
		require.NoError(t, err)
		return id
	}
	run := func(t *testing.T, f configureFixture, backupID, checkID string) (string, error) {
		t.Helper()
		resp, err := f.svc.RunRestore(callerContext(t), &omv1.RunRestoreRequest{BackupId: backupID, CheckOperationId: checkID})
		return resp.GetOperationId(), err
	}

	t.Run("seals what the check showed, and needs a typed confirmation and both locks", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyRestore(t, db, current, current)
		applyBackupSettings(t, db, f.svc.settingsRegistry, models.GlobalSettingTarget(), map[string]string{backupAllowedKey: "false"})
		backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
		checkID := checked(t, db, f, backup.ID, time.Now().UTC(), report(nil))
		operationID, err := run(t, f, backup.ID, checkID)
		require.NoError(t, err)
		op, _, err := getOperation(db.Querier, operationID)
		require.NoError(t, err)
		params := pbmParamsOf(op)
		assert.Equal(t, &restoreRunParams{CheckID: checkID, Databases: []inventoryDatabase{{Name: "shop", Size: new(int64(7))}}}, params.Restore)
		assert.NotEmpty(t, params.AutomationSecretID)
		kind := RestoreRunKind(testBackupSettings(t))
		assert.Equal(t, fmt.Sprintf("RESTORE %s %s", params.ClusterName, operationID[:8]), kind.ConfirmPhrase(op))
		assert.True(t, kind.Confirms(models.OmTriggerUser))
		assert.Equal(t, []LockResource{
			{Kind: "cluster", ID: f.clusterID, Mode: models.OmLockExclusive}, {Kind: "pbm_op", ID: f.clusterID, Mode: models.OmLockExclusive},
		}, kind.LockSet(op))
		resp, err := f.svc.GetRestore(t.Context(), &omv1.GetRestoreRequest{OperationId: operationID})
		require.NoError(t, err)
		assert.Equal(t, omv1.RestoreState_RESTORE_STATE_PLANNED, resp.State)
		_, err = run(t, f, backup.ID, checkID)
		assertStatus(t, err, codes.FailedPrecondition, "cluster "+f.clusterID+" is busy with restore.run operation "+operationID)
	})

	for _, code := range []string{"write_block_unavailable", "write_block_partial", "write_block_unknown", "documents_expire"} {
		t.Run("tells the person who confirms of a "+code, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			f, _ := readyRestore(t, db, current, current)
			backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
			checkID := checked(t, db, f, backup.ID, time.Now().UTC(), report(func(r *omv1.GetRestoreCheckResponse) {
				r.Findings = []*omv1.RestoreFinding{{Code: "clients_connected", Text: "clients"}, {Code: code, Text: "sealed"}}
			}))
			operationID, err := run(t, f, backup.ID, checkID)
			require.NoError(t, err)
			resp, err := f.svc.GetRestore(t.Context(), &omv1.GetRestoreRequest{OperationId: operationID})
			require.NoError(t, err)
			require.Equal(t, []string{"stop_applications", "users_go_back", code}, noticeCodes(resp)[:3])
			assert.Equal(t, "sealed", resp.Notices[2].Text)
		})
	}

	for name, tc := range map[string]struct {
		change func(*omv1.GetRestoreCheckResponse)
		age    time.Duration
		text   string
	}{
		"an old check":           {age: 61 * time.Minute, text: "restore check %s is older than 1 hours; check again"},
		"a check that blocks it": {change: func(r *omv1.GetRestoreCheckResponse) { r.Restorable = false }, text: "restore check %s found something that blocks a restore"},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			t.Parallel()
			db := parallelTestDB(t)
			f, _ := readyRestore(t, db, current, current)
			backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
			checkID := checked(t, db, f, backup.ID, time.Now().UTC().Add(-tc.age), report(tc.change))
			_, err := run(t, f, backup.ID, checkID)
			assertStatus(t, err, codes.FailedPrecondition, fmt.Sprintf(tc.text, checkID))
		})
	}

	t.Run("refuses the check of another backup", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyRestore(t, db, current, current)
		backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
		other := insertSeenBackup(t, db, f.clusterID, "2026-12-10T13:47:28Z", nil)
		checkID := checked(t, db, f, other.ID, time.Now().UTC(), report(nil))
		_, err := run(t, f, backup.ID, checkID)
		assertStatus(t, err, codes.NotFound, "restore check "+checkID+" of the backup was not found")
	})
}

func TestAbandonedRestoreKeepsItsCause(t *testing.T) {
	t.Parallel()
	r := newRestoreRun(t)
	r.sim.answer[pbmHostStepRestoreStart] = simFails(restoreReasonRefused)
	failed := r.drive(t, models.OmOperationFailed)
	require.Equal(t, "restore_refused", failed.GetFailureReason())
	_, err := r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
		OperationId: r.op.ID, Version: failed.Version, ConfirmPhrase: r.phrase(t),
	})
	require.NoError(t, err)
	abandoned := r.operation(t)
	assert.Equal(t, "abandoned", abandoned.Status)
	assert.Equal(t, "restore_refused", abandoned.GetFailureReason())
	assert.Equal(t, failed.GetErrorDetail(), abandoned.GetErrorDetail())
}

func TestAbandonRestoreWriteBlock(t *testing.T) {
	t.Parallel()
	refused := func(r *restoreRunTest) { r.sim.answer[pbmHostStepRestoreStart] = simFails(pbmReasonPbmBusy) }
	endsWith := func(records ...restoreRecord) func(*restoreRunTest) {
		return func(r *restoreRunTest) { r.sim.script = records }
	}
	for name, tc := range map[string]struct {
		fail  func(r *restoreRunTest)
		state models.OmRestoreState
		// earlier says that a restore before this one left the cluster partly restored.
		earlier bool
		allow   *bool
		lifts   bool
		// reason is why the block stays without a wish.
		reason string
	}{
		"not sent":                            {fail: refused, state: models.OmRestorePlanned, lifts: true},
		"not sent, told to keep":              {fail: refused, state: models.OmRestorePlanned, allow: new(false)},
		"not sent, after one that dropped":    {fail: refused, state: models.OmRestorePlanned, earlier: true, reason: blockStaysDataChanged},
		"failed before it dropped":            {fail: endsWith(restoreRecord{Status: pbmRestoreError}), state: models.OmRestoreFailed, lifts: true},
		"failed before it dropped, after one": {fail: endsWith(restoreRecord{Status: pbmRestoreError}), state: models.OmRestoreFailed, earlier: true, reason: blockStaysDataChanged},
		"failed after it dropped": {
			fail: endsWith(restoreRecord{Status: pbmRestoreError, DataDropped: true}), state: models.OmRestoreFailed,
			reason: blockStaysDataChanged,
		},
		"failed after it dropped, told to lift": {
			fail: endsWith(restoreRecord{Status: pbmRestoreError, DataDropped: true}), state: models.OmRestoreFailed, allow: new(true), lifts: true,
		},
		"may go on, though it had not dropped": {
			fail: func(r *restoreRunTest) {
				r.sim.script = []restoreRecord{{Status: "running"}, {Status: "running", HeartbeatAt: new(int64(1))}}
				r.sim.answer[pbmHostStepAgentRestart] = simFails("agent_not_started")
			},
			state: models.OmRestoreUnfenced, reason: blockStaysDataChanged,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			if tc.earlier {
				require.NoError(t, raiseOnCluster(r.db.Querier, r.clusterID, AttentionRestoreIncomplete, time.Now()))
			}
			tc.fail(r)
			failed := r.drive(t, models.OmOperationFailed)
			require.Equal(t, tc.state, r.restore(t).State)
			require.True(t, r.blocked(t))

			var resp *omv1.AbandonOperationResponse
			if tc.allow == nil {
				resp = r.abandonAsShown(t, tc.reason)
			} else {
				var err error
				resp, err = r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
					OperationId: r.op.ID, Version: failed.Version, ConfirmPhrase: r.phrase(t), AllowWrites: tc.allow,
				})
				require.NoError(t, err)
			}
			assert.Equal(t, "abandoned", resp.Operation.Status)
			assert.Equal(t, !tc.lifts, resp.WriteBlockKept)
			restore := r.restore(t)
			assert.Equal(t, tc.earlier || restore.DataDropped || !restore.Settled(), attentionUp(t, r.db, r.clusterID, AttentionRestoreIncomplete))
			// A cluster marked as repaired does not make PMM lift a block that a person kept.
			require.NoError(t, clearOnCluster(r.db.Querier, r.clusterID, AttentionRestoreIncomplete))
			(&ScanScheduler{db: r.db, l: logrus.WithField("test", t.Name())}).reconcileRestores(t.Context())
			lift, err := openAllowWrites(r.db.Querier, r.clusterID)
			require.NoError(t, err)
			assert.Equal(t, lift, resp.AllowWritesOperationId)
			assert.Equal(t, tc.lifts, lift != "")
		})
	}

	for state, marked := range map[models.OmRestoreState]bool{
		models.OmRestorePlanned: false, models.OmRestoreSending: true, models.OmRestoreRunning: true, models.OmRestoreDone: false,
		models.OmRestoreFailed: false, models.OmRestoreLost: false, models.OmRestoreUnfenced: true, models.OmRestoreNotStarted: false,
		models.OmRestoreUnknown: true,
	} {
		t.Run("one that is "+string(state)+" and dropped nothing that PMM saw", func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			refused(r)
			r.drive(t, models.OmOperationFailed)
			_, err := r.db.Exec("UPDATE om_restores SET state = $1", string(state))
			require.NoError(t, err)
			_, err = r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
				OperationId: r.op.ID, Version: r.operation(t).Version, ConfirmPhrase: r.phrase(t), AllowWrites: new(false),
			})
			require.NoError(t, err)
			mark, err := findClusterAttention(r.db.Querier, r.clusterID, AttentionRestoreIncomplete)
			require.NoError(t, err)
			if !marked {
				assert.Nil(t, mark)
				return
			}
			require.NotNil(t, mark)
			assert.True(t, mark.uncertain)
			assert.Nil(t, mark.until)
			assert.True(t, mark.since.Equal(r.operation(t).StartedAt.AsTime()), "a backup taken since the restore began may not be whole")
			phrase, err := markRepairedPhrase(r.db.Querier, r.clusterID)
			require.NoError(t, err)
			assert.Contains(t, phrase, r.op.ID[:8])

			delete(r.sim.answer, pbmHostStepRestoreStart)
			r.another(t)
			r.driveTo(t, restoreUsersStep, phaseUsers)
			mark, err = findClusterAttention(r.db.Querier, r.clusterID, AttentionRestoreIncomplete)
			require.NoError(t, err)
			assert.False(t, mark.uncertain, "PMM saw the next one delete data")
			assert.True(t, r.progress(t).Inherited, "the abandoned one can have taken the logins")
			r.drive(t, models.OmOperationSucceeded)
			assert.False(t, attentionUp(t, r.db, r.clusterID, AttentionRestoreIncomplete))
		})
	}

	t.Run("the mark is not made when the abandon is refused", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		refused(r)
		r.drive(t, models.OmOperationFailed)
		lift, err := r.svc.AllowWrites(callerContext(t), &omv1.AllowWritesRequest{ClusterId: r.clusterID})
		require.NoError(t, err)
		_, err = r.db.Exec("UPDATE om_restores SET state = 'unknown'")
		require.NoError(t, err)
		_, err = r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
			OperationId: r.op.ID, Version: r.operation(t).Version, ConfirmPhrase: r.phrase(t), AllowWrites: new(false),
		})
		assertStatus(t, err, codes.FailedPrecondition, "cluster "+r.clusterID+" is busy with cluster.allow_writes operation "+lift.OperationId)
		assert.False(t, attentionUp(t, r.db, r.clusterID, AttentionRestoreIncomplete))
	})

	t.Run("without a block there is nothing to keep or to lift", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.mode = 2
		r.sim.script = []restoreRecord{{Status: pbmRestoreError, DataDropped: true}}
		r.drive(t, models.OmOperationFailed)
		resp := r.abandonAsShown(t, "")
		assert.Empty(t, resp.AllowWritesOperationId)
		assert.False(t, resp.WriteBlockKept)
	})
}

func TestGetRestoreWhatIsLeftToDo(t *testing.T) {
	t.Parallel()
	get := func(t *testing.T, r *restoreRunTest) *omv1.GetRestoreResponse {
		t.Helper()
		resp, err := r.svc.GetRestore(t.Context(), &omv1.GetRestoreRequest{OperationId: r.op.ID})
		require.NoError(t, err)
		return resp
	}

	t.Run("names its check and follows the write block", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		resp := get(t, r)
		assert.Equal(t, pbmParamsOf(r.op).Restore.CheckID, resp.CheckOperationId)
		assert.Equal(t, omv1.WriteBlockState_WRITE_BLOCK_STATE_OFF, resp.WriteBlock)
		assert.False(t, resp.CanResume)
		assert.Nil(t, resp.SentAt)
		r.driveTo(t, restoreObserveStep, phaseWatch)
		resp = get(t, r)
		assert.Equal(t, omv1.WriteBlockState_WRITE_BLOCK_STATE_ON, resp.WriteBlock)
		require.NotNil(t, resp.SentAt)
		assert.WithinDuration(t, time.Now(), resp.SentAt.AsTime(), time.Minute)
		_, err := r.db.Exec("UPDATE om_write_blocks SET on_since = NULL")
		require.NoError(t, err)
		assert.Equal(t, omv1.WriteBlockState_WRITE_BLOCK_STATE_UNKNOWN, get(t, r).WriteBlock)
	})

	for _, state := range []models.OmRestoreState{
		models.OmRestorePlanned, models.OmRestoreSending, models.OmRestoreRunning, models.OmRestoreDone, models.OmRestoreFailed,
		models.OmRestoreLost, models.OmRestoreUnfenced, models.OmRestoreNotStarted, models.OmRestoreUnknown,
	} {
		t.Run("says of one that is "+string(state)+" what a resume answers", func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.sim.answer[pbmHostStepRestoreStart] = simFails(pbmReasonPbmBusy)
			r.drive(t, models.OmOperationFailed)
			_, err := r.db.Exec("UPDATE om_restores SET state = $1", string(state))
			require.NoError(t, err)
			can := get(t, r).CanResume
			err = r.resume(t)
			switch state {
			case models.OmRestorePlanned, models.OmRestoreNotStarted:
				assert.False(t, can)
				assertStatus(t, err, codes.FailedPrecondition, "restore "+r.op.ID+" never started and cannot be resumed; restore again, or abandon it")
			case models.OmRestoreFailed, models.OmRestoreLost:
				assert.False(t, can)
				assertStatus(t, err, codes.FailedPrecondition, "restore "+r.op.ID+" ended and cannot go on; restore again, or abandon it")
			default:
				assert.True(t, can)
				require.NoError(t, err)
				assert.False(t, get(t, r).CanResume, "it runs again")
			}
		})
	}

	for _, state := range []models.OmRestoreState{
		models.OmRestorePlanned, models.OmRestoreSending, models.OmRestoreRunning, models.OmRestoreDone, models.OmRestoreFailed,
		models.OmRestoreLost, models.OmRestoreUnfenced, models.OmRestoreNotStarted, models.OmRestoreUnknown,
	} {
		for _, dropped := range []bool{false, true} {
			t.Run(fmt.Sprintf("says of one that is %s whether an abandon allows writes, data dropped %t", state, dropped), func(t *testing.T) {
				t.Parallel()
				r := newRestoreRun(t)
				r.sim.answer[pbmHostStepRestoreStart] = simFails(pbmReasonPbmBusy)
				r.drive(t, models.OmOperationFailed)
				_, err := r.db.Exec("UPDATE om_restores SET state = $1, data_dropped = $2", string(state), dropped)
				require.NoError(t, err)
				reason := blockStaysDataChanged
				if !dropped && slices.Contains([]models.OmRestoreState{
					models.OmRestorePlanned, models.OmRestoreFailed, models.OmRestoreLost, models.OmRestoreNotStarted,
				}, state) {
					reason = ""
				}
				r.abandonAsShown(t, reason)
			})
		}
	}

	t.Run("stays readable after its end, also once a newer one replaced it", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		script := r.sim.script
		r.sim.script = []restoreRecord{{Status: pbmRestoreError, DataDropped: true}}
		r.drive(t, models.OmOperationFailed)
		first := *r
		r.sim.script, r.sim.name = script, ""
		r.another(t)
		r.drive(t, models.OmOperationSucceeded)
		last := get(t, r)
		assert.Equal(t, omv1.RestoreState_RESTORE_STATE_DONE, last.State)
		assert.NotNil(t, last.Comparison)
		assert.Len(t, last.Databases, len(r.sim.inventory.Databases))
		assert.False(t, last.CanResume || last.CanRestoreAgain || last.AbandonAllowsWrites)

		replaced := get(t, &first)
		assert.Equal(t, omv1.RestoreState_RESTORE_STATE_FAILED, replaced.State)
		assert.True(t, replaced.DataDropped)
		assert.False(t, replaced.CanResume || replaced.CanRestoreAgain || replaced.AbandonAllowsWrites)

		resp, err := r.svc.ListOperations(t.Context(), &omv1.ListOperationsRequest{ClusterId: &r.clusterID})
		require.NoError(t, err)
		newest := slices.IndexFunc(resp.Operations, func(op *omv1.Operation) bool { return op.Kind == restoreRunKind && op.StartedAt != nil })
		require.GreaterOrEqual(t, newest, 0)
		assert.Equal(t, r.op.ID, resp.Operations[newest].Id, "the newest that began is the one to show")
	})

	t.Run("cannot be resumed while a lift of the block is open", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.script = []restoreRecord{{Status: "running"}, {Status: "running", HeartbeatAt: new(int64(1))}}
		r.sim.answer[pbmHostStepAgentRestart] = simFails("agent_not_started")
		r.drive(t, models.OmOperationFailed)
		assert.True(t, get(t, r).CanResume)
		_, err := r.svc.AllowWrites(callerContext(t), &omv1.AllowWritesRequest{ClusterId: r.clusterID})
		require.NoError(t, err)
		assert.False(t, get(t, r).CanResume)
	})
}

func TestRestoreAgain(t *testing.T) {
	t.Parallel()
	// failedOnce is a restore that failed after it dropped data, and hosts on which the next one goes well.
	failedOnce := func(t *testing.T) (*restoreRunTest, string) {
		t.Helper()
		r := newRestoreRun(t)
		script := r.sim.script
		r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}, {Status: pbmRestoreError, DataDropped: true}}
		r.drive(t, models.OmOperationFailed)
		r.sim.script, r.sim.name = script, ""
		return r, r.op.ID
	}
	statusOf := func(t *testing.T, r *restoreRunTest, id string) *models.OmOperation {
		t.Helper()
		op, _, err := getOperation(r.db.Querier, id)
		require.NoError(t, err)
		return op
	}

	t.Run("takes over the locks, the write block and the monitoring", func(t *testing.T) {
		t.Parallel()
		r, first := failedOnce(t)
		resp, err := r.svc.GetRestore(t.Context(), &omv1.GetRestoreRequest{OperationId: first})
		require.NoError(t, err)
		assert.True(t, resp.CanRestoreAgain)
		r.another(t)
		r.driveTo(t, restoreObserveStep, phaseWatch)
		old := statusOf(t, r, first)
		assert.Equal(t, models.OmOperationAbandoned, old.Status)
		assert.Equal(t, &r.op.ID, old.SupersededBy)
		assert.Equal(t, 0, heldLocks(t, r.db, first))
		assert.Equal(t, 2, heldLocks(t, r.db, r.op.ID))
		block, err := findWriteBlock(r.db.Querier, r.clusterID)
		require.NoError(t, err)
		assert.Equal(t, r.op.ID, block.OperationID)
		(&ScanScheduler{db: r.db, l: logrus.WithField("test", t.Name())}).reconcileRestores(t.Context())
		assert.True(t, r.agentIsOff(t), "the first restore's monitoring stays off for the second")
		assert.True(t, attentionUp(t, r.db, r.clusterID, AttentionRestoreIncomplete))

		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, 1, r.sim.count(pbmHostStepWriteBlock, writeBlockOn), "the block stayed on in between")
		assert.False(t, r.blocked(t))
		assert.Equal(t, writeBlockModeOff, r.sim.mode)
		assert.False(t, r.agentIsOff(t))
		assert.False(t, attentionUp(t, r.db, r.clusterID, AttentionRestoreIncomplete))
		assert.True(t, operationFailedResolved(t, r.db, r.clusterID))
	})

	t.Run("brings back who could log in before the failed one", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		script := r.sim.script
		r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}, {Status: pbmRestoreError, DataDropped: true}}
		r.sim.answer[pbmHostStepUsersUpsert] = simFails(restoreReasonUsersNotRestored)
		r.drive(t, models.OmOperationFailed)
		delete(r.sim.answer, pbmHostStepUsersUpsert)
		r.sim.script, r.sim.name = script, ""
		r.another(t)
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, []string{r.agentID}, r.progress(t).LoggedIn)
		assert.Contains(t, r.sim.written, "pmm_monitor")
	})

	t.Run("warns of an abandoned one that may still run until another one is done", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		warned := func() bool {
			resp, err := r.svc.GetRestoreCheck(t.Context(), &omv1.GetRestoreCheckRequest{OperationId: r.op.ID})
			require.NoError(t, err)
			return slices.ContainsFunc(resp.Findings, func(finding *omv1.RestoreFinding) bool {
				return finding.Code == "earlier_restore_unsettled" && !finding.Blocking
			})
		}
		r.sim.answer[pbmHostStepRestoreStart] = func(extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			r.sim.state.Locks = append(r.sim.state.Locks, restoreLock{ID: "command-9", Type: pbmLockRestore})
			return simEnds(hostStepObserveFailed, pbmReasonStepLost, nil)
		}
		r.driveTo(t, restoreStartStep, phaseLookup)
		failed := r.failsLate(t)
		require.Equal(t, "start_unknown", failed.GetFailureReason())
		assert.False(t, warned())
		_, err := r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
			OperationId: r.op.ID, Version: failed.Version, ConfirmPhrase: r.phrase(t), AllowWrites: new(false),
		})
		require.NoError(t, err)
		delete(r.sim.answer, pbmHostStepRestoreStart)
		r.sim.state.Locks = []restoreLock{}
		script := slices.Clone(r.sim.script)
		r.another(t)
		r.drive(t, models.OmOperationSucceeded)
		assert.True(t, warned())
		r.sim.script, r.sim.name = script, ""
		r.another(t)
		r.drive(t, models.OmOperationSucceeded)
		assert.False(t, warned())
	})

	unfenced := func(r *restoreRunTest) {
		r.sim.script = []restoreRecord{{Status: "running"}, {Status: "running", HeartbeatAt: new(int64(1))}}
		r.sim.answer[pbmHostStepAgentRestart] = simFails("agent_not_started")
	}
	dropped := func(r *restoreRunTest) { r.sim.script = []restoreRecord{{Status: pbmRestoreError, DataDropped: true}} }
	notSent := func(r *restoreRunTest) { r.sim.answer[pbmHostStepRestoreStart] = simFails(pbmReasonPbmBusy) }
	for name, tc := range map[string]struct {
		first func(r *restoreRunTest)
		state models.OmRestoreState
		// replaced says that the next restore closes the failed one, which nobody abandoned.
		replaced bool
		allow    *bool
		// stays is why the block of the next one, which is not sent, waits for a person.
		stays string
	}{
		"one that may go on":                              {first: unfenced, state: models.OmRestoreUnfenced, stays: blockStaysEarlierRuns},
		"one that may go on, whose block a person lifted": {first: unfenced, state: models.OmRestoreUnfenced, allow: new(true), stays: blockStaysEarlierRuns},
		"one that dropped data":                           {first: dropped, state: models.OmRestoreFailed, stays: blockStaysKept},
		"one that dropped data and is replaced":           {first: dropped, state: models.OmRestoreFailed, replaced: true, stays: blockStaysKept},
		"one that was not sent, told to keep":             {first: notSent, state: models.OmRestorePlanned, allow: new(false), stays: blockStaysKept},
		"one that was not sent and is replaced":           {first: notSent, state: models.OmRestorePlanned, replaced: true},
	} {
		t.Run("a restore that is not sent has the block of "+name, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			facts := &fakeFactReader{facts: map[string]map[string]any{}}
			scheduler := (&ScanScheduler{db: r.db, l: logrus.WithField("test", t.Name())}).WithReader(facts)
			reconcile := func() string {
				facts.facts[r.clusterID] = map[string]any{
					factPbmClusterWriteBlockMode: float64(r.sim.mode), factPbmClusterAttemptedAt: time.Now().UTC().Format(time.RFC3339Nano),
				}
				scheduler.reconcileWriteBlocks(t.Context())
				scheduler.reconcileRestores(t.Context())
				lift, err := openAllowWrites(r.db.Querier, r.clusterID)
				require.NoError(t, err)
				return lift
			}
			abandon := func(allow *bool) *omv1.AbandonOperationResponse {
				resp, err := r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
					OperationId: r.op.ID, Version: r.operation(t).Version, ConfirmPhrase: r.phrase(t), AllowWrites: allow,
				})
				require.NoError(t, err)
				return resp
			}
			lifted := func() {
				for range 10 {
					r.runner.Tick(t.Context())
				}
				require.False(t, r.blocked(t))
				require.Equal(t, writeBlockModeOff, r.sim.mode)
			}
			tc.first(r)
			r.drive(t, models.OmOperationFailed)
			require.Equal(t, tc.state, r.restore(t).State)
			if !tc.replaced {
				kept := abandon(tc.allow).WriteBlockKept
				assert.Equal(t, tc.allow == nil || !*tc.allow, kept)
				if !kept {
					lifted()
				}
			}
			clear(r.sim.answer)
			notSent(r)
			r.sim.state.Commands, r.sim.state.Records, r.sim.name = []restoreCommand{}, []restoreRecord{}, ""
			r.another(t)
			assert.Equal(t, "pbm_busy", r.drive(t, models.OmOperationFailed).GetFailureReason())
			// The cluster is marked as repaired.
			require.NoError(t, clearOnCluster(r.db.Querier, r.clusterID, AttentionRestoreIncomplete))
			if tc.stays == "" {
				assert.NotEmpty(t, reconcile())
				r.abandonAsShown(t, "")
				return
			}
			assert.Empty(t, reconcile())
			assert.True(t, attentionUp(t, r.db, r.clusterID, AttentionWritesBlocked))
			r.abandonAsShown(t, tc.stays)
			assert.Empty(t, reconcile())
			assert.True(t, r.blocked(t))

			assert.Equal(t, tc.stays == blockStaysEarlierRuns, r.allowWrites(t).RestoreMayBeWriting)
			lifted()
			assert.False(t, attentionUp(t, r.db, r.clusterID, AttentionWritesBlocked))
		})
	}

	t.Run("keeps the record of its block while the switch of the one before can still arrive", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepWriteBlock] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			if req.Params.Action == writeBlockOn {
				return simEnds(hostStepObserveFailed, writeBlockReasonFailed, nil)
			}
			return nil
		}
		r.drive(t, models.OmOperationFailed)
		clear(r.sim.answer)
		r.another(t)
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, writeBlockModeOff, r.sim.mode)
		block, err := findWriteBlock(r.db.Querier, r.clusterID)
		require.NoError(t, err)
		require.NotNil(t, block)
		assert.Equal(t, r.op.ID, block.OperationID)
		assert.Nil(t, block.OnSince)

		facts := &fakeFactReader{facts: map[string]map[string]any{}}
		scheduler := (&ScanScheduler{db: r.db, l: logrus.WithField("test", t.Name())}).WithReader(facts)
		read := func(mode int, at time.Time) {
			facts.facts[r.clusterID] = map[string]any{
				factPbmClusterWriteBlockMode: float64(mode), factPbmClusterAttemptedAt: at.UTC().Format(time.RFC3339Nano),
			}
			scheduler.reconcileWriteBlocks(t.Context())
		}
		read(writeBlockModeOff, time.Now().Add(19*time.Minute))
		assert.True(t, r.blocked(t))
		assert.False(t, attentionUp(t, r.db, r.clusterID, AttentionWritesBlocked))
		read(2, time.Now().Add(19*time.Minute))
		assert.True(t, attentionUp(t, r.db, r.clusterID, AttentionWritesBlocked), "the switch arrived late")
		read(writeBlockModeOff, time.Now().Add(21*time.Minute))
		assert.False(t, r.blocked(t))
		assert.False(t, attentionUp(t, r.db, r.clusterID, AttentionWritesBlocked))
	})

	t.Run("restores that switch the block on well do not wait any longer for the switch of an earlier one", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		noAnswer := func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			if req.Params.Action == writeBlockOn {
				return simEnds(hostStepObserveFailed, writeBlockReasonFailed, nil)
			}
			return nil
		}
		r.sim.answer[pbmHostStepWriteBlock] = noAnswer
		r.drive(t, models.OmOperationFailed)
		ended := time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Microsecond)
		_, err := r.db.Exec("UPDATE om_operation_steps SET finished_at = $1 WHERE operation_id = $2", ended, r.op.ID)
		require.NoError(t, err)
		clear(r.sim.answer)
		until := ended.Add(20 * time.Minute)
		for range 2 {
			r.another(t)
			r.drive(t, models.OmOperationSucceeded)
			assert.True(t, r.blocked(t))
			assert.Equal(t, until, r.progress(t).LateSwitchUntil.UTC())
		}
		settles := func(at time.Time) bool {
			err := r.db.InTransaction(func(tx *reform.TX) error {
				block, err := findWriteBlock(tx.Querier, r.clusterID)
				require.NoError(t, err)
				return settleIntendedBlock(tx, block, at, false)
			})
			require.NoError(t, err)
			return !r.blocked(t)
		}
		assert.False(t, settles(until.Add(-time.Second)))
		require.NoError(t, r.db.InTransaction(func(tx *reform.TX) error {
			block, err := findWriteBlock(tx.Querier, r.clusterID)
			require.NoError(t, err)
			settled, err := writeBlockSettled(tx, block)
			require.NoError(t, err)
			assert.Equal(t, until, settled.UTC())
			return nil
		}))

		r.sim.answer[pbmHostStepWriteBlock] = noAnswer
		r.another(t)
		r.drive(t, models.OmOperationFailed)
		clear(r.sim.answer)
		assert.False(t, settles(until.Add(time.Second)), "its own switch got no answer")
		r.another(t)
		assert.False(t, settles(until.Add(time.Second)))
		r.drive(t, models.OmOperationSucceeded)
		again := r.progress(t).LateSwitchUntil
		assert.WithinDuration(t, time.Now().Add(20*time.Minute), *again, time.Minute)
		assert.False(t, settles(again.Add(-time.Second)))
		assert.True(t, settles(again.Add(time.Second)))
	})

	t.Run("a switch that is sent again waits for the first one", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.driveTo(t, restoreGuardOnStep, phaseSwitch)
		assert.Nil(t, r.progress(t).LateSwitchUntil)
		_, err := r.db.Exec("UPDATE om_restores SET progress = progress || '{\"attempt\": \"another\"}'")
		require.NoError(t, err)
		r.drive(t, models.OmOperationSucceeded)
		assert.WithinDuration(t, time.Now().Add(20*time.Minute), *r.progress(t).LateSwitchUntil, time.Minute)
		assert.True(t, r.blocked(t))
	})

	switchFails := func(times int) func(extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
		return func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			if req.Params.Action != writeBlockOn || times == 0 {
				return nil
			}
			times--
			return simEnds(hostStepObserveFailed, pbmReasonStepLost, nil)
		}
	}
	scan := func(t *testing.T, r *restoreRunTest, mode int, at time.Time) {
		t.Helper()
		facts := &fakeFactReader{facts: map[string]map[string]any{r.clusterID: {
			factPbmClusterWriteBlockMode: float64(mode), factPbmClusterAttemptedAt: at.UTC().Format(time.RFC3339Nano),
		}}}
		(&ScanScheduler{db: r.db, l: logrus.WithField("test", t.Name())}).WithReader(facts).reconcileWriteBlocks(t.Context())
	}
	// waits says that the block is off, that its record stays for a switch that can still arrive, and until when.
	waits := func(t *testing.T, r *restoreRunTest) {
		t.Helper()
		assert.Equal(t, writeBlockModeOff, r.sim.mode)
		block, err := findWriteBlock(r.db.Querier, r.clusterID)
		require.NoError(t, err)
		require.NotNil(t, block)
		assert.Nil(t, block.OnSince)
		scan(t, r, writeBlockModeOff, time.Now().Add(19*time.Minute))
		assert.True(t, r.blocked(t))
		scan(t, r, 2, time.Now().Add(19*time.Minute))
		assert.True(t, attentionUp(t, r.db, r.clusterID, AttentionWritesBlocked), "the switch arrived late")
		scan(t, r, writeBlockModeOff, time.Now().Add(21*time.Minute))
		assert.False(t, r.blocked(t))
	}

	t.Run("a switch that worked only when it was sent again leaves the record for the lost one", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepWriteBlock] = switchFails(1)
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, 2, r.sim.count(pbmHostStepWriteBlock, writeBlockOn))
		waits(t, r)
	})

	t.Run("a block that one of several lost switches turned on leaves the record for the others when it is lifted", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepWriteBlock] = switchFails(-1)
		r.drive(t, models.OmOperationFailed)
		require.Greater(t, r.sim.count(pbmHostStepWriteBlock, writeBlockOn), 1)
		r.sim.mode = 2
		scan(t, r, 2, time.Now().Add(time.Second))
		require.True(t, attentionUp(t, r.db, r.clusterID, AttentionWritesBlocked))
		_, err := r.db.Exec("UPDATE om_write_blocks SET on_since = now()")
		require.NoError(t, err)
		r.allowWrites(t)
		waits(t, r)
	})

	for name, seen := range map[string]bool{"by the next restore": false, "by a scan first": true} {
		t.Run("a block found on "+name+" does not settle the switch of a second restore", func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			r.sim.answer[pbmHostStepWriteBlock] = switchFails(-1)
			r.drive(t, models.OmOperationFailed)
			_, err := r.db.Exec("UPDATE om_operation_steps SET finished_at = finished_at - interval '10 minutes' WHERE operation_id = $1", r.op.ID)
			require.NoError(t, err)
			r.another(t)
			r.drive(t, models.OmOperationFailed)
			clear(r.sim.answer)
			r.sim.mode = 2
			if seen {
				scan(t, r, 2, time.Now().Add(time.Second))
				require.True(t, attentionUp(t, r.db, r.clusterID, AttentionWritesBlocked))
			}
			r.another(t)
			r.drive(t, models.OmOperationSucceeded)
			waits(t, r)
		})
	}

	t.Run("a block that a restore finds on after its own lost switches keeps its record", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepWriteBlock] = switchFails(-1)
		r.driveTo(t, restoreGuardOnStep, phaseSwitch)
		_, err := r.db.Exec("UPDATE om_restores SET progress = progress || '{\"attempt\": \"another\"}'")
		require.NoError(t, err)
		clear(r.sim.answer)
		clear(r.sim.outcomes)
		r.sim.mode = 2
		sent := r.sim.count(pbmHostStepWriteBlock, writeBlockOn)
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, sent, r.sim.count(pbmHostStepWriteBlock, writeBlockOn))
		waits(t, r)
	})

	t.Run("a block whose only switch was answered goes with its lift", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.drive(t, models.OmOperationSucceeded)
		assert.Equal(t, 1, r.sim.count(pbmHostStepWriteBlock, writeBlockOn))
		assert.False(t, r.blocked(t))
	})

	for name, late := range map[string]bool{"goes": false, "stays for a late switch": true} {
		t.Run("a block that a person lifted is not kept any more when its record "+name, func(t *testing.T) {
			t.Parallel()
			r := newRestoreRun(t)
			if late {
				r.sim.answer[pbmHostStepWriteBlock] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
					if req.Params.Action == writeBlockOn {
						return simEnds(hostStepObserveFailed, writeBlockReasonFailed, nil)
					}
					return nil
				}
			}
			notSent(r)
			failed := r.drive(t, models.OmOperationFailed)
			_, err := r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
				OperationId: r.op.ID, Version: failed.Version, ConfirmPhrase: r.phrase(t), AllowWrites: new(false),
			})
			require.NoError(t, err)
			delete(r.sim.answer, pbmHostStepWriteBlock)
			r.another(t)
			r.drive(t, models.OmOperationFailed)
			require.True(t, r.progress(t).KeepBlock)

			assert.False(t, r.allowWrites(t).RestoreMayBeWriting)
			assert.False(t, r.progress(t).KeepBlock)
			assert.Equal(t, late, r.blocked(t))
			r.another(t)
			r.drive(t, models.OmOperationFailed)
			assert.Equal(t, 2, r.sim.mode)
			(&ScanScheduler{db: r.db, l: logrus.WithField("test", t.Name())}).reconcileRestores(t.Context())
			lift, err := openAllowWrites(r.db.Querier, r.clusterID)
			require.NoError(t, err)
			assert.Empty(t, lift, "PMM waits a while after a lift")
			r.abandonAsShown(t, "")
		})
	}

	t.Run("a block that never was seen on is not kept any more once a person lifted it", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepWriteBlock] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			if req.Params.Action == writeBlockOn {
				return simEnds(hostStepObserveFailed, writeBlockReasonFailed, nil)
			}
			return nil
		}
		failed := r.drive(t, models.OmOperationFailed)
		_, err := r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
			OperationId: r.op.ID, Version: failed.Version, ConfirmPhrase: r.phrase(t), AllowWrites: new(false),
		})
		require.NoError(t, err)
		require.True(t, r.progress(t).KeepBlock)
		r.allowWrites(t)
		assert.True(t, r.blocked(t))
		assert.False(t, r.progress(t).KeepBlock)
	})

	t.Run("a restore that succeeds lets a kept block go", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		notSent(r)
		failed := r.drive(t, models.OmOperationFailed)
		_, err := r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
			OperationId: r.op.ID, Version: failed.Version, ConfirmPhrase: r.phrase(t), AllowWrites: new(false),
		})
		require.NoError(t, err)
		clear(r.sim.answer)
		r.another(t)
		r.driveTo(t, restoreObserveStep, phaseWatch)
		require.True(t, r.progress(t).KeepBlock)
		r.drive(t, models.OmOperationSucceeded)
		assert.False(t, r.progress(t).KeepBlock)
		assert.False(t, r.blocked(t))
	})

	t.Run("sees on the block that the one before never saw on", func(t *testing.T) {
		t.Parallel()
		r, _ := failedOnce(t)
		_, err := r.db.Exec("UPDATE om_write_blocks SET on_since = NULL")
		require.NoError(t, err)
		r.another(t)
		r.driveTo(t, restoreStartStep, phaseRead)
		block, err := findWriteBlock(r.db.Querier, r.clusterID)
		require.NoError(t, err)
		require.NotNil(t, block.OnSince)
		assert.WithinDuration(t, time.Now(), *block.OnSince, time.Minute)
		assert.Equal(t, 1, r.sim.count(pbmHostStepWriteBlock, writeBlockOn))
		r.drive(t, models.OmOperationSucceeded)
		assert.False(t, r.blocked(t))
	})

	t.Run("a block whose stay cannot be stored is an error", func(t *testing.T) {
		t.Parallel()
		r, first := failedOnce(t)
		_, err := r.db.Exec("ALTER TABLE om_restores ADD CONSTRAINT test_no_keep CHECK (progress->'keep_block' IS NULL)")
		require.NoError(t, err)
		refusal := `pq: new row for relation "om_restores" violates check constraint "test_no_keep" (23514)`
		err = r.db.InTransaction(func(tx *reform.TX) error {
			_, _, err := settleAbandonedRestore(tx, r.op, nil)
			return err
		})
		require.EqualError(t, err, "failed to record that the write block of restore "+first+" stays: "+refusal)
		r.another(t)
		err = r.db.InTransaction(func(tx *reform.TX) error { return takeOverWriteBlock(tx, r.clusterID, r.op.ID, []string{first}) })
		require.EqualError(t, err, "failed to take over whether the write block of restore "+first+" stays: "+refusal)
	})

	t.Run("other work that holds the cluster refuses it although a restore failed", func(t *testing.T) {
		t.Parallel()
		r, first := failedOnce(t)
		backup, err := models.FindOmBackupByID(r.db.Querier, pbmParamsOf(r.op).Check.BackupID)
		require.NoError(t, err)
		refused := func() error {
			return r.db.InTransaction(func(tx *reform.TX) error { return refuseUnrestorable(tx, backup) })
		}
		require.NoError(t, refused(), "its own locks do not count")
		other := insertPbmOp(t, r.db, r.pbmCluster, uninstallKind, models.OmOperationRunning)
		_, err = r.db.Exec("UPDATE om_locks SET operation_id = $1 WHERE operation_id = $2", other.ID, first)
		require.NoError(t, err)
		assertStatus(t, refused(), codes.FailedPrecondition, "cluster "+r.clusterID+" is busy with operation "+other.ID)
	})

	t.Run("brings back who could log in before one that was abandoned", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		script := r.sim.script
		r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}, {Status: pbmRestoreError, DataDropped: true}}
		r.sim.answer[pbmHostStepUsersUpsert] = simFails(restoreReasonUsersNotRestored)
		failed := r.drive(t, models.OmOperationFailed)
		_, err := r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
			OperationId: r.op.ID, Version: failed.Version, ConfirmPhrase: r.phrase(t), AllowWrites: new(false),
		})
		require.NoError(t, err)
		delete(r.sim.answer, pbmHostStepUsersUpsert)
		r.sim.script, r.sim.name = script, ""
		r.another(t)
		r.drive(t, models.OmOperationSucceeded)
		assert.Contains(t, r.sim.written, "pmm_monitor")

		r.sim.script, r.sim.name, r.sim.written = script, "", nil
		r.another(t)
		r.drive(t, models.OmOperationSucceeded)
		assert.False(t, r.progress(t).Inherited, "one that succeeded leaves nothing to take over")
	})

	t.Run("warns of names at risk as well", func(t *testing.T) {
		t.Parallel()
		r, _ := failedOnce(t)
		_, err := r.db.Exec(`UPDATE om_backup_manifests SET namespaces_at_risk = '["shop.a"]'`)
		require.NoError(t, err)
		r.another(t)
		r.drive(t, models.OmOperationSucceeded)
		assert.Contains(t, warningCodes(r.progress(t).Warnings), restoreWarningUnconfirmed)
	})

	t.Run("brings back the password from before the first, not the backup's", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		current := r.monitorWith(t, "pmm_monitor", "current-secret")
		right := "current-secret"
		r.sim.answer[pbmHostStepUserLogin] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			return simLogin(req, *req.Secret == right, true)
		}
		script := r.sim.script
		r.sim.script = []restoreRecord{{Status: "running", DataDropped: true}, {Status: pbmRestoreError, DataDropped: true}}
		r.drive(t, models.OmOperationFailed)
		assert.Equal(t, []string{current}, r.progress(t).LoggedIn)
		// The first restore brought back the password of the backup.
		right = "monitor-secret"
		r.sim.script, r.sim.name = script, ""
		r.another(t)
		r.drive(t, models.OmOperationSucceeded)
		assert.True(t, r.progress(t).Inherited)
		assert.Equal(t, []string{current}, r.progress(t).LoggedIn)
		var secrets []string
		for _, req := range r.sim.requests {
			if req.StepKind == pbmHostStepUsersUpsert && req.Params.Username == "pmm_monitor" {
				secrets = append(secrets, *req.Secret)
			}
		}
		assert.Equal(t, []string{"current-secret"}, secrets)
	})

	t.Run("does not count a login from before one whose cluster was repaired since", func(t *testing.T) {
		t.Parallel()
		r, _ := failedOnce(t)
		require.NoError(t, r.db.InTransaction(func(tx *reform.TX) error {
			return clearOnCluster(tx.Querier, r.clusterID, AttentionRestoreIncomplete)
		}))
		r.another(t)
		r.drive(t, models.OmOperationSucceeded)
		assert.False(t, r.progress(t).Inherited)
	})

	t.Run("does not count a login from before one that dropped nothing", func(t *testing.T) {
		t.Parallel()
		r := newRestoreRun(t)
		r.sim.answer[pbmHostStepRestoreStart] = simFails(pbmReasonPbmBusy)
		r.drive(t, models.OmOperationFailed)
		delete(r.sim.answer, pbmHostStepRestoreStart)
		r.sim.answer[pbmHostStepUserLogin] = func(req extensionsPbmHostStepRequest) *extensionsPbmHostStepObservation {
			return simLogin(req, false, true)
		}
		r.another(t)
		r.drive(t, models.OmOperationSucceeded)
		assert.Empty(t, r.progress(t).LoggedIn)
		assert.Equal(t, []string{automationUsername}, r.sim.written)
	})

	t.Run("the failed one stays as it is until the new one starts", func(t *testing.T) {
		t.Parallel()
		r, first := failedOnce(t)
		old := statusOf(t, r, first)
		r.another(t)
		for range 3 {
			r.runner.Tick(t.Context())
		}
		require.Equal(t, string(models.OmOperationAwaitingConfirmation), r.operation(t).Status)
		assert.Equal(t, 2, heldLocks(t, r.db, first))
		_, err := r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
			OperationId: first, Version: old.Version, ConfirmPhrase: old.ConfirmPhrase,
		})
		assertStatus(t, err, codes.FailedPrecondition, "cluster "+r.clusterID+" is busy with restore.run operation "+r.op.ID)

		stale := func(*reform.TX) (bool, error) { return true, nil }
		second := statusOf(t, r, r.op.ID)
		outcome, err := startGate(t.Context(), r.db, second, second.Status, second.Version, nil, RestoreRunKind(testBackupSettings(t)), nil, stale)
		require.NoError(t, err)
		assert.Equal(t, StartStaleInput, outcome)
		assert.Equal(t, models.OmOperationFailed, statusOf(t, r, first).Status, "a start that is not made takes nothing over")
		assert.Equal(t, 2, heldLocks(t, r.db, first))
		assert.Equal(t, 0, heldLocks(t, r.db, r.op.ID))

		_, err = r.svc.CancelOperation(t.Context(), &omv1.CancelOperationRequest{OperationId: r.op.ID, Version: r.operation(t).Version})
		require.NoError(t, err)
		_, err = r.svc.AbandonOperation(t.Context(), &omv1.AbandonOperationRequest{
			OperationId: first, Version: old.Version, ConfirmPhrase: old.ConfirmPhrase,
		})
		require.NoError(t, err)
	})

	t.Run("is refused while the failed one may still write", func(t *testing.T) {
		t.Parallel()
		r, first := failedOnce(t)
		_, err := r.db.Exec("UPDATE om_restores SET state = 'unfenced' WHERE operation_id = $1", first)
		require.NoError(t, err)
		text := "restore " + first + " on cluster " + r.clusterID + " may still run; resume it, or abandon it, first"
		backup := r.record(t, testBackupName)
		err = r.db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error { return refuseUnrestorable(tx, backup) })
		assertStatus(t, err, codes.FailedPrecondition, text)
		r.another(t)
		for range 3 {
			r.runner.Tick(t.Context())
		}
		_, err = r.svc.ConfirmOperation(t.Context(), &omv1.ConfirmOperationRequest{
			OperationId: r.op.ID, Version: r.operation(t).Version, ConfirmPhrase: r.phrase(t),
		})
		assertStatus(t, err, codes.FailedPrecondition, text)
		assert.Equal(t, models.OmOperationFailed, statusOf(t, r, first).Status)
	})

	t.Run("a check after a failed restore takes no lock", func(t *testing.T) {
		t.Parallel()
		db := parallelTestDB(t)
		f, _ := readyRestore(t, db, "2.18.0", "2.18.0")
		backup := insertSeenBackup(t, db, f.clusterID, testBackupName, nil)
		restore := insertPbmOp(t, db, f.pbmCluster, restoreRunKind, models.OmOperationFailed)
		blockWrites(t, db, f.clusterID, restore.ID, time.Now())
		require.NoError(t, acquireLocks(db.Querier, restore.ID, RestoreRunKind(testBackupSettings(t)).LockSet(restore)))
		operationID, err := f.checkRestore(t, backup.ID)
		require.NoError(t, err)
		op, _, err := getOperation(db.Querier, operationID)
		require.NoError(t, err)
		assert.Empty(t, RestoreCheckKind().LockSet(op))
	})
}

func TestStorableUser(t *testing.T) {
	for name, tc := range map[string]struct {
		user     restoredUser
		storable bool
	}{
		"plain":                         {user: restoredUser{name: "pmm", password: "p"}, storable: true},
		"the longest":                   {user: restoredUser{name: strings.Repeat("ż", 512), password: strings.Repeat("ż", 1024)}, storable: true},
		"a name too long":               {user: restoredUser{name: strings.Repeat("n", 513), password: "p"}},
		"a password too long":           {user: restoredUser{name: "pmm", password: strings.Repeat("p", 1025)}},
		"no name":                       {user: restoredUser{password: "p"}},
		"no password":                   {user: restoredUser{name: "pmm"}},
		"a control character":           {user: restoredUser{name: "pmm", password: "p\x1f"}},
		"a delete character":            {user: restoredUser{name: "pmm", password: "p\x7f"}},
		"the first upper control":       {user: restoredUser{name: "pmm", password: "p\u0080"}},
		"the last upper control":        {user: restoredUser{name: "pmm", password: "p\u009f"}},
		"after the upper controls":      {user: restoredUser{name: "pmm", password: "p\u00a0"}, storable: true},
		"a name with an upper control":  {user: restoredUser{name: "pmm\u0080", password: "p"}, storable: true},
		"a name with a control":         {user: restoredUser{name: "pmm\n", password: "p"}},
		"bytes that are not characters": {user: restoredUser{name: "pmm", password: "p\xff"}},
	} {
		t.Run(name, func(t *testing.T) { assert.Equal(t, tc.storable, storableUser(tc.user)) })
	}
}

func TestRestoreAgainAdvice(t *testing.T) {
	const abandon = "Abandon this restore first, as PMM does not install PBM or apply backup settings while it is open. Then solve that and restore again"
	for _, finding := range []string{
		"not_configured", "storage_not_initialized", "storage_differs", "pbm_too_old", "pbm_versions_differ",
		"pbm_resync_stalled", "pbm_delete_stalled", "pbm_restore_stalled", "pbm_operation_stalled",
	} {
		assert.Equal(t, "the cluster or the backup is not ready for a restore (member_down, "+finding+"), so nothing was changed; the restore's check "+
			"says more. "+abandon, restoreReasonDetail(restoreReadyStep, pbmStepRef{Reason: "restore_not_ready", Names: []string{"member_down", finding}}))
	}
	assert.Equal(t, "the cluster or the backup is not ready for a restore (member_down, pbm_busy), so nothing was changed; the restore's check "+
		"says more. Restore again once that is solved",
		restoreReasonDetail(restoreReadyStep, pbmStepRef{Reason: "restore_not_ready", Names: []string{"member_down", "pbm_busy"}}))
	assert.Equal(t, "PBM on the cluster has no storage configured, so the restore was not started; nothing was restored. "+abandon,
		restoreReasonDetail(restoreStartStep, pbmStepRef{Reason: "not_configured"}))
}
