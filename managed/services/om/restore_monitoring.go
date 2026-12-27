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
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// restoreAgentTypes are the monitoring agents that log in to MongoDB, whose connections a restore logs out for good.
var restoreAgentTypes = []models.AgentType{
	models.MongoDBExporterType, models.QANMongoDBProfilerAgentType, models.QANMongoDBMongologAgentType, models.RTAMongoDBAgentType,
}

// monitoringUserRoles are what the monitoring user of a member's service needs at least.
var monitoringUserRoles = []extensionsRoleSpec{{Role: "clusterMonitor", DB: "admin"}, {Role: "read", DB: "local"}}

// What a users_upsert step does with the roles an existing user has.
const (
	rolesReplace = "replace"
	rolesAdd     = "add"
)

// The longest name and password, in characters, of a user that om_backup writes or tries.
const (
	restoreMaxUsername = 512
	restoreMaxPassword = 1024
)

// automationUserID stands for PMM's automation user among the ids of agents.
const automationUserID = "automation"

// restoredUser is a user PMM logs in as, brought back after a restore.
type restoredUser struct {
	// ids are those of the monitoring agents that log in as the user with this password, or automationUserID.
	ids                       []string
	name, password, rolesMode string
	roles                     []extensionsRoleSpec
}

// monitors reports whether the user is one of the monitoring, not PMM's own.
func (u restoredUser) monitors() bool { return u.rolesMode == rolesAdd }

// membersMonitoring returns the monitoring agents of the members' services that log in to MongoDB.
func membersMonitoring(q *reform.Querier, params pbmParams) ([]*models.Agent, error) {
	var found []*models.Agent
	for _, member := range params.Members {
		agents, err := models.FindAgents(q, models.AgentFilters{ServiceID: member.ServiceID})
		if err != nil {
			return nil, fmt.Errorf("failed to list the monitoring agents of member %s: %w", member.Host, err)
		}
		for _, agent := range agents {
			if slices.Contains(restoreAgentTypes, agent.AgentType) {
				found = append(found, agent)
			}
		}
	}
	return found, nil
}

// monitoringClient returns how a monitoring agent names itself to MongoDB and its user, as a reading of the clients gives them.
func monitoringClient(agent *models.Agent) (string, string) {
	application := "mongodb_exporter"
	switch agent.AgentType { //nolint:exhaustive
	case models.QANMongoDBProfilerAgentType:
		application = "QAN-mongodb-profiler-" + agent.AgentID
	case models.QANMongoDBMongologAgentType:
		application = "QAN-mongodb-mongolog-" + agent.AgentID
	case models.RTAMongoDBAgentType:
		application = "rta-mongodb-" + agent.AgentID
	}
	return application, cmp.Or(agent.MongoDBOptions.AuthenticationDatabase, "admin") + "." + agent.Username.Reveal()
}

// withoutMonitoring returns the clients without PMM's own monitoring, which a cluster PMM did not create can know under any user;
// only the agent's name and user together tell it from an application.
func (e *pbmStepExecutor) withoutMonitoring(params pbmParams, clients []inventoryClient) ([]inventoryClient, error) {
	if len(clients) == 0 {
		return clients, nil
	}
	agents, err := membersMonitoring(e.db.Querier, params)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(clients), func(client inventoryClient) bool {
		return slices.ContainsFunc(agents, func(agent *models.Agent) bool {
			application, user := monitoringClient(agent)
			return client.Application == application && client.User == user
		})
	}), nil
}

// leaveOutMonitoring takes PMM's own monitoring out of the clients and the connections of an inventory.
func (e *pbmStepExecutor) leaveOutMonitoring(params pbmParams, inventory *clusterInventory) error {
	kept, err := e.withoutMonitoring(params, inventory.Clients)
	if err != nil {
		return err
	}
	inventory.ClientConnections -= connectionsOf(inventory.Clients) - connectionsOf(kept)
	inventory.Clients = kept
	return nil
}

// connectionsOf returns how many connections clients hold.
func connectionsOf(clients []inventoryClient) int32 {
	var sum int32
	for _, client := range clients {
		sum += client.Connections
	}
	return sum
}

