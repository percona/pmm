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
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// markRepairedKind is the record of an admin's word that a partly restored cluster is whole; nothing runs for it.
const markRepairedKind = "cluster.mark_repaired"

// clusterAttention is an attention on a whole cluster: since when, and until when once it is settled.
type clusterAttention struct {
	since time.Time
	until *time.Time
	// uncertain says that PMM did not see what the attention is about, only that it cannot rule it out.
	uncertain bool
}

// clusterAttentionDetail is what is kept with such an attention, whose row outlives what it was first raised for.
type clusterAttentionDetail struct {
	Since     time.Time `json:"since"`
	Uncertain bool      `json:"uncertain,omitempty"`
}

// raiseOnCluster raises an attention on a whole cluster, and leaves one that is up as it is, but makes an uncertain one certain.
func raiseOnCluster(q *reform.Querier, clusterID, reason string, since time.Time) error {
	return raiseOnClusterWith(q, clusterID, reason, clusterAttentionDetail{Since: since.UTC()})
}

// raiseOnClusterWith raises an attention on a whole cluster with its detail; one that is up keeps its time.
func raiseOnClusterWith(q *reform.Querier, clusterID, reason string, detail clusterAttentionDetail) error {
	raised, err := findClusterAttention(q, clusterID, reason)
	if err != nil {
		return err
	}
	if raised != nil && raised.until == nil {
		if detail.Uncertain || !raised.uncertain {
			return nil
		}
		detail.Since = raised.since.UTC()
	}
	_, err = q.Exec("SELECT om_attention_upsert($1::uuid, $2, 'cluster', $1::uuid, '', $3::jsonb, '{}'::jsonb, clock_timestamp())",
		clusterID, reason, encodeJSON(detail))
	if err != nil {
		return fmt.Errorf("failed to raise %s on cluster %s: %w", reason, clusterID, err)
	}
	return nil
}

// clearOnCluster settles an attention on a whole cluster.
func clearOnCluster(q *reform.Querier, clusterID, reason string) error {
	raised, err := findClusterAttention(q, clusterID, reason)
	if err != nil || raised == nil || raised.until != nil {
		return err
	}
	_, err = q.Exec("SELECT om_attention_clear($1::uuid, $2, 'cluster', $1::uuid, '', clock_timestamp())", clusterID, reason)
	if err != nil {
		return fmt.Errorf("failed to clear %s on cluster %s: %w", reason, clusterID, err)
	}
	return nil
}

// findClusterAttention returns a cluster's attention of a reason, settled or not, or nil when it was never raised.
func findClusterAttention(q *reform.Querier, clusterID, reason string) (*clusterAttention, error) {
	var detail []byte
	found := &clusterAttention{}
	err := q.QueryRow("SELECT detail, since, resolved_at FROM om_attention WHERE cluster_id = $1 AND reason = $2 AND subject_kind = 'cluster' "+
		"AND path = ''", clusterID, reason).Scan(&detail, &found.since, &found.until)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, nil //nolint:nilnil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read %s of cluster %s: %w", reason, clusterID, err)
	}
	var kept clusterAttentionDetail
	err = json.Unmarshal(detail, &kept)
	if err != nil {
		return nil, fmt.Errorf("failed to decode %s of cluster %s: %w", reason, clusterID, err)
	}
	if !kept.Since.IsZero() {
		found.since = kept.Since
	}
	found.uncertain = kept.Uncertain
	return found, nil
}

// clusterAttentionSince returns since when an attention is up on a cluster, or nil when it is not.
func clusterAttentionSince(q *reform.Querier, clusterID, reason string) (*timestamppb.Timestamp, error) {
	raised, err := findClusterAttention(q, clusterID, reason)
	if err != nil || raised == nil || raised.until != nil {
		return nil, err
	}
	return timestamppb.New(raised.since), nil
}

// covers reports whether a time is within the last time the attention was up.
func (a *clusterAttention) covers(at time.Time) bool {
	return a != nil && !at.Before(a.since.Truncate(time.Second)) && (a.until == nil || at.Before(*a.until))
}

// refusePartlyRestored refuses to back up a cluster that a restore left partly restored, or may have, as such a backup looks like any other.
func refusePartlyRestored(q *reform.Querier, clusterID string) error {
	raised, err := findClusterAttention(q, clusterID, AttentionRestoreIncomplete)
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	if raised == nil || raised.until != nil {
		return nil
	}
	is := "is"
	if raised.uncertain {
		is = "may be"
	}
	return status.Errorf(codes.FailedPrecondition,
		"The cluster %s only partly restored. Restore a backup, or mark it as repaired", is)
}

