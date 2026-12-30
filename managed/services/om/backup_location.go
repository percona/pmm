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
	"fmt"
	"path"
	"strings"

	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// pbmReasonLocationShared is why settings are refused that would put a cluster's backups where another's are.
const pbmReasonLocationShared = "storage_path_shared"

// backupLocationsLockID is the advisory lock key of the storage locations of all clusters.
const backupLocationsLockID = 0x424b4c4f

// backupLocation is where a cluster keeps, kept or is about to keep its backups.
type backupLocation struct {
	clusterID     string
	clusterName   string
	clusterStatus models.OmClusterStatus
	storage       map[string]any
}

// lockBackupLocations serializes, until the transaction ends, the choice of storage locations across clusters.
func lockBackupLocations(q *reform.Querier) error {
	_, err := q.Exec("SELECT pg_advisory_xact_lock($1)", backupLocationsLockID)
	if err != nil {
		return fmt.Errorf("failed to lock the backup storage locations: %w", err)
	}
	return nil
}

// configureMayHaveReached is the condition that a configure o has an apply, step $2, that may have reached PBM.
const configureMayHaveReached = `EXISTS (SELECT 1 FROM om_operation_steps p WHERE p.operation_id = o.id AND p.step = $2
  AND (p.result->>'submission_id' <> '' OR p.result->>'may_have_reached' = 'true' OR p.result->>'send_lost' = 'true'))`

// noConfigureSince is the condition that no configure, kind $1, of its cluster succeeded since a configure o.
const noConfigureSince = `NOT EXISTS (SELECT 1 FROM om_operations n
  WHERE n.cluster_id = o.cluster_id AND n.kind = $1 AND n.status = 'succeeded' AND n.created_at >= o.created_at)`

// backupLocationsQuery reads every storage a cluster ever had applied, and those of configures that are open or may have
// reached PBM; a cluster in $3 narrows both to what PBM on it can work on: its current storage and the configures since.
const backupLocationsQuery = `
SELECT c.id, c.name, c.status, s.document #> '{backup,config,document,storage}'
FROM om_clusters c JOIN om_cluster_states s ON s.cluster_id = c.id
WHERE s.document #> '{backup,config,document,storage}' IS NOT NULL
  AND ($3::uuid IS NULL OR (c.id = $3::uuid AND s.version = (SELECT max(l.version) FROM om_cluster_states l WHERE l.cluster_id = c.id)))
UNION
SELECT c.id, c.name, c.status, o.params #> '{configure,desired,document,storage}'
FROM om_clusters c JOIN om_operations o ON o.cluster_id = c.id
WHERE o.kind = $1 AND o.params #> '{configure,desired,document,storage}' IS NOT NULL
  AND (o.status NOT IN ('succeeded', 'cancelled', 'rolled_back', 'abandoned', 'external') OR ` + configureMayHaveReached + `)
  AND ($3::uuid IS NULL OR (c.id = $3::uuid AND ` + noConfigureSince + `))
ORDER BY 2, 1`

// unsettledConfigsQuery reads the configurations of a cluster's configures since its last succeeded one that may have
// reached PBM, but for the operation in $4.
const unsettledConfigsQuery = `
SELECT o.params #> '{configure,desired}' FROM om_operations o
WHERE o.cluster_id = $3 AND o.kind = $1 AND o.id IS DISTINCT FROM $4::uuid AND ` + configureMayHaveReached + ` AND ` + noConfigureSince + `
ORDER BY o.created_at`