// restoredUsers returns PMM's automation user, then the monitoring users of the members, once for each password PMM has for one,
// and those left out because they are not users with a password in the admin database.
func (e *pbmStepExecutor) restoredUsers(params pbmParams) ([]restoredUser, []restoredUser, error) {
	var users []restoredUser
	if params.AutomationSecretID != "" {
		password, err := e.automationPassword(params)
		if err != nil {
			return nil, nil, err
		}
		users = append(users, restoredUser{
			ids: []string{automationUserID}, name: params.AutomationUsername, password: password, roles: automationUserRoles, rolesMode: rolesReplace,
		})
	}
	agents, err := membersMonitoring(e.db.Querier, params)
	if err != nil {
		return nil, nil, err
	}
	var leftOut []restoredUser
	for _, agent := range agents {
		user := restoredUser{
			ids: []string{agent.AgentID}, name: agent.Username.Reveal(), password: agent.Password.Reveal(),
			roles: monitoringUserRoles, rolesMode: rolesAdd,
		}
		if "admin."+user.name == pbmUserKey {
			continue
		}
		known := slices.IndexFunc(users, func(other restoredUser) bool {
			return other.name == user.name && (!other.monitors() || other.password == user.password)
		})
		if known >= 0 {
			if users[known].monitors() {
				users[known].ids = append(users[known].ids, agent.AgentID)
			}
			continue
		}
		options := agent.MongoDBOptions
		if (options.AuthenticationMechanism != "" && !strings.HasPrefix(options.AuthenticationMechanism, "SCRAM-")) ||
			(options.AuthenticationDatabase != "" && options.AuthenticationDatabase != "admin") || !storableUser(user) {
			leftOut = append(leftOut, user)
			continue
		}
		users = append(users, user)
	}
	return users, leftOut, nil
}