// markAbandonedRestore marks the cluster of a restore that a person gives up while it may still run or start as partly restored,
// as nothing tells how it ends.
func markAbandonedRestore(q *reform.Querier, op *models.OmOperation, restore *models.OmRestore) error {
	if restore.Settled() || op.StartedAt == nil {
		return nil
	}
	return raiseOnClusterWith(q, restore.ClusterID, AttentionRestoreIncomplete,
		clusterAttentionDetail{Since: op.StartedAt.UTC(), Uncertain: true})
}

// partlyRestoredBy returns the cluster's latest restore, but one, that can have left it partly restored, or empty.
func partlyRestoredBy(q *reform.Querier, clusterID, operationID string) (string, error) {
	var id string
	err := q.QueryRow("SELECT r.operation_id FROM om_restores r JOIN om_operations o ON o.id = r.operation_id WHERE r.cluster_id = $1 "+
		"AND r.operation_id::text <> $2 AND (r.data_dropped OR (o.status = 'abandoned' AND r.state = ANY($3))) ORDER BY o.created_at DESC LIMIT 1",
		clusterID, operationID, pq.Array(unsettledRestoreStates)).Scan(&id)
	if err != nil && !errors.Is(err, reform.ErrNoRows) {
		return "", fmt.Errorf("failed to look for the restore that left cluster %s half done: %w", clusterID, err)
	}
	return id, nil
}

// markRepairedPhrase is what an admin types to mark a cluster as repaired: its name and the short id of the restore that left it
// half done.
func markRepairedPhrase(q *reform.Querier, clusterID string) (string, error) {
	var name string
	err := q.QueryRow("SELECT name FROM om_clusters WHERE id = $1", clusterID).Scan(&name)
	if err != nil {
		return "", fmt.Errorf("failed to read the name of cluster %s: %w", clusterID, err)
	}
	restore, err := partlyRestoredBy(q, clusterID, "")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(fmt.Sprintf("REPAIRED %s %.8s", name, restore)), nil
}

// MarkClusterRepaired allows backups again on a cluster that a restore left partly restored, or may have, on an admin's word that its data was
// repaired in another way, and records that word as an operation; it is admin-only.
func (s *Service) MarkClusterRepaired(ctx context.Context, req *omv1.MarkClusterRepairedRequest) (*omv1.MarkClusterRepairedResponse, error) {
	operationID := uuid.New().String()
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		cluster, err := findPbmCluster(tx, req.GetClusterId())
		if err != nil {
			return err
		}
		since, err := clusterAttentionSince(tx.Querier, cluster.ID, AttentionRestoreIncomplete)
		if err != nil {
			return status.Error(codes.Internal, err.Error())
		}
		if since == nil {
			return status.Errorf(codes.FailedPrecondition, "cluster %s is not partly restored", cluster.ID)
		}
		var restore string
		var restoreStatus models.OmOperationStatus
		err = tx.QueryRow("SELECT id, status FROM om_operations WHERE cluster_id = $1 AND kind = $2 "+
			"AND status NOT IN ('succeeded', 'cancelled', 'rolled_back', 'abandoned') LIMIT 1", cluster.ID, restoreRunKind).
			Scan(&restore, &restoreStatus)
		if err == nil {
			return busyClusterError(cluster.ID, restoreRunKind+" operation", restore, restoreStatus)
		}
		if !errors.Is(err, reform.ErrNoRows) {
			return status.Errorf(codes.Internal, "failed to look for an open restore: %s", err)
		}
		phrase, err := markRepairedPhrase(tx.Querier, cluster.ID)
		if err != nil {
			return status.Error(codes.Internal, err.Error())
		}
		if req.GetConfirmPhrase() != phrase {
			return status.Errorf(codes.InvalidArgument, "to mark the cluster as repaired, confirm with '%s'", phrase)
		}
		err = clearOnCluster(tx.Querier, cluster.ID, AttentionRestoreIncomplete)
		if err != nil {
			return status.Error(codes.Internal, err.Error())
		}
		now := models.Now()
		err = tx.Insert(&models.OmOperation{
			ID: operationID, Kind: markRepairedKind, KindVersion: 1, ClusterID: &cluster.ID, Status: models.OmOperationSucceeded,
			Trigger: models.OmTriggerUser, Principal: []byte(`{"actor":"operator"}`), ConfirmedBy: new(operationPrincipal),
			CreatedAt: now, StartedAt: &now, FinishedAt: &now,
		})
		if err != nil {
			return status.Errorf(codes.Internal, "failed to record that the cluster is repaired: %s", err)
		}
		err = releaseWithoutPolicy(tx, s.settingsRegistry, cluster.ID)
		if err != nil {
			return status.Error(codes.Internal, err.Error())
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &omv1.MarkClusterRepairedResponse{OperationId: operationID}, nil
}