// unsettledConfigs returns the configurations other than the applied one that PBM on the cluster may hold, as a
// configure since may have reached PBM and never succeeded; except leaves one operation out unless nil.
func unsettledConfigs(
	q *reform.Querier, clusterID string, applied *models.AcceptedBackupConfig, except *string,
) ([]models.AcceptedBackupConfig, error) {
	rows, err := q.Query(unsettledConfigsQuery, pbmConfigureKind, pbmConfigApplyStep, clusterID, except)
	if err != nil {
		return nil, fmt.Errorf("failed to read the configures that may have reached PBM: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	var configs []models.AcceptedBackupConfig
	for rows.Next() {
		var encoded []byte
		err = rows.Scan(&encoded)
		if err != nil {
			return nil, fmt.Errorf("failed to read a configure that may have reached PBM: %w", err)
		}
		var config models.AcceptedBackupConfig
		err = json.Unmarshal(encoded, &config)
		if err != nil {
			return nil, fmt.Errorf("failed to decode a configure that may have reached PBM: %w", err)
		}
		if applied == nil || config.Version != applied.Version {
			configs = append(configs, config)
		}
	}
	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("failed to read the configures that may have reached PBM: %w", err)
	}
	return configs, nil
}

// readBackupLocations returns the locations of all clusters, whatever became of a cluster or of a location it has left,
// as the backups stay in the storage.
func readBackupLocations(q *reform.Querier) ([]backupLocation, error) {
	return queryBackupLocations(q, nil)
}

// queryBackupLocations returns the locations of all clusters, or the ones PBM on the cluster can work on when one is given.
func queryBackupLocations(q *reform.Querier, clusterID *string) ([]backupLocation, error) {
	rows, err := q.Query(backupLocationsQuery, pbmConfigureKind, pbmConfigApplyStep, clusterID)
	if err != nil {
		return nil, fmt.Errorf("failed to read the backup storage locations: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	var locations []backupLocation
	for rows.Next() {
		var location backupLocation
		var storage []byte
		err = rows.Scan(&location.clusterID, &location.clusterName, &location.clusterStatus, &storage)
		if err != nil {
			return nil, fmt.Errorf("failed to read a backup storage location: %w", err)
		}
		err = json.Unmarshal(storage, &location.storage)
		if err != nil {
			return nil, fmt.Errorf("failed to decode the backup storage location of cluster %s: %w", location.clusterID, err)
		}
		locations = append(locations, location)
	}
	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("failed to read the backup storage locations: %w", err)
	}
	return locations, nil
}

// refuseSharedLocation refuses, with a pbmRefusalError, a storage that overlaps a location of another cluster.
func refuseSharedLocation(clusterID string, storage map[string]any, locations []backupLocation, pathFixed bool) error {
	other := sharedLocation(clusterID, storage, locations)
	if other == nil {
		return nil
	}
	advice := "set a path template with {cluster_id} that leads outside that cluster's path"
	if pathFixed {
		advice = "the first backup fixed this cluster's path, so set another bucket or directory; for a new cluster, use " +
			"a path template with {cluster_id}"
	}
	return &pbmRefusalError{reason: pbmReasonLocationShared, text: fmt.Sprintf(
		"the backup storage path of cluster %s overlaps a path of %s and two clusters cannot share one; %s",
		clusterID, other.owner(), advice)}
}

// refuseSharedLocations refuses, with a pbmRefusalError, when a location PBM on the cluster can work on overlaps one of
// another cluster.
func refuseSharedLocations(q *reform.Querier, clusterID string) error {
	own, locations, err := ownAndAllLocations(q, clusterID)
	if err != nil {
		return err
	}
	pathFixed, err := fixedBackupPrefix(q, clusterID)
	if err != nil {
		return err
	}
	for _, location := range own {
		err = refuseSharedLocation(clusterID, location.storage, locations, pathFixed != "")
		if err != nil {
			return err
		}
	}
	return nil
}

// ownAndAllLocations returns the locations PBM on the cluster can work on, and those of all clusters.
func ownAndAllLocations(q *reform.Querier, clusterID string) ([]backupLocation, []backupLocation, error) {
	own, err := queryBackupLocations(q, &clusterID)
	if err != nil {
		return nil, nil, err
	}
	locations, err := readBackupLocations(q)
	return own, locations, err
}

// sharedLocation returns the first location of another cluster that the storage overlaps, or nil.
func sharedLocation(clusterID string, storage map[string]any, locations []backupLocation) *backupLocation {
	for i := range locations {
		if locations[i].clusterID != clusterID && backupLocationsOverlap(storage, locations[i].storage) {
			return &locations[i]
		}
	}
	return nil
}

// owner names the location's cluster for a text that goes on after it, and says when PMM has stopped managing it.
func (l backupLocation) owner() string {
	name := fmt.Sprintf("cluster '%s' (%s),", l.clusterName, l.clusterID)
	if l.clusterStatus == models.OmClusterRemoved || l.clusterStatus == models.OmClusterMonitored {
		name += " which PMM no longer manages,"
	}
	return name
}

// backupLocationsOverlap reports whether two rendered storages may share files: an equal or nested path in one bucket
// name, whatever the endpoints, as two addresses can lead to one store, or in the file system of any two hosts.
func backupLocationsOverlap(a, b map[string]any) bool {
	aType, _ := pbmLeaf(a, "type").(string)
	bType, _ := pbmLeaf(b, "type").(string)
	if aType != bType {
		return false
	}
	root := "filesystem.path"
	if aType != storageTypeFilesystem {
		aBucket, _ := pbmLeaf(a, "s3.bucket").(string)
		bBucket, _ := pbmLeaf(b, "s3.bucket").(string)
		if !strings.EqualFold(aBucket, bBucket) {
			return false
		}
		root = "s3.prefix"
	}
	aPath, _ := pbmLeaf(a, root).(string)
	bPath, _ := pbmLeaf(b, root).(string)
	aPath, bPath = cleanLocationPath(aPath), cleanLocationPath(bPath)
	return strings.HasPrefix(aPath, bPath) || strings.HasPrefix(bPath, aPath)
}

// cleanLocationPath returns a path with one slash before and after each of its segments.
func cleanLocationPath(p string) string {
	return strings.TrimSuffix(path.Clean("/"+p), "/") + "/"
}
