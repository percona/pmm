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
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

const scanMemberPort = uint16(27017)

func scanMember(t *testing.T, db *reform.DB, clusterID, serviceID string) string {
	t.Helper()
	nodeID := uuid.New().String()
	_, err := db.Exec(
		"INSERT INTO nodes (node_id, node_type, node_name, distro, node_model, az, address, created_at, updated_at) "+
			"VALUES ($1, 'generic', $2, '', '', '', '', now(), now())",
		nodeID, "node-"+serviceID)
	require.NoError(t, err)
	_, err = db.Exec(
		"INSERT INTO services (service_id, service_type, service_name, node_id, address, port, environment, cluster, replication_set, external_group, created_at, updated_at) "+
			"VALUES ($1, 'mongodb', $2, $3, $4, $5, '', '', '', '', now(), now())",
		serviceID, "svc-"+serviceID, nodeID, "host-"+serviceID, scanMemberPort)
	require.NoError(t, err)
	replicaSet := &models.OmReplicaSet{
		ID: uuid.New().String(), ClusterID: clusterID, Name: "rs-" + serviceID, Role: models.OmReplicaSetRolePlain,
	}
	require.NoError(t, db.Insert(replicaSet))
	rsMemberID := int32(1)
	member := &models.OmClusterMember{
		ID: uuid.New().String(), ClusterID: clusterID, ReplicaSetRef: &replicaSet.ID, Process: models.OmMemberMongod,
		Host: "host-" + serviceID, RSMemberID: &rsMemberID, State: models.OmMemberAccepted,
		NodeID: &nodeID, ServiceID: &serviceID, AddedByOperation: lockOperation(t, db.Querier, clusterID),
	}
	require.NoError(t, db.Insert(member))
	return member.ID
}

// The requester fulfils both the paced check scans and the scheduler's per-cluster seam.
var (
	_ checkScanRequester   = (*inventoryScanRequester)(nil)
	_ clusterScanRequester = (*inventoryScanRequester)(nil)
	_ ScanRequester        = (*checkScans)(nil)
)

func scanRequesterFor(t *testing.T, db *reform.DB, handler http.HandlerFunc) *inventoryScanRequester {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := &extensionsClient{baseURL: server.URL, token: "test-token", http: server.Client()}
	return newInventoryScanRequester(db, logrus.WithField("test", t.Name()), client)
}

// insertClusterlessOperation stores a checking operation with no cluster, which a non-install profile reads
// as having no members to scan.
func insertClusterlessOperation(t *testing.T, db *reform.DB) *models.OmOperation {
	t.Helper()
	op := &models.OmOperation{
		ID: uuid.New().String(), Kind: "import", KindVersion: 1,
		Status: models.OmOperationChecking, Version: 1, ParamsRevision: 1,
		Trigger: models.OmTriggerUser, Principal: []byte(`{}`), Params: []byte(`{}`), ErrorFields: []byte("{}"),
	}
	require.NoError(t, db.Insert(op))
	return op
}

func TestRequestScanPostsOperationRequest(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	op := insertClusterlessOperation(t, db)

	var gotPath, gotMethod string
	var gotBody scanRequest
	requester := scanRequesterFor(t, db, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		w.WriteHeader(http.StatusNoContent)
	})

	_, err := requester.requestCheckScan(op.ID, scanProfileImportCheck, op.ID+":3")
	require.NoError(t, err)
	assert.Equal(t, http.MethodPost, gotMethod)
	assert.Equal(t, "/api/apps/om_inventory/scans", gotPath)
	assert.Equal(t, scanProfileImportCheck, gotBody.Profile)
	assert.Equal(t, op.ID+":3", gotBody.IdempotencyKey)
	assert.Equal(t, op.ID, gotBody.OperationID)
	assert.Empty(t, gotBody.ClusterID)
	assert.Empty(t, gotBody.Subjects)
	assert.NotNil(t, gotBody.Subjects, "subjects must be a list on the wire, never null: SEP rejects null with a 422")
}

