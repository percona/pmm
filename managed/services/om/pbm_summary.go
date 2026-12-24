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
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// subjectKindCluster labels a managed cluster as a scan subject, under which the reader member's PBM
// cluster read is stored and read back.
const subjectKindCluster = "cluster"

// pbmReadInterval is how often a cluster's backup state is read; a read older than pbmStaleAfter is
// shown but marked stale.
const (
	pbmReadInterval = 5 * time.Minute
	pbmStaleAfter   = 3 * pbmReadInterval
)

// PBM summary states a cluster's read resolves to.
const (
	pbmStateRead          = "read"
	pbmStateNotConfigured = "not_configured"
	pbmStateUnreadable    = "unreadable"
	pbmStateNotInstalled  = "not_installed"
	pbmStateUnknown       = "unknown"
)

// Cluster-observation fact keys, matching what the scan writes under the cluster subject.
const (
	factPbmClusterState       = "pbm.cluster.state"
	factPbmClusterReason      = "pbm.cluster.reason"
	factPbmClusterReader      = "pbm.cluster.reader"
	factPbmClusterStorageType = "pbm.cluster.storage_type"
	factPbmClusterAgents      = "pbm.cluster.agents"
	factPbmClusterRunning     = "pbm.cluster.running"
	factPbmClusterPitr        = "pbm.cluster.pitr"
	factPbmClusterLastBackup  = "pbm.cluster.last_backup"
	factPbmClusterBackupCount = "pbm.cluster.backup_count"
	factPbmClusterReadAt      = "pbm.cluster.read_at"
	factPbmClusterAttemptedAt = "pbm.cluster.attempted_at"
	factPbmClusterConfig      = "pbm.cluster.config"

	// True when PBM's newest resync could not initialize the storage and none succeeded since; null when its log was not read.
	factPbmClusterStorageNotInitialized = "pbm.cluster.storage_not_initialized"
)

// Member-observation PBM host-fact keys, folded into the summary per member.
const (
	factPbmHostInstalled        = "pbm.host.installed"
	factPbmHostPackageVersion   = "pbm.host.package_version"
	factPbmHostCLIVersion       = "pbm.host.cli_version"
	factPbmHostUnitActive       = "pbm.host.unit_active"
	factPbmHostUnitRestarts     = "pbm.host.unit_restarts"
	factPbmHostReadReason       = "pbm.host.read_reason"
	factPbmHostURIOnCommandLine = "pbm.host.uri_on_command_line"
	factPbmHostURINamesDatabase = "pbm.host.uri_names_database"
	factPbmHostStorageKeyFile   = "pbm.host.storage_key_file"
)

// buildPbmSummary reads a cluster's PBM cluster observation and each member's host facts and returns the
// cluster's public backup posture, never a credential or the storage location, and its member reads.
func buildPbmSummary(
	ctx context.Context, reader factObservationReader, q *reform.Querier, clusterID string, now time.Time,
) (*omv1.PbmSummary, pbmMemberReads, error) {
	rows, err := q.SelectAllFrom(models.OmClusterMemberTable, "WHERE cluster_id = $1 AND removed_at IS NULL ORDER BY id", clusterID)
	if err != nil {
		return nil, pbmMemberReads{}, fmt.Errorf("failed to list members of cluster '%s': %w", clusterID, err)
	}
	members := make([]*models.OmClusterMember, len(rows))
	for i, row := range rows {
		members[i] = row.(*models.OmClusterMember) //nolint:forcetypeassert
	}

	clusterFacts, _, err := reader.Observation(ctx, subjectKindCluster, clusterID, scanProfileManaged)
	if err != nil {
		return nil, pbmMemberReads{}, fmt.Errorf("failed to read the cluster backup observation of '%s': %w", clusterID, err)
	}

	live, err := livePbmItems(q, clusterID)
	if err != nil {
		return nil, pbmMemberReads{}, err
	}
	owner, err := acceptedBackupOwner(q, clusterID)
	if err != nil {
		return nil, pbmMemberReads{}, err
	}
	summary := &omv1.PbmSummary{ClusterId: clusterID, InstalledByOperations: live > 0, BackupOwner: owner}
	reads, err := pbmMemberHosts(ctx, reader, members)
	if err != nil {
		return nil, pbmMemberReads{}, err
	}
	forms, err := pbmConnectionFormsByMember(q, clusterID)
	if err != nil {
		return nil, pbmMemberReads{}, err
	}
	for _, host := range reads.hosts {
		if form, ok := forms[host.MemberId]; ok {
			host.ConnectionForm = &form
		}
	}
	summary.Members = reads.hosts

	summary.State = pbmSummaryState(clusterFacts, reads.dataMembers, reads.allNotInstalled)
	if summary.State != pbmStateNotInstalled {
		summary.Reason = pbmReasonSafe(factString(clusterFacts, factPbmClusterReason))
	}
	if summary.State == pbmStateRead {
		pbmFillRead(summary, clusterFacts, now)
	}
	if attemptedAt, ok := factTime(clusterFacts, factPbmClusterAttemptedAt); ok {
		summary.AttemptedAt = timestamppb.New(attemptedAt)
	}
	return summary, reads, nil
}

