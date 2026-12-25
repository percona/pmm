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
	"fmt"
	"time"

	"github.com/sirupsen/logrus"
	"google.golang.org/protobuf/encoding/protojson"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// Values a fresh install's accepted state records that the scan does not observe, so they are the
// install's own facts and are not drift-compared until a probe reads them.
const (
	installControlMethod  = "systemd"
	installMethod         = "packages"
	installAuthMechanism  = "SCRAM-SHA-256"
	installAuthMembership = "keyfile"
)

// arbiterConfirmWait is how long after a cluster became managed its first accepted state waits for monitored
// arbiters whose role no scan or metric reports.
const arbiterConfirmWait = 30 * time.Minute

// reconcileAcceptedStates writes the first accepted state for every managed cluster that has none yet,
// from its members' managed-scan facts; a cluster whose facts are not in yet is left for a later tick.
func (s *ScanScheduler) reconcileAcceptedStates(ctx context.Context) {
	if s.reader == nil || s.metrics == nil {
		return
	}
	clusters, err := clustersNeedingAcceptedState(s.db.Querier)
	if err != nil {
		s.l.WithError(err).Warn("failed to list clusters needing an accepted state")
		return
	}
	for _, cluster := range clusters {
		if ctx.Err() != nil {
			return
		}
		s.writeAcceptedState(ctx, cluster)
	}
}

// writeAcceptedState builds one cluster's accepted state from the scan and appends it as version one,
// re-checking under the row lock so a concurrent tick writes it once.
func (s *ScanScheduler) writeAcceptedState(ctx context.Context, cluster *models.OmCluster) {
	clusterID, operationID := cluster.ID, cluster.CreatedBy
	rows, err := s.db.SelectAllFrom(models.OmClusterMemberTable, "WHERE cluster_id = $1 AND removed_at IS NULL ORDER BY id", clusterID)
	if err != nil {
		s.l.WithField("cluster_id", clusterID).WithError(err).Warn("failed to read members for the accepted state")
		return
	}
	members := make([]*models.OmClusterMember, len(rows))
	for i, row := range rows {
		members[i] = row.(*models.OmClusterMember) //nolint:forcetypeassert
	}

	// The state is written once and leaves arbiters out, so a role that a reading contradicts holds it back, and
	// a role without a reading does for a time.
	unconfirmed, contradicted := s.unconfirmedArbiters(ctx, members)
	if contradicted || len(unconfirmed) > 0 && time.Since(cluster.UpdatedAt) < arbiterConfirmWait {
		return
	}

	var params installParams
	record, err := s.db.FindByPrimaryKeyFrom(models.OmOperationTable, operationID)
	if err != nil {
		s.l.WithField("cluster_id", clusterID).WithError(err).Warn("failed to read the install operation; writing the accepted state without its params")
	} else {
		params = installParamsOf(record.(*models.OmOperation)) //nolint:forcetypeassert
	}

	state, ready := buildInstallAcceptedState(ctx, s.reader, s.metrics, members, params)
	if !ready {
		return
	}
	document, err := models.MarshalAcceptedState(state)
	if err != nil {
		s.l.WithField("cluster_id", clusterID).WithError(err).Warn("failed to encode the accepted state")
		return
	}

	written := false
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var current *int32
		scanErr := tx.QueryRow("SELECT state_version FROM om_clusters WHERE id = $1 FOR UPDATE", clusterID).Scan(&current)
		if scanErr != nil {
			return scanErr
		}
		if current != nil {
			return nil
		}
		_, appendErr := models.AppendClusterState(tx, clusterID, models.AcceptedStateSchemaVersion, document, operationID)
		written = appendErr == nil
		return appendErr
	})
	if err != nil {
		s.l.WithField("cluster_id", clusterID).WithError(err).Warn("failed to append the accepted state")
		return
	}
	if written && len(unconfirmed) > 0 {
		hosts := make([]string, len(unconfirmed))
		for i, member := range unconfirmed {
			hosts[i] = member.Host
		}
		s.l.WithFields(logrus.Fields{"cluster_id": clusterID, "members": hosts}).
			Warn("wrote the accepted state without members marked as arbiters that no scan or metric confirms")
	}
}