func TestRequestScanPostsInstallNodeSubjects(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	params, err := json.Marshal(installParams{
		NodeIDs: []string{"node-a", "node-b"},
		Hosts:   map[string]string{"node-a": "exec-a", "node-b": "exec-b"},
	})
	require.NoError(t, err)
	op := &models.OmOperation{
		ID: uuid.New().String(), Kind: installKind, KindVersion: 1,
		Status: models.OmOperationChecking, Version: 1, ParamsRevision: 1,
		Trigger: models.OmTriggerUser, Principal: []byte(`{}`), Params: params, ErrorFields: []byte("{}"),
	}
	require.NoError(t, db.Insert(op))

	var gotBody scanRequest
	requester := scanRequesterFor(t, db, func(w http.ResponseWriter, r *http.Request) {
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		w.WriteHeader(http.StatusNoContent)
	})

	_, err = requester.requestCheckScan(op.ID, scanProfileInstallCheck, op.ID+":1")
	require.NoError(t, err)
	assert.Equal(t, scanProfileInstallCheck, gotBody.Profile)
	assert.Equal(t, op.ID, gotBody.OperationID)
	require.Len(t, gotBody.Subjects, 2)
	byKey := make(map[string]string, 2)
	for _, subject := range gotBody.Subjects {
		assert.Equal(t, subjectKindInstallNode, subject.SubjectKind)
		byKey[subject.SubjectKey] = subject.Host
	}
	assert.Equal(t, map[string]string{"node-a": "exec-a", "node-b": "exec-b"}, byKey)
}

func TestRequestClusterScanPostsMemberSubjects(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	memberA := scanMember(t, db, clusterID, uuid.New().String())
	memberB := scanMember(t, db, clusterID, uuid.New().String())

	var gotBody scanRequest
	requester := scanRequesterFor(t, db, func(w http.ResponseWriter, r *http.Request) {
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		w.WriteHeader(http.StatusNoContent)
	})

	err := requester.RequestClusterScan(t.Context(), clusterID, scanProfileManaged, clusterID+":managed:42", "")
	require.NoError(t, err)
	assert.Equal(t, scanProfileManaged, gotBody.Profile)
	assert.Equal(t, clusterID, gotBody.ClusterID)
	assert.Empty(t, gotBody.OperationID)
	require.Len(t, gotBody.Subjects, 2)
	keys := []string{gotBody.Subjects[0].SubjectKey, gotBody.Subjects[1].SubjectKey}
	assert.ElementsMatch(t, []string{memberA, memberB}, keys)
	for _, subject := range gotBody.Subjects {
		assert.Equal(t, subjectKindMember, subject.SubjectKind)
		assert.NotEmpty(t, subject.Host)
		assert.NotEmpty(t, subject.ServiceID)
		require.NotNil(t, subject.Port)
		assert.Equal(t, scanMemberPort, *subject.Port)
	}
}

func TestRequestClusterScanPrependsPbmReaderSubject(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	memberA := scanMember(t, db, clusterID, uuid.New().String())

	var gotBody scanRequest
	requester := scanRequesterFor(t, db, func(w http.ResponseWriter, r *http.Request) {
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		w.WriteHeader(http.StatusNoContent)
	})

	err := requester.RequestClusterScan(t.Context(), clusterID, scanProfileManaged, clusterID+":managed:42", "reader-host")
	require.NoError(t, err)
	require.Len(t, gotBody.Subjects, 2)
	cluster := gotBody.Subjects[0]
	assert.Equal(t, subjectKindCluster, cluster.SubjectKind)
	assert.Equal(t, clusterID, cluster.SubjectKey)
	assert.Equal(t, "reader-host", cluster.Host)
	assert.Equal(t, subjectKindMember, gotBody.Subjects[1].SubjectKind)
	assert.Equal(t, memberA, gotBody.Subjects[1].SubjectKey)
}

func TestRequestScanSurfacesAnExtensionsFailure(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	op := insertClusterlessOperation(t, db)
	requester := scanRequesterFor(t, db, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})

	_, err := requester.requestCheckScan(op.ID, scanProfileManaged, op.ID+":1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "managed")
}

// scanRunAnswer writes om_inventory's answer for a run: the fields its accepted and detail shapes share, and a field
// pmm-managed does not read.
func scanRunAnswer(t *testing.T, w http.ResponseWriter, code int, runID, state string) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, err := w.Write([]byte(`{"run_id": "` + runID + `", "status": "` + state + `", "started_at": "2026-12-22T10:00:01.123456Z", "scope": null}`))
	assert.NoError(t, err)
}

func TestRequestCheckScanReturnsTheRun(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	op := insertClusterlessOperation(t, db)
	runID := uuid.New().String()
	requester := scanRequesterFor(t, db, func(w http.ResponseWriter, _ *http.Request) {
		scanRunAnswer(t, w, http.StatusAccepted, runID, "partial")
	})

	run, err := requester.requestCheckScan(op.ID, scanProfileImportCheck, op.ID+":3")
	require.NoError(t, err)
	assert.Equal(t, runID, run.RunID)
	assert.Equal(t, scanRunPartial, run.Status)
}

