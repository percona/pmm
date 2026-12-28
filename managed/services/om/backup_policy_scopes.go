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
	"encoding/json"
	"errors"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

var (
	errNotAProject        = status.Error(codes.InvalidArgument, "project_id is not a live project")
	errNotAManagedCluster = status.Error(codes.InvalidArgument, "cluster_id is not a managed cluster")
)

// policyScopeChange makes one scope use a policy or inherit again.
type policyScopeChange struct {
	target models.OmSettingTarget
	use    bool
	// previous is the scope's own choice that the change is based on, empty for none.
	previous string
}

// policyScopeChanges checks the requested changes against each other and each by itself.
func policyScopeChanges(requested []*omv1.BackupPolicyScopeChange) ([]policyScopeChange, error) {
	named := make(map[string]struct{}, len(requested))
	changes := make([]policyScopeChange, 0, len(requested))
	for _, one := range requested {
		change := policyScopeChange{target: models.GlobalSettingTarget(), use: one.GetUse(), previous: one.GetPrevious()}
		switch {
		case one.ProjectId != nil && one.ClusterId != nil:
			return nil, status.Error(codes.InvalidArgument, "set only one of cluster_id or project_id")
		case one.ProjectId != nil:
			if !models.IsUUID(one.GetProjectId()) {
				return nil, errNotAProject
			}
			change.target = models.ProjectSettingTarget(one.GetProjectId())
		case one.ClusterId != nil:
			if !models.IsUUID(one.GetClusterId()) {
				return nil, errNotAManagedCluster
			}
			change.target = models.ClusterSettingTarget(one.GetClusterId())
		}
		// No project and cluster have the same id.
		id := one.GetProjectId() + one.GetClusterId()
		if _, taken := named[id]; taken {
			return nil, status.Error(codes.InvalidArgument, "a scope is named twice")
		}
		named[id] = struct{}{}
		changes = append(changes, change)
	}
	return changes, nil
}

// lockPolicyScopes locks the scopes of changes, before the policy as every assignment does, and refuses a scope that cannot have
// a policy and a change that is based on another choice than the scope has.
func lockPolicyScopes(q *reform.Querier, changes []policyScopeChange) error {
	if len(changes) == 0 {
		return nil
	}
	targets := make([]models.OmSettingTarget, len(changes))
	for i, change := range changes {
		targets[i] = change.target
	}
	lockErr := models.LockOmSettingWrites(q, targets...)
	// A project that is gone is refused by its name, once the scopes are listed.
	_, gone := errors.AsType[*models.InvalidArgumentError](lockErr)
	if lockErr != nil && !gone {
		return lockErr
	}
	scopes, err := models.ListOmScopeSettings(q, backupPolicyKey)
	if err != nil {
		return err
	}
	stored := make(map[string]models.OmScopeSetting, len(scopes))
	for _, scope := range scopes {
		stored[cmp.Or(scope.ClusterID, scope.ProjectID)] = scope
	}
	for _, change := range changes {
		scope, ok := stored[change.target.ClusterID()+change.target.ProjectID()]
		if !ok {
			return refuseGoneScope(q, change.target)
		}
		if ownPolicy(scope.Value) != change.previous {
			return status.Errorf(codes.Aborted, "the backup policy of %s changed since it was read; read it again and repeat the change", scopeText(scope))
		}
	}
	return lockErr
}

// refuseGoneScope refuses a project that is not live or a cluster that is not managed, by its name when PMM knows it.
func refuseGoneScope(q *reform.Querier, target models.OmSettingTarget) error {
	name, err := models.FindOmScopeName(q, target)
	if err != nil && !errors.Is(err, models.ErrNotFound) {
		return err
	}
	known := err == nil
	switch {
	case target.ProjectID() != "" && known:
		return status.Errorf(codes.Aborted, "project '%s' is not a live project; read the backup policies again and repeat the change", name)
	case target.ProjectID() != "":
		return errNotAProject
	case known:
		return status.Errorf(codes.Aborted, "cluster '%s' is not a managed cluster; read the backup policies again and repeat the change", name)
	default:
		return errNotAManagedCluster
	}
}

// writePolicyScopes makes the scopes of changes, which lockPolicyScopes locked, use a policy or inherit again, and returns whether
// a setting changed, which brought the schedules up to date.
func (s *Service) writePolicyScopes(q *reform.Querier, policyID string, changes []policyScopeChange) (bool, error) {
	settings := make([]models.OmScopedSetting, len(changes))
	for i, change := range changes {
		settings[i].Target = change.target
		if change.use {
			settings[i].Value = encodeJSON(policyID)
		}
	}
	return models.SetOmSettingAtScopes(q, s.settingsRegistry, settingsPrincipal, backupPolicyKey, settings)
}

// writePolicyScopesAndSync writes the scopes of a changed policy and brings the schedules up to date once.
func (s *Service) writePolicyScopesAndSync(q *reform.Querier, policyID string, changes []policyScopeChange) error {
	synced, err := s.writePolicyScopes(q, policyID, changes)
	if err != nil || synced {
		return err
	}
	return syncBackupSchedules(q, s.settingsRegistry, models.Now)
}

// ownPolicy returns what a scope sets as its policy, empty for nothing; a value that is no text comes as it is stored.
func ownPolicy(value json.RawMessage) string {
	var policy string
	err := json.Unmarshal(value, &policy)
	if err != nil {
		return string(value)
	}
	return policy
}

func scopeText(scope models.OmScopeSetting) string {
	switch {
	case scope.ClusterID != "":
		return fmt.Sprintf("cluster '%s'", scope.Name)
	case scope.ProjectID != "":
		return fmt.Sprintf("project '%s'", scope.Name)
	default:
		return "the global settings"
	}
}

// policyScopes returns what every scope sets as its policy itself.
func policyScopes(q *reform.Querier) ([]*omv1.BackupPolicyScope, error) {
	scopes, err := models.ListOmScopeSettings(q, backupPolicyKey)
	if err != nil {
		return nil, err
	}
	out := make([]*omv1.BackupPolicyScope, len(scopes))
	for i, scope := range scopes {
		out[i] = &omv1.BackupPolicyScope{
			ProjectId: scope.ProjectID, ClusterId: scope.ClusterID, Name: scope.Name, Policy: ownPolicy(scope.Value),
		}
	}
	return out, nil
}