// monitoringUsernames returns the names of the users that agents log in as, and the id of an agent that is gone or has none.
func monitoringUsernames(q *reform.Querier, ids []string) ([]string, error) {
	var names []string
	for _, id := range ids {
		name := id
		agent, err := models.FindAgentByID(q, id)
		if err != nil && status.Code(err) != codes.NotFound {
			return nil, fmt.Errorf("failed to read a monitoring agent: %w", err)
		}
		if err == nil {
			name = cmp.Or(printable(agent.Username.Reveal()), id)
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names, nil
}

// storableUser reports whether om_backup takes the name and the password.
func storableUser(user restoredUser) bool {
	fits := func(text string, longest int, control func(rune) bool) bool {
		return text != "" && utf8.ValidString(text) && utf8.RuneCountInString(text) <= longest && !strings.ContainsFunc(text, control)
	}
	return fits(user.name, restoreMaxUsername, func(r rune) bool { return r < ' ' || r == 0x7f }) &&
		fits(user.password, restoreMaxPassword, unicode.IsControl)
}

// monitoringOff turns the members' monitoring agents that log in to MongoDB off, keeps which ones on the restore, and returns the
// pmm-agents to tell.
func monitoringOff(tx *reform.TX, params pbmParams, restore *models.OmRestore) ([]string, error) {
	off, err := agentsOff(restore)
	if err != nil {
		return nil, err
	}
	agents, err := membersMonitoring(tx.Querier, params)
	if err != nil {
		return nil, err
	}
	var tell []string
	for _, agent := range agents {
		if agent.Disabled && !slices.Contains(off, agent.AgentID) {
			continue
		}
		// An agent that is off already may not have been told, as PMM may have stopped in between.
		tell = appendPmmAgent(tell, agent)
		if agent.Disabled {
			continue
		}
		agent.Disabled = true
		err = models.UpdateAgent(tx.Querier, agent)
		if err != nil {
			return nil, fmt.Errorf("failed to turn a monitoring agent off: %w", err)
		}
		off = append(off, agent.AgentID)
	}
	restore.AgentsOff = encodeJSON(off)
	return tell, nil
}

// monitoringOn turns on the agents a restore turned off, and returns the pmm-agents to tell.
func monitoringOn(tx *reform.TX, restore *models.OmRestore) ([]string, error) {
	off, err := agentsOff(restore)
	if err != nil {
		return nil, err
	}
	var tell []string
	for _, id := range off {
		agent, err := models.FindAgentByIDForUpdate(tx.Querier, id)
		if status.Code(err) == codes.NotFound {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("failed to read a monitoring agent: %w", err)
		}
		agent.Disabled = false
		err = models.UpdateAgent(tx.Querier, agent)
		if err != nil {
			return nil, fmt.Errorf("failed to turn a monitoring agent on: %w", err)
		}
		tell = appendPmmAgent(tell, agent)
	}
	restore.AgentsOff = nil
	return tell, nil
}

// agentsOff returns the ids of the agents a restore turned off.
func agentsOff(restore *models.OmRestore) ([]string, error) {
	if restore.AgentsOff == nil {
		return nil, nil
	}
	var off []string
	err := json.Unmarshal(restore.AgentsOff, &off)
	if err != nil {
		return nil, fmt.Errorf("failed to decode the agents restore %s turned off: %w", restore.OperationID, err)
	}
	return off, nil
}

// appendPmmAgent adds the pmm-agent of an agent to a list once.
func appendPmmAgent(ids []string, agent *models.Agent) []string {
	if agent.PMMAgentID == nil || slices.Contains(ids, *agent.PMMAgentID) {
		return ids
	}
	return append(ids, *agent.PMMAgentID)
}

// tellAgents asks pmm-agents to take over the state PMM keeps of their agents.
func tellAgents(ctx context.Context, updater agentStateUpdater, ids []string) {
	if updater == nil {
		return
	}
	for _, id := range ids {
		updater.RequestStateUpdate(ctx, id)
	}
}

// WithStateUpdater attaches what tells a pmm-agent to turn its monitoring agents on after a restore.
func (s *ScanScheduler) WithStateUpdater(updater agentStateUpdater) *ScanScheduler {
	s.stateUpdater = updater
	return s
}

// reconcileRestores turns monitoring on that a restore left off however it ended, and lifts a write block whose restore changed
// nothing.
func (s *ScanScheduler) reconcileRestores(ctx context.Context) {
	rows, err := s.db.SelectAllFrom(models.OmRestoreTable, "WHERE (agents_off IS NOT NULL OR EXISTS (SELECT 1 FROM om_write_blocks b "+
		"WHERE b.operation_id = om_restores.operation_id)) AND EXISTS (SELECT 1 FROM om_operations o "+
		"WHERE o.id = om_restores.operation_id AND o.status IN ('failed', 'succeeded', 'cancelled', 'abandoned')) ORDER BY operation_id")
	if err != nil {
		s.l.WithError(err).Warn("failed to list the restores to clean up after")
		return
	}
	for _, row := range rows {
		restore := row.(*models.OmRestore) //nolint:forcetypeassert
		err = s.reconcileRestore(ctx, restore.OperationID, restore.ClusterID)
		if err != nil {
			s.l.WithField("operation_id", restore.OperationID).WithError(err).Warn("failed to clean up after a restore")
		}
	}
}

// reconcileRestore cleans up after one restore, unless it was resumed meanwhile.
func (s *ScanScheduler) reconcileRestore(ctx context.Context, operationID, clusterID string) error {
	var tell []string
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		// A resume holds this lock too.
		err := lockBackupRecords(tx, clusterID)
		if err != nil {
			return err
		}
		op, _, err := getOperation(tx.Querier, operationID)
		if err != nil {
			return err
		}
		if op.Status == models.OmOperationRunning {
			return nil
		}
		restore, err := findRestore(tx.Querier, operationID)
		if err != nil {
			return err
		}
		if restore.AgentsOff != nil {
			tell, err = monitoringOn(tx, restore)
			if err != nil {
				return err
			}
			err = tx.Update(restore)
			if err != nil {
				return fmt.Errorf("failed to record that monitoring is on: %w", err)
			}
		}
		if restore.State != models.OmRestorePlanned && restore.State != models.OmRestoreNotStarted {
			return nil
		}
		stays, err := writeBlockStays(tx.Querier, restore)
		if err != nil || stays != "" {
			return err
		}
		_, err = liftWriteBlock(tx, op, false)
		return err
	})
	if err != nil {
		return err
	}
	tellAgents(ctx, s.stateUpdater, tell)
	return nil
}

