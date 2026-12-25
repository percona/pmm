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

package agents

import (
	"context"
	"database/sql/driver"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	agentv1 "github.com/percona/pmm/api/agent/v1"
	backuppb "github.com/percona/pmm/api/backup/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/agents/channel"
	"github.com/percona/pmm/managed/utils/encryption"
	"github.com/percona/pmm/utils/logger"
)

func rowValues(t *testing.T, r reform.Record) []driver.Value {
	t.Helper()
	values := make([]driver.Value, 0, len(r.Values()))
	for _, v := range r.Values() {
		dv, err := driver.DefaultParameterConverter.ConvertValue(v)
		require.NoError(t, err)
		values = append(values, dv)
	}
	return values
}

func TestHandleJobResultMongoDBBackupFolderUpdateError(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = mock.ExpectClose()
		assert.NoError(t, sqlDB.Close())
	})
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	job := &models.Job{
		ID:   "job-id",
		Type: models.MongoDBBackupJob,
		Data: &models.JobData{MongoDBBackup: &models.MongoDBBackupJobData{ArtifactID: "artifact-id"}},
	}
	artifact := &models.Artifact{
		ID:   "artifact-id",
		Name: "artifact-name",
		Mode: models.PITR,
		Type: models.OnDemandArtifactType,
	}

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .+ FROM "jobs" WHERE .+ LIMIT 1`).
		WithArgs(job.ID).
		WillReturnRows(sqlmock.NewRows(models.JobTable.Columns()).AddRow(rowValues(t, job)...))
	mock.ExpectQuery(`SELECT .+ FROM "artifacts" WHERE .+ LIMIT 1`).
		WithArgs(artifact.ID).
		WillReturnRows(sqlmock.NewRows(models.ArtifactTable.Columns()).AddRow(rowValues(t, artifact)...))
	mock.ExpectExec(`UPDATE "artifacts"`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT .+ FROM "artifacts" WHERE .+ LIMIT 1`).
		WithArgs(artifact.ID).
		WillReturnError(errors.New("connection reset"))
	mock.ExpectRollback()

	s := NewJobsService(db, nil, nil)
	s.handleJobResult(t.Context(), logrus.WithField("test", t.Name()), &agentv1.JobResult{
		JobId:  job.ID,
		Result: &agentv1.JobResult_MongodbBackup{MongodbBackup: &agentv1.JobResult_MongoDBBackup{}},
	})

	require.NoError(t, mock.ExpectationsWereMet())
}

type silentStream struct {
	closed chan struct{}
}

func (s *silentStream) Send(*agentv1.ServerMessage) error {
	return nil
}

func (s *silentStream) Recv() (*agentv1.AgentMessage, error) {
	<-s.closed
	return nil, io.EOF
}