// pbmReasonSafe passes a reason through only when it is a bare lowercase identifier, so a reader
// that ever recorded raw error text in place of a code cannot carry a storage location to a viewer.
func pbmReasonSafe(value string) string {
	for _, r := range value {
		if (r < 'a' || r > 'z') && r != '_' {
			return ""
		}
	}
	return value
}

// pbmSummaryState resolves a cluster's state as not installed when every data-bearing member's host facts
// show no backup agent, since no read is current without one, and otherwise from its read.
func pbmSummaryState(clusterFacts map[string]any, dataMembers int, allNotInstalled bool) string {
	if dataMembers > 0 && allNotInstalled {
		return pbmStateNotInstalled
	}
	switch factString(clusterFacts, factPbmClusterState) {
	case pbmStateRead:
		return pbmStateRead
	case pbmStateNotConfigured:
		return pbmStateNotConfigured
	case pbmStateUnreadable:
		return pbmStateUnreadable
	}
	return pbmStateUnknown
}

// pbmFillRead fills a successful read's storage, agents, running operation, PITR, backups and read age.
func pbmFillRead(summary *omv1.PbmSummary, clusterFacts map[string]any, now time.Time) {
	summary.StorageType = factString(clusterFacts, factPbmClusterStorageType)
	summary.BackupCount = factInt32(clusterFacts, factPbmClusterBackupCount)
	summary.Agents = pbmAgents(clusterFacts)
	summary.Running = pbmRunning(clusterFacts)
	summary.Pitr = pbmPitr(clusterFacts)
	summary.LastBackup = pbmLastBackup(clusterFacts)
	if readAt, ok := factTime(clusterFacts, factPbmClusterReadAt); ok {
		summary.ReadAt = timestamppb.New(readAt)
		summary.Stale = now.Sub(readAt) > pbmStaleAfter
	}
}

// pbmMemberReads is what the data-bearing members' host facts give a summary: each member's host and ID, how many
// such members there are, whether every one reported no backup agent, and when each one with facts was read.
type pbmMemberReads struct {
	hosts           []*omv1.PbmMemberHost
	memberIDs       []string
	dataMembers     int
	allNotInstalled bool
	readAt          map[string]time.Time
}

// pbmMemberHosts folds each data-bearing member's host facts into the summary.
func pbmMemberHosts(ctx context.Context, reader factObservationReader, members []*models.OmClusterMember) (pbmMemberReads, error) {
	reads := pbmMemberReads{
		hosts:           make([]*omv1.PbmMemberHost, 0, len(members)),
		memberIDs:       make([]string, 0, len(members)),
		allNotInstalled: true,
		readAt:          make(map[string]time.Time, len(members)),
	}
	for _, member := range members {
		if member.IsArbiter {
			continue
		}
		reads.dataMembers++
		reads.memberIDs = append(reads.memberIDs, member.ID)
		facts, collectedAt, err := reader.Observation(ctx, subjectKindMember, member.ID, scanProfileManaged)
		if err != nil {
			return pbmMemberReads{}, fmt.Errorf("failed to read the backup host facts of member '%s': %w", member.ID, err)
		}
		host := &omv1.PbmMemberHost{MemberId: member.ID, Host: member.Host, Seen: len(facts) > 0}
		if len(facts) == 0 {
			reads.allNotInstalled = false
			reads.hosts = append(reads.hosts, host)
			continue
		}
		reads.readAt[member.ID] = collectedAt
		installed, reported := facts[factPbmHostInstalled].(bool)
		if !reported || installed {
			reads.allNotInstalled = false
		}
		host.Installed = installed
		host.PackageVersion = factOptionalString(facts, factPbmHostPackageVersion)
		host.CliVersion = factOptionalString(facts, factPbmHostCLIVersion)
		host.UnitActive = factOptionalString(facts, factPbmHostUnitActive)
		host.UnitRestarts = factOptionalInt32(facts, factPbmHostUnitRestarts)
		if reason := pbmReasonSafe(factString(facts, factPbmHostReadReason)); reason != "" {
			host.ReadReason = &reason
		}
		host.UriOnCommandLine = factBool(facts, factPbmHostURIOnCommandLine)
		host.UriNamesDatabase = factOptionalBool(facts, factPbmHostURINamesDatabase)
		reads.hosts = append(reads.hosts, host)
	}
	return reads, nil
}

