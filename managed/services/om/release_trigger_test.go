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
	db := lockTestDB(t)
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

func TestTriggerReleaseRefusesANonManagedCluster(t *testing.T) {
	db := lockTestDB(t)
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
	db := lockTestDB(t)
	svc := releaseService(t, db)
	fixture := newManagedCluster(t, db, models.OmClusterImported)

	first, err := svc.TriggerRelease(t.Context(), &omv1.TriggerReleaseRequest{ClusterId: fixture.clusterID})
	require.NoError(t, err)
	second, err := svc.TriggerRelease(t.Context(), &omv1.TriggerReleaseRequest{ClusterId: fixture.clusterID})
	require.NoError(t, err)
	assert.Equal(t, first.OperationId, second.OperationId, "a repeated release returns the open operation")
}
