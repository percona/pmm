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
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

func projectInstallOp(t *testing.T, db *reform.DB, projectID, nodeID string) *models.OmOperation {
	t.Helper()
	params, err := json.Marshal(installParams{
		NodeIDs:   []string{nodeID},
		Hosts:     map[string]string{nodeID: "exec-" + nodeID},
		ProjectID: projectID,
	})
	require.NoError(t, err)
	op := &models.OmOperation{
		ID: uuid.New().String(), Kind: installKind, KindVersion: 1,
		Status: models.OmOperationChecking, Version: 1, ParamsRevision: 1,
		Trigger: models.OmTriggerUser, Principal: []byte(`{}`), Params: params, ErrorFields: []byte("{}"),
	}
	require.NoError(t, db.Insert(op))
	return op
}

func clusterProjectID(t *testing.T, db *reform.DB, op *models.OmOperation) string {
	t.Helper()
	require.NoError(t, db.InTransactionContext(t.Context(), nil, func(tx *reform.TX) error {
		return installOnEnterRunning(tx, op)
	}))
	record, err := db.FindByPrimaryKeyFrom(models.OmClusterTable, installRecordID(op.ID, "cluster"))
	require.NoError(t, err)
	return record.(*models.OmCluster).ProjectID
}

func TestInstallPlacesClusterInChosenProject(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	project, err := models.CreateOmProject(db.Querier, "prod-east", nil)
	require.NoError(t, err)
	op := projectInstallOp(t, db, project.ID, "node-a")

	assert.Equal(t, project.ID, clusterProjectID(t, db, op))
}

func TestInstallDefaultsToDefaultProject(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	op := checkingInstallOp(t, db, "node-a")

	assert.Equal(t, models.DefaultOmProjectID, clusterProjectID(t, db, op))
}

func TestRefuseUnknownProject(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	s := &Service{db: db}
	project, err := models.CreateOmProject(db.Querier, "prod-west", nil)
	require.NoError(t, err)

	assert.NoError(t, s.refuseUnknownProject(t.Context(), ""), "empty means the default project")
	assert.NoError(t, s.refuseUnknownProject(t.Context(), project.ID), "a live project is accepted")

	err = s.refuseUnknownProject(t.Context(), uuid.New().String())
	assert.Equal(t, codes.InvalidArgument, status.Code(err), "an unknown project is refused")

	require.NoError(t, models.DeleteOmProject(db.Querier, project.ID))
	err = s.refuseUnknownProject(t.Context(), project.ID)
	assert.Equal(t, codes.InvalidArgument, status.Code(err), "a removed project is refused")
}