// buildInstallAcceptedState assembles a cluster's accepted state from each member's credential-free
// scan facts and its service's exporter-metric facts, reporting false until every member's are in.
func buildInstallAcceptedState(
	ctx context.Context,
	reader factObservationReader,
	metrics metricsFactReader,
	members []*models.OmClusterMember,
	params installParams,
) (*models.AcceptedState, bool) {
	serviceIDs := make([]string, 0, len(members))
	for _, member := range members {
		if member.IsArbiter {
			continue
		}
		if member.ServiceID == nil {
			return nil, false
		}
		serviceIDs = append(serviceIDs, *member.ServiceID)
	}
	metricFacts, err := metrics.ServiceMetricsFacts(ctx, serviceIDs)
	if err != nil {
		return nil, false
	}

	state := &models.AcceptedState{
		Auth:        models.AcceptedAuth{Mechanisms: []string{installAuthMechanism}, Membership: installAuthMembership},
		ReplicaSets: map[string]models.AcceptedReplicaSet{},
		Members:     map[string]models.AcceptedMember{},
	}
	for _, member := range members {
		if member.IsArbiter {
			continue
		}
		facts, _, err := reader.Observation(ctx, subjectKindMember, member.ID, scanProfileManaged)
		if err != nil || len(facts) == 0 {
			return nil, false
		}
		memberMetrics := metricFacts[*member.ServiceID]
		binaryVersion, _ := facts["binary_version"].(string)
		configSHA, _ := facts["database.config_sha256"].(string)
		setName, _ := facts["database.set_name"].(string)
		fcv, _ := memberMetrics[fieldFCV].(string)
		rsVersion, versionOK := memberMetrics[fieldRSConfigVersion].(float64)
		rsTerm, termOK := memberMetrics[fieldRSConfigTerm].(float64)
		if binaryVersion == "" || fcv == "" || configSHA == "" || setName == "" || !versionOK || !termOK || member.RSMemberID == nil {
			return nil, false
		}
		state.FCV = fcv
		state.ReplicaSets[setName] = models.AcceptedReplicaSet{
			ObservedFrom: models.AcceptedObservedFrom{ConfigVersion: int32(rsVersion), Term: int64(rsTerm)},
		}
		rsMemberID := *member.RSMemberID
		accepted := models.AcceptedMember{
			Process:       string(models.OmMemberMongod),
			Host:          member.Host,
			ReplicaSet:    setName,
			BinaryVersion: binaryVersion,
			Control:       models.AcceptedControl{Method: installControlMethod, Unit: params.ControlUnit},
			Install:       models.AcceptedInstall{Method: installMethod, Repo: params.Repo, Packages: params.Packages},
			ConfigSHA256:  configSHA,
			RSMemberID:    &rsMemberID,
			DataPath:      params.DataPath,
			LogPath:       params.LogPath,
		}
		applyMemberConfig(&accepted, memberConfigFromParams(params, member))
		configFile, _ := facts["database.config_file"].(string)
		keyfilePath, _ := facts["database.keyfile_path"].(string)
		tlsMode, _ := facts["database.tls_mode"].(string)
		accepted.KeyfilePath = keyfilePath
		if configFile != "" {
			accepted.Config = models.AcceptedConfig{File: configFile}
		}
		if tlsMode != "" {
			state.Auth.TLS.Mode = tlsMode
		}
		state.Members[member.ID] = accepted
	}
	if len(state.Members) == 0 {
		return nil, false
	}
	return state, true
}

// unconfirmedArbiters returns the monitored members marked as arbiters whose role neither the managed scan
// nor, for a member the scan could not read, the exporter confirms, and whether one of them reports another role.
func (s *ScanScheduler) unconfirmedArbiters(ctx context.Context, members []*models.OmClusterMember) ([]*models.OmClusterMember, bool) {
	var unconfirmed []*models.OmClusterMember
	contradicted := false
	for _, member := range members {
		if !member.IsArbiter || member.ServiceID == nil {
			continue
		}
		facts, _, err := s.reader.Observation(ctx, subjectKindMember, member.ID, scanProfileManaged)
		if err != nil {
			facts = nil
		}
		arbiter, reported := reportedArbiter(facts)
		if !reported {
			arbiter, reported = s.metricsReportArbiter(ctx, *member.ServiceID)
		}
		if !arbiter {
			unconfirmed = append(unconfirmed, member)
			contradicted = contradicted || reported
		}
	}
	return unconfirmed, contradicted
}

// metricsReportArbiter returns whether the exporter's newest reading names the service's process an arbiter, and
// whether there is a reading.
func (s *ScanScheduler) metricsReportArbiter(ctx context.Context, serviceID string) (bool, bool) {
	facts, err := s.metrics.ServiceMetricsFacts(ctx, []string{serviceID})
	if err != nil {
		return false, false
	}
	role := factString(facts[serviceID], fieldNodeType)
	return role == nodeTypeArbiter, role != ""
}

// memberConfigFromParams returns a member's requested replica settings, or nil when the node has no
// entry and MongoDB's defaults apply.
func memberConfigFromParams(params installParams, member *models.OmClusterMember) *omv1.BootstrapMemberConfig {
	if member.NodeID == nil {
		return nil
	}
	raw, ok := params.MemberConfigs[*member.NodeID]
	if !ok {
		return nil
	}
	cfg := &omv1.BootstrapMemberConfig{}
	err := protojson.Unmarshal(raw, cfg)
	if err != nil {
		return nil
	}
	return cfg
}

// applyMemberConfig records only the replica settings the install request set, leaving a field the
// request omitted at MongoDB's default.
func applyMemberConfig(member *models.AcceptedMember, cfg *omv1.BootstrapMemberConfig) {
	if cfg == nil {
		return
	}
	if cfg.Votes != nil {
		votes := int32(0)
		if *cfg.Votes {
			votes = 1
		}
		member.Votes = &votes
	}
	if cfg.Priority != nil {
		priority := float64(*cfg.Priority)
		member.Priority = &priority
	}
	if cfg.Hidden {
		hidden := true
		member.Hidden = &hidden
	}
	if cfg.DelaySecs > 0 {
		delay := int64(cfg.DelaySecs)
		member.SecondaryDelay = &delay
	}
}

// clustersNeedingAcceptedState returns the managed clusters with no accepted state yet.
func clustersNeedingAcceptedState(q *reform.Querier) ([]*models.OmCluster, error) {
	rows, err := q.SelectAllFrom(models.OmClusterTable,
		"WHERE status = $1 AND removed_at IS NULL AND state_version IS NULL", string(models.OmClusterManaged))
	if err != nil {
		return nil, fmt.Errorf("failed to select clusters needing an accepted state: %w", err)
	}
	out := make([]*models.OmCluster, len(rows))
	for i, row := range rows {
		out[i] = row.(*models.OmCluster) //nolint:forcetypeassert
	}
	return out, nil
}
