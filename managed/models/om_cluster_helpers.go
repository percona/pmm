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

package models

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gopkg.in/reform.v1"
)

// CreateOmCluster inserts a cluster under a project (default Default), locking the project row so a
// concurrent delete cannot tombstone it between the liveness check and the insert.
func CreateOmCluster(q *reform.Querier, cluster *OmCluster, projectID string) error {
	if projectID == "" {
		projectID = DefaultOmProjectID
	}
	var removedAt *time.Time
	err := q.QueryRow("SELECT removed_at FROM om_projects WHERE id = $1 FOR KEY SHARE", projectID).Scan(&removedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return NewInvalidArgumentError("project '%s' does not exist", projectID)
		}
		return err
	}
	if removedAt != nil {
		return NewInvalidArgumentError("project '%s' is not a live project", projectID)
	}
	cluster.ProjectID = projectID
	return q.Insert(cluster)
}

// ServiceCluster is the managed cluster a service belongs to, for an inventory read.
type ServiceCluster struct {
	ClusterID string
	Origin    OmClusterOrigin
	Kind      OmClusterKind
	Status    OmClusterStatus
	ProjectID string
}

// NodeIDsInRemovingClusters returns the node IDs whose managed cluster is being uninstalled, so the
// inventory read can mark a node as uninstalling for the whole teardown, even after its service is gone.
func NodeIDsInRemovingClusters(q *reform.Querier) (map[string]bool, error) {
	clusterStructs, err := q.SelectAllFrom(OmClusterTable, "WHERE status = $1 AND removed_at IS NULL", OmClusterRemoving)
	if err != nil {
		return nil, fmt.Errorf("failed to list removing clusters: %w", err)
	}
	if len(clusterStructs) == 0 {
		return map[string]bool{}, nil
	}
	removing := make(map[string]bool, len(clusterStructs))
	for _, s := range clusterStructs {
		removing[s.(*OmCluster).ID] = true //nolint:forcetypeassert
	}
	memberStructs, err := q.SelectAllFrom(OmClusterMemberTable, "WHERE node_id IS NOT NULL AND removed_at IS NULL")
	if err != nil {
		return nil, fmt.Errorf("failed to list cluster members: %w", err)
	}
	nodes := make(map[string]bool)
	for _, s := range memberStructs {
		member := s.(*OmClusterMember) //nolint:forcetypeassert
		if member.NodeID != nil && removing[member.ClusterID] {
			nodes[*member.NodeID] = true
		}
	}
	return nodes, nil
}

// ServiceClustersByServiceID maps each live cluster member's service ID to its owning live
// cluster, so an inventory read can tell which managed cluster a service is part of.
func ServiceClustersByServiceID(q *reform.Querier) (map[string]ServiceCluster, error) {
	clusterStructs, err := q.SelectAllFrom(OmClusterTable, "WHERE removed_at IS NULL")
	if err != nil {
		return nil, fmt.Errorf("failed to list managed clusters: %w", err)
	}
	clusters := make(map[string]*OmCluster, len(clusterStructs))
	for _, s := range clusterStructs {
		cluster := s.(*OmCluster) //nolint:forcetypeassert
		clusters[cluster.ID] = cluster
	}

	memberStructs, err := q.SelectAllFrom(OmClusterMemberTable, "WHERE service_id IS NOT NULL AND removed_at IS NULL")
	if err != nil {
		return nil, fmt.Errorf("failed to list cluster members: %w", err)
	}
	result := make(map[string]ServiceCluster, len(memberStructs))
	for _, s := range memberStructs {
		member := s.(*OmClusterMember) //nolint:forcetypeassert
		cluster, ok := clusters[member.ClusterID]
		if !ok {
			continue
		}
		result[*member.ServiceID] = ServiceCluster{
			ClusterID: cluster.ID, Origin: cluster.Origin, Kind: cluster.Kind, Status: cluster.Status, ProjectID: cluster.ProjectID,
		}
	}
	return result, nil
}