func TestStartClusterScanReturnsTheRun(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	runID := uuid.New().String()

	var gotMethod, gotPath string
	var gotBody scanRequest
	requester := scanRequesterFor(t, db, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		scanRunAnswer(t, w, http.StatusAccepted, runID, "running")
	})

	run, err := requester.startClusterScan(t.Context(), clusterID, scanProfileManaged, "op-1/refresh/1/0", "")
	require.NoError(t, err)
	assert.Equal(t, http.MethodPost, gotMethod)
	assert.Equal(t, "/api/apps/om_inventory/scans", gotPath)
	assert.Equal(t, "op-1/refresh/1/0", gotBody.IdempotencyKey)
	assert.Equal(t, clusterID, gotBody.ClusterID)
	assert.Equal(t, runID, run.RunID)
	assert.Equal(t, scanRunRunning, run.Status)
	assert.Equal(t, "2026-12-22T10:00:01.123456Z", run.StartedAt.Format(time.RFC3339Nano),
		"a zero start would count every earlier reading as collected since the scan")
}

func TestStartClusterScanSurfacesARefusal(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	requester := scanRequesterFor(t, db, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, err := w.Write([]byte(`{"detail": "Could not queue the scan: PMM Extensions' task queue is not answering"}`))
		assert.NoError(t, err)
	})

	run, err := requester.startClusterScan(t.Context(), clusterID, scanProfileManaged, "op-1/refresh/1/0", "")
	assert.Nil(t, run)
	assert.EqualError(t, err, "failed to request managed scan: rpc error: code = Unavailable desc = "+
		"Could not queue the scan: PMM Extensions' task queue is not answering")
}

func TestGetScanRunReadsTheRun(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	runID := uuid.New().String()

	var gotMethod, gotPath string
	requester := scanRequesterFor(t, db, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		scanRunAnswer(t, w, http.StatusOK, runID, "partial")
	})

	run, err := requester.getScanRun(t.Context(), runID)
	require.NoError(t, err)
	assert.Equal(t, http.MethodGet, gotMethod)
	assert.Equal(t, "/api/apps/om_inventory/runs/"+runID, gotPath)
	assert.Equal(t, runID, run.RunID)
	assert.Equal(t, scanRunPartial, run.Status)
	assert.Equal(t, "2026-12-22T10:00:01.123456Z", run.StartedAt.Format(time.RFC3339Nano))
}

func TestGetScanRunSurfacesAMissingRun(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	runID := uuid.New().String()
	requester := scanRequesterFor(t, db, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, err := w.Write([]byte(`{"detail": "Scan ` + runID + ` not found"}`))
		assert.NoError(t, err)
	})

	run, err := requester.getScanRun(t.Context(), runID)
	assert.Nil(t, run)
	assert.EqualError(t, err, "failed to read scan run "+runID+": rpc error: code = NotFound desc = Scan "+runID+" not found")
}

func TestStartPbmScanReadsTheBackupStateAlone(t *testing.T) {
	t.Parallel()
	db := parallelTestDB(t)
	clusterID := lockCluster(t, db.Querier)
	scanMember(t, db, clusterID, uuid.New().String())

	var got scanRequest
	requester := scanRequesterFor(t, db, func(w http.ResponseWriter, r *http.Request) {
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		_, _ = w.Write([]byte(`{"run_id": "scan-1", "status": "running", "started_at": "2026-12-29T10:00:00Z"}`))
	})
	run, err := requester.startPbmScan(t.Context(), clusterID, "op-1/refresh/1", "reader-host")
	require.NoError(t, err)
	assert.Equal(t, &scanRun{RunID: "scan-1", Status: scanRunRunning, StartedAt: time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)}, run)
	assert.Equal(t, scanRequest{
		Profile: scanProfileManaged, IdempotencyKey: "op-1/refresh/1", ClusterID: clusterID,
		Subjects: []scanSubject{{SubjectKind: subjectKindCluster, SubjectKey: clusterID, Host: "reader-host"}},
	}, got, "no member is scanned")

	refusing := scanRequesterFor(t, db, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	_, err = refusing.startPbmScan(t.Context(), clusterID, "op-1/refresh/1", "reader-host")
	require.Error(t, err)
}