// liftWriteBlock opens a lift, which nobody has to confirm, of the write block of a restore that ended and returns it, or the open
// one; other open work refuses one a person asked for and puts off one of PMM's own, as does a recent lift.
func liftWriteBlock(tx *reform.TX, restore *models.OmOperation, asked bool) (string, error) {
	params := pbmParamsOf(restore)
	block, err := findWriteBlock(tx.Querier, params.ClusterID)
	if err != nil || block == nil || block.OperationID != restore.ID {
		return "", err
	}
	open, err := openPbmWorkBut(tx, params.ClusterID, restore.ID)
	if err != nil {
		return "", err
	}
	other := slices.IndexFunc(open, func(work openPbmWork) bool { return work.kind != allowWritesKind })
	if other >= 0 && asked {
		return "", busyClusterError(params.ClusterID, open[other].kind+" operation", open[other].id, open[other].status)
	}
	if other >= 0 {
		return "", nil
	}
	if len(open) > 0 {
		return open[0].id, nil
	}
	if !asked {
		var tried bool
		err = tx.QueryRow("SELECT EXISTS (SELECT 1 FROM om_operations WHERE cluster_id = $1 AND kind = $2 "+
			"AND (finished_at > now() - make_interval(secs => $3) OR ($4 AND status = 'succeeded' AND finished_at > $5)))",
			params.ClusterID, allowWritesKind, allowWritesRetryAfter.Seconds(), block.OnSince == nil, block.IntendedAt).Scan(&tried)
		if err != nil {
			return "", fmt.Errorf("failed to look for a lift of the write block of cluster %s: %w", params.ClusterID, err)
		}
		if tried {
			return "", nil
		}
	}
	return recordPbmOperation(tx, allowWritesKind, models.OmTriggerPolicy, params, pbmDeadline)
}

// Reasons for which only a person lifts the write block of a restore.
const (
	blockStaysDataChanged = "data_may_have_changed"
	blockStaysEarlierRuns = "earlier_restore_may_run"
	blockStaysKept        = "block_kept"
)

// writeBlockStays returns why only a person may lift the write block of a restore that ended, or empty when PMM may, as the
// cluster's data surely did not change.
func writeBlockStays(q *reform.Querier, restore *models.OmRestore) (string, error) {
	if !restore.Untouched() {
		return blockStaysDataChanged, nil
	}
	unsettled, err := abandonedUnsettled(q, restore.ClusterID)
	if err != nil {
		return "", err
	}
	if unsettled != "" {
		return blockStaysEarlierRuns, nil
	}
	partly, err := clusterAttentionSince(q, restore.ClusterID, AttentionRestoreIncomplete)
	if err != nil {
		return "", err
	}
	if partly != nil {
		return blockStaysDataChanged, nil
	}
	progress, err := restoreProgressOf(restore)
	if err != nil || !progress.KeepBlock {
		return "", err
	}
	return blockStaysKept, nil
}

// settleAbandonedRestore marks the cluster as partly restored when a restore that a person gives up may still run, and settles
// its write block as settleAbandonedBlock does.
func settleAbandonedRestore(tx *reform.TX, op *models.OmOperation, allow *bool) (string, bool, error) {
	restore, err := findRestore(tx.Querier, op.ID)
	if err != nil {
		return "", false, err
	}
	err = markAbandonedRestore(tx.Querier, op, restore)
	if err != nil {
		return "", false, err
	}
	return settleAbandonedBlock(tx, op, restore, allow)
}

// settleAbandonedBlock lifts the write block of a restore that a person gives up, or keeps it until somebody allows writes, and
// returns the lift and whether the block stays; without a wish it lifts only what guards data that surely did not change.
func settleAbandonedBlock(tx *reform.TX, op *models.OmOperation, restore *models.OmRestore, allow *bool) (string, bool, error) {
	if allow == nil {
		stays, err := writeBlockStays(tx.Querier, restore)
		if err != nil {
			return "", false, err
		}
		allow = new(stays == "")
	}
	block, err := findWriteBlock(tx.Querier, restore.ClusterID)
	if err != nil {
		return "", false, err
	}
	if *allow {
		lift, err := liftWriteBlock(tx, op, true)
		return lift, lift == "" && block != nil, err
	}
	err = refuseOpenLift(tx, op)
	if err != nil || block == nil {
		return "", false, err
	}
	progress, err := restoreProgressOf(restore)
	if err != nil {
		return "", false, err
	}
	progress.KeepBlock = true
	restore.Progress = encodeJSON(progress)
	err = tx.Update(restore)
	if err != nil {
		return "", false, fmt.Errorf("failed to record that the write block of restore %s stays: %w", op.ID, err)
	}
	return "", true, nil
}
