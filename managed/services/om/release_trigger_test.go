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
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

func releaseService(t *testing.T, db *reform.DB) *Service {
	t.Helper()
	return &Service{db: db, l: logrus.WithField("test", t.Name())}
}

func TestTriggerReleaseSealsAManagedCluster(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	svc := releaseService(t, db)
	fixture := newManagedCluster(t, db, models.OmClusterImported)

	resp, err := svc.TriggerRelease(t.Context(), &omv1.TriggerReleaseRequest{ClusterId: fixture.clusterID})
	require.NoError(t, err)
	require.NotEmpty(t, resp.OperationId)

	op, _, err := getOperation(db.Querier, resp.OperationId)
	require.NoError(t, err)
	assert.Equal(t, releaseKind, op.Kind)
	assert.Equal(t, models.OmOperationChecking, op.Status)
	require.NotNil(t, op.ClusterID)
	assert.Equal(t, fixture.clusterID, *op.ClusterID)

	params := releaseParamsOf(op)
	assert.Equal(t, fixture.clusterID, params.ClusterID)
	assert.Equal(t, fixture.replicaSetID, params.ReplicaSetID)
	assert.Equal(t, "rs0", params.ReplicaSetName)
	assert.Equal(t, string(models.OmClusterImported), params.Origin)
	assert.Equal(t, automationUsername, params.AutomationUsername)
	assert.Equal(t, fixture.secretID, params.AutomationSecretID)
	assert.Equal(t, fixture.itemID, params.AutomationItemID)
	assert.Len(t, params.Members, 2, "both data-bearing members are sealed as drop-user targets")
}

func TestTriggerReleaseRefusesDuringPbmWork(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	svc := releaseService(t, db)
	fixture := newManagedCluster(t, db, models.OmClusterImported)
	opID := insertPbmOperation(t, db, fixture.clusterID, pbmUninstallKind, models.OmOperationRunning)

	_, err := svc.TriggerRelease(t.Context(), &omv1.TriggerReleaseRequest{ClusterId: fixture.clusterID})
	require.Error(t, err)
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	assert.Equal(t, "cluster "+fixture.clusterID+" is busy with pbm.uninstall operation "+opID, status.Convert(err).Message())
}

func TestConfirmReleaseRefusesDuringPbmWork(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	reg := NewOperationRegistry()
	require.NoError(t, reg.Register(ReleaseKind(&Service{db: db})))
	svc := &Service{db: db, l: logrus.WithField("test", t.Name()), operationRegistry: reg}
	fixture := newManagedCluster(t, db, models.OmClusterImported)
	op := insertReleaseOp(t, db, models.OmClusterImported, fixture.clusterID)
	digest := "sha256:reviewed"
	_, err := db.Exec("UPDATE om_operations SET status = $1, report_digest = $2, deadline_at = now() - interval '1 hour' WHERE id = $3",
		models.OmOperationAwaitingConfirmation, digest, op.ID)
	require.NoError(t, err)
	pbmOpID := insertPbmOperation(t, db, fixture.clusterID, pbmInstallKind, models.OmOperationChecking)

	_, err = svc.ConfirmOperation(t.Context(), &omv1.ConfirmOperationRequest{OperationId: op.ID, Version: 1})
	require.Error(t, err)
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	assert.Equal(t, "cluster "+fixture.clusterID+" is busy with pbm.install operation "+pbmOpID, status.Convert(err).Message())

	stored, _, err := getOperation(db.Querier, op.ID)
	require.NoError(t, err)
	assert.Equal(t, models.OmOperationAwaitingConfirmation, stored.Status, "the release waits for a later confirm")
	assert.Equal(t, 0, heldLocks(t, db, op.ID))

	_, err = db.Exec("UPDATE om_operations SET status = $1 WHERE id = $2", models.OmOperationSucceeded, pbmOpID)
	require.NoError(t, err)
	resp, err := svc.ConfirmOperation(t.Context(), &omv1.ConfirmOperationRequest{OperationId: op.ID, Version: 1})
	require.NoError(t, err)
	assert.Equal(t, string(models.OmOperationRunning), resp.Operation.Status)
	var deadline time.Time
	require.NoError(t, db.QueryRow("SELECT deadline_at FROM om_operations WHERE id = $1", op.ID).Scan(&deadline))
	assert.WithinDuration(t, time.Now().Add(releaseDeadline), deadline, time.Minute, "a late confirm gets the whole deadline")
}

func TestTriggerReleaseRefusesANonManagedCluster(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	svc := releaseService(t, db)

	insert := func(kind models.OmClusterKind, st models.OmClusterStatus) string {
		id := uuid.New().String()
		require.NoError(t, db.Insert(&models.OmCluster{
			ID: id, Name: "rs0", Kind: kind, Origin: models.OmClusterImported, Status: st, CreatedBy: "t",
		}))
		return id
	}

	for _, tc := range []struct {
		name   string
		kind   models.OmClusterKind
		status models.OmClusterStatus
	}{
		{"monitored", models.OmClusterReplicaSet, models.OmClusterMonitored},
		{"importing", models.OmClusterReplicaSet, models.OmClusterImporting},
		{"sharded", models.OmClusterSharded, models.OmClusterManaged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := insert(tc.kind, tc.status)
			_, err := svc.TriggerRelease(t.Context(), &omv1.TriggerReleaseRequest{ClusterId: id})
			require.Error(t, err)
			assert.Equal(t, codes.FailedPrecondition, status.Code(err))
		})
	}

	t.Run("missing", func(t *testing.T) {
		_, err := svc.TriggerRelease(t.Context(), &omv1.TriggerReleaseRequest{ClusterId: uuid.New().String()})
		require.Error(t, err)
		assert.Equal(t, codes.NotFound, status.Code(err))
	})

	t.Run("non-uuid id", func(t *testing.T) {
		_, err := svc.TriggerRelease(t.Context(), &omv1.TriggerReleaseRequest{ClusterId: "not-a-uuid"})
		require.Error(t, err)
		assert.Equal(t, codes.NotFound, status.Code(err))
	})
}

func TestTriggerReleaseIsIdempotent(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	svc := releaseService(t, db)
	fixture := newManagedCluster(t, db, models.OmClusterImported)

	first, err := svc.TriggerRelease(t.Context(), &omv1.TriggerReleaseRequest{ClusterId: fixture.clusterID})
	require.NoError(t, err)
	second, err := svc.TriggerRelease(t.Context(), &omv1.TriggerReleaseRequest{ClusterId: fixture.clusterID})
	require.NoError(t, err)
	assert.Equal(t, first.OperationId, second.OperationId, "a repeated release returns the open operation")
}