// pbmAgents maps the cluster read's agent list to proto, dropping any entry of the wrong shape.
func pbmAgents(clusterFacts map[string]any) []*omv1.PbmAgent {
	raw, ok := clusterFacts[factPbmClusterAgents].([]any)
	if !ok {
		return nil
	}
	agents := make([]*omv1.PbmAgent, 0, len(raw))
	for _, item := range raw {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		agents = append(agents, &omv1.PbmAgent{
			Host:         factString(fields, "host"),
			Version:      factString(fields, "version"),
			Role:         factString(fields, "role"),
			Ok:           factBool(fields, "ok"),
			StorageError: factBool(fields, "storage_error"),
		})
	}
	return agents
}

// pbmRunning maps the cluster read's running operation to proto, or nil when none is running.
func pbmRunning(clusterFacts map[string]any) *omv1.PbmRunningOp {
	fields, ok := clusterFacts[factPbmClusterRunning].(map[string]any)
	if !ok {
		return nil
	}
	return &omv1.PbmRunningOp{Type: factString(fields, "type"), Status: factString(fields, "status")}
}

// pbmPitr maps the cluster read's point-in-time recovery state to proto.
func pbmPitr(clusterFacts map[string]any) *omv1.PbmPitr {
	fields, ok := clusterFacts[factPbmClusterPitr].(map[string]any)
	if !ok {
		return nil
	}
	return &omv1.PbmPitr{Configured: factBool(fields, "conf"), Running: factBool(fields, "run")}
}

// pbmLastBackup maps the cluster read's most recent backup to proto, or nil when there is none.
func pbmLastBackup(clusterFacts map[string]any) *omv1.PbmBackup {
	fields, ok := clusterFacts[factPbmClusterLastBackup].(map[string]any)
	if !ok {
		return nil
	}
	return &omv1.PbmBackup{
		Name:   factString(fields, "name"),
		Type:   factString(fields, "type"),
		Status: factString(fields, "status"),
	}
}

// factString returns a string fact, or "" when it is absent or of another type.
func factString(facts map[string]any, key string) string {
	v, _ := facts[key].(string)
	return v
}

// factBool returns a bool fact, or false when it is absent or of another type.
func factBool(facts map[string]any, key string) bool {
	v, _ := facts[key].(bool)
	return v
}

// factInt32 returns an integer fact, JSON-decoded through float64, or 0 when it is absent.
func factInt32(facts map[string]any, key string) int32 {
	v, _ := facts[key].(float64)
	return int32(v)
}

// factOptionalString returns a string fact as a pointer, or nil when it is absent, empty or of another type.
func factOptionalString(facts map[string]any, key string) *string {
	v, ok := facts[key].(string)
	if !ok || v == "" {
		return nil
	}
	return &v
}

// factOptionalInt32 returns an integer fact as a pointer, or nil when it is absent or of another type.
func factOptionalInt32(facts map[string]any, key string) *int32 {
	v, ok := facts[key].(float64)
	if !ok {
		return nil
	}
	n := int32(v)
	return &n
}

// factOptionalBool returns a bool fact as a pointer, or nil when it is absent or of another type.
func factOptionalBool(facts map[string]any, key string) *bool {
	v, ok := facts[key].(bool)
	if !ok {
		return nil
	}
	return &v
}

// factTime parses an RFC 3339 timestamp fact, reporting false when it is absent or unparseable.
func factTime(facts map[string]any, key string) (time.Time, bool) {
	text, ok := facts[key].(string)
	if !ok || text == "" {
		return time.Time{}, false
	}
	parsed, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return time.Time{}, false
	}
	return parsed, true
}

// pbmConnectionFormsByMember returns the protection form of each live connection file PMM wrote, by member id.
func pbmConnectionFormsByMember(q *reform.Querier, clusterID string) (map[string]string, error) {
	rows, err := q.SelectAllFrom(models.OmOwnedItemTable,
		"WHERE cluster_id = $1 AND purpose = $2 AND kind = 'file' AND state <> $3 AND member_id IS NOT NULL",
		clusterID, pbmItemPurpose, models.OmOwnedRemoved)
	if err != nil {
		return nil, fmt.Errorf("failed to read the connection files of cluster '%s': %w", clusterID, err)
	}
	forms := make(map[string]string, len(rows))
	for _, row := range rows {
		item := row.(*models.OmOwnedItem) //nolint:forcetypeassert
		spec := pbmConnectionFileSpec{}
		err = json.Unmarshal(item.Spec, &spec)
		if err != nil || !pbmConnectionForms[spec.Form] {
			continue
		}
		forms[*item.MemberID] = spec.Form
	}
	return forms, nil
}