// AppendClusterState appends the next accepted-state version and moves the cluster's current
// pointer in one caller-provided transaction, locking the cluster row so concurrent appends serialise.
func AppendClusterState(tx *reform.TX, clusterID string, schemaVersion int32, document []byte, operationID string) (*OmClusterState, error) {
	var current *int32
	err := tx.QueryRow("SELECT state_version FROM om_clusters WHERE id = $1 FOR UPDATE", clusterID).Scan(&current)
	if err != nil {
		if errors.Is(err, reform.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to lock cluster for state append: %w", err)
	}

	next := int32(1)
	if current != nil {
		next = *current + 1
	}

	state := &OmClusterState{
		ClusterID:     clusterID,
		Version:       next,
		SchemaVersion: schemaVersion,
		Document:      document,
		OperationID:   operationID,
	}
	err = tx.Insert(state)
	if err != nil {
		return nil, fmt.Errorf("failed to append cluster state: %w", err)
	}

	_, err = tx.Exec("UPDATE om_clusters SET state_version = $1, updated_at = $2 WHERE id = $3", next, Now(), clusterID)
	if err != nil {
		return nil, fmt.Errorf("failed to move cluster state pointer: %w", err)
	}

	return state, nil
}

// LinkInstalledMemberByHost connects a live, not-yet-linked installed member to the PMM node, service
// and exporter registered for its host; a run that recorded no such member links nothing.
func LinkInstalledMemberByHost(q *reform.Querier, host, nodeID, serviceID, exporterAgentID string) error {
	_, err := q.Exec(
		"UPDATE om_cluster_members SET node_id = $1, service_id = NULLIF($2, ''), exporter_agent_id = NULLIF($3, '') "+
			"WHERE host = $4 AND removed_at IS NULL AND node_id IS NULL",
		nodeID, serviceID, exporterAgentID, host)
	if err != nil {
		return fmt.Errorf("failed to link the installed member on host %s: %w", host, err)
	}
	return nil
}

// InsertInstallMarker records the cluster-scoped kind=marker owned item (on_release=keep) carrying the
// om_bootstrap run id, idempotent on the marker's stable id so a recovered success hook writes it once.
func InsertInstallMarker(tx *reform.TX, markerID, clusterID, operationID, runID string) error {
	spec, err := json.Marshal(map[string]string{"run_id": runID})
	if err != nil {
		return fmt.Errorf("failed to encode the install marker spec: %w", err)
	}
	_, err = tx.Exec(
		"INSERT INTO om_owned_items "+
			"(id, cluster_id, kind, natural_key, action, purpose, state, spec, on_release, created_by_operation, created_at, updated_at) "+
			"VALUES ($1, $2, 'marker', 'install', 'created', 'install', 'present', $3, 'keep', $4, now(), now()) "+
			"ON CONFLICT (id) DO NOTHING",
		markerID, clusterID, spec, operationID)
	if err != nil {
		return fmt.Errorf("failed to insert the install marker: %w", err)
	}
	return nil
}

// ManagedMember is a live managed-cluster member's owning managed cluster id and project id.
type ManagedMember struct {
	ClusterID string
	ProjectID string
}

// ManagedMemberClusters maps each live managed-cluster member's PMM service id to its managed cluster
// id and project id, so the observed topology can carry which cluster and project Operations manages.
func ManagedMemberClusters(q *reform.Querier) (map[string]ManagedMember, error) {
	clusterRows, err := q.SelectAllFrom(OmClusterTable, "WHERE status = 'managed' AND removed_at IS NULL")
	if err != nil {
		return nil, fmt.Errorf("failed to select managed clusters: %w", err)
	}
	projectByCluster := make(map[string]string, len(clusterRows))
	for _, row := range clusterRows {
		cluster := row.(*OmCluster) //nolint:forcetypeassert
		projectByCluster[cluster.ID] = cluster.ProjectID
	}

	rows, err := q.SelectAllFrom(OmClusterMemberTable,
		"WHERE removed_at IS NULL AND service_id IS NOT NULL "+
			"AND cluster_id IN (SELECT id FROM om_clusters WHERE status = 'managed' AND removed_at IS NULL)")
	if err != nil {
		return nil, fmt.Errorf("failed to select managed member services: %w", err)
	}
	out := make(map[string]ManagedMember, len(rows))
	for _, row := range rows {
		member := row.(*OmClusterMember) //nolint:forcetypeassert
		if member.ServiceID != nil {
			out[*member.ServiceID] = ManagedMember{ClusterID: member.ClusterID, ProjectID: projectByCluster[member.ClusterID]}
		}
	}
	return out, nil
}