func TestStopJobHonorsContext(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = mock.ExpectClose()
		assert.NoError(t, sqlDB.Close())
	})
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	job := &models.Job{ID: "job-id", PMMAgentID: testAgentID}
	mock.ExpectQuery(`SELECT .+ FROM "jobs" WHERE .+ LIMIT 1`).
		WithArgs(job.ID).
		WillReturnRows(sqlmock.NewRows(models.JobTable.Columns()).AddRow(rowValues(t, job)...))

	stream := &silentStream{closed: make(chan struct{})}
	t.Cleanup(func() { close(stream.closed) })
	conn := newTestConn()
	conn.channel = channel.New(logger.Set(t.Context(), t.Name()), stream)
	r := newTestRegistry()
	r.agents[testAgentID] = conn

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- NewJobsService(db, r, nil).StopJob(ctx, job.ID)
	}()

	select {
	case err = <-errCh:
		require.ErrorIs(t, err, context.DeadlineExceeded)
	case <-time.After(5 * time.Second):
		t.Fatal("StopJob did not return after its context expired")
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

func agentRowValues(t *testing.T, a *models.Agent) []driver.Value {
	t.Helper()
	values := make([]driver.Value, 0, len(a.Values()))
	for _, v := range a.Values() {
		dv, err := driver.DefaultParameterConverter.ConvertValue(v)
		if errors.Is(err, encryption.ErrEncryptionNotInitialized) {
			dv, err = nil, nil
		}
		require.NoError(t, err)
		values = append(values, dv)
	}
	return values
}

type replyingStream struct {
	mu       sync.Mutex
	services []agentv1.StartActionRequest_RestartSystemServiceParams_SystemService
	pending  chan uint32
	closed   chan struct{}
}

func (s *replyingStream) Send(msg *agentv1.ServerMessage) error {
	s.mu.Lock()
	s.services = append(s.services, msg.GetStartAction().GetRestartSysServiceParams().GetSystemService())
	s.mu.Unlock()
	s.pending <- msg.Id
	return nil
}

func (s *replyingStream) Recv() (*agentv1.AgentMessage, error) {
	select {
	case id := <-s.pending:
		time.Sleep(50 * time.Millisecond)
		return &agentv1.AgentMessage{
			Id:      id,
			Payload: &agentv1.AgentMessage_StartAction{StartAction: &agentv1.StartActionResponse{}},
		}, nil
	case <-s.closed:
		return nil, io.EOF
	}
}

func TestRunMongoPostRestoreIgnoresCancellation(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = mock.ExpectClose()
		assert.NoError(t, sqlDB.Close())
	})
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	service := &models.Service{ServiceID: "service-id", ServiceType: models.MongoDBServiceType, Cluster: "rs0"}
	exporter := &models.Agent{AgentID: "exporter-id", AgentType: models.MongoDBExporterType, PMMAgentID: new(testAgentID)}
	pmmAgent := &models.Agent{AgentID: testAgentID, AgentType: models.PMMAgentType}

	serviceRows := func() *sqlmock.Rows {
		return sqlmock.NewRows(models.ServiceTable.Columns()).AddRow(rowValues(t, service)...)
	}
	mock.ExpectQuery(`SELECT .+ FROM "services" WHERE .+ LIMIT 1`).WithArgs(service.ServiceID).WillReturnRows(serviceRows())
	mock.ExpectQuery(`SELECT .+ FROM "services" WHERE service_type = .+ AND cluster = `).
		WithArgs(models.MongoDBServiceType, service.Cluster).
		WillReturnRows(serviceRows())
	mock.ExpectQuery(`SELECT .+ FROM "services" WHERE service_id = `).WithArgs(service.ServiceID).WillReturnRows(serviceRows())
	mock.ExpectQuery(`SELECT .+ FROM "agents" WHERE service_id = `).
		WithArgs(service.ServiceID).
		WillReturnRows(sqlmock.NewRows(models.AgentTable.Columns()).AddRow(agentRowValues(t, exporter)...))
	mock.ExpectQuery(`SELECT .+ FROM "agents" WHERE agent_id IN `).
		WillReturnRows(sqlmock.NewRows(models.AgentTable.Columns()).AddRow(agentRowValues(t, pmmAgent)...))
	for range 2 {
		mock.ExpectQuery(`INSERT INTO "action_results"`).
			WithArgs(sqlmock.AnyArg(), testAgentID, false, "", "", sqlmock.AnyArg(), sqlmock.AnyArg()).
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("action-id"))
	}

	stream := &replyingStream{pending: make(chan uint32, 2), closed: make(chan struct{})}
	t.Cleanup(func() { close(stream.closed) })
	conn := newTestConn()
	conn.channel = channel.New(logger.Set(t.Context(), t.Name()), stream)
	r := newTestRegistry()
	r.agents[testAgentID] = conn

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err = NewJobsService(db, r, nil).runMongoPostRestore(ctx, db.Querier, service.ServiceID)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	stream.mu.Lock()
	defer stream.mu.Unlock()
	assert.Equal(t, []agentv1.StartActionRequest_RestartSystemServiceParams_SystemService{
		agentv1.StartActionRequest_RestartSystemServiceParams_SYSTEM_SERVICE_MONGOD,
		agentv1.StartActionRequest_RestartSystemServiceParams_SYSTEM_SERVICE_PBM_AGENT,
	}, stream.services)
}

func TestArtifactMetadataFromProto(t *testing.T) {
	t.Run("all fields are filled", func(t *testing.T) {
		protoMetadata := backuppb.Metadata{
			FileList:           []*backuppb.File{{Name: "dir1", IsDirectory: true}, {Name: "file1"}, {Name: "file2"}},
			RestoreTo:          &timestamppb.Timestamp{Seconds: 123, Nanos: 456},
			BackupToolMetadata: &backuppb.Metadata_PbmMetadata{PbmMetadata: &backuppb.PbmMetadata{Name: "some name"}},
		}

		expected := &models.Metadata{
			FileList:       []models.File{{Name: "dir1", IsDirectory: true}, {Name: "file1"}, {Name: "file2"}},
			RestoreTo:      new(time.Unix(123, 456).UTC()),
			BackupToolData: &models.BackupToolData{PbmMetadata: &models.PbmMetadata{Name: "some name"}},
		}

		actual := artifactMetadataFromProto(&protoMetadata)
		assert.Equal(t, expected, actual)
	})

	t.Run("some fields are empty", func(t *testing.T) {
		protoMetadata := backuppb.Metadata{
			FileList: []*backuppb.File{{Name: "dir1", IsDirectory: true}, {Name: "file1"}, {Name: "file2"}},
		}

		expected := &models.Metadata{
			FileList: []models.File{{Name: "dir1", IsDirectory: true}, {Name: "file1"}, {Name: "file2"}},
		}

		actual := artifactMetadataFromProto(&protoMetadata)
		assert.Equal(t, expected, actual)
	})

	t.Run("argument is nil", func(t *testing.T) {
		var protoMetadata *backuppb.Metadata
		var expected *models.Metadata

		actual := artifactMetadataFromProto(protoMetadata)
		assert.Equal(t, expected, actual)
	})
}
