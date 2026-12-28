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

	"github.com/lib/pq"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/om/duetime"
)

// ListBackupPolicies returns the backup policies with their rules and the clusters each applies to.
func (s *Service) ListBackupPolicies(ctx context.Context, _ *omv1.ListBackupPoliciesRequest) (*omv1.ListBackupPoliciesResponse, error) {
	q := s.db.WithContext(ctx)
	policies, err := models.ListOmBackupPolicies(q)
	if err != nil {
		return nil, backupPolicyError(err)
	}
	clusters, err := s.clustersByPolicy(q)
	if err != nil {
		return nil, backupPolicyError(err)
	}
	rules, err := models.ListLiveOmBackupPolicyRules(q)
	if err != nil {
		return nil, backupPolicyError(err)
	}
	rulesOf := make(map[string][]*models.OmBackupPolicyRule, len(policies))
	for _, rule := range rules {
		rulesOf[rule.PolicyID] = append(rulesOf[rule.PolicyID], rule)
	}
	out := make([]*omv1.BackupPolicy, 0, len(policies))
	for _, policy := range policies {
		out = append(out, backupPolicyToProto(policy, rulesOf[policy.ID], clusters[policy.ID], models.Now()))
	}
	scopes, err := policyScopes(q)
	if err != nil {
		return nil, backupPolicyError(err)
	}
	return &omv1.ListBackupPoliciesResponse{Policies: out, Scopes: scopes}, nil
}

// GetBackupPolicy returns one backup policy with its rules and the clusters it applies to.
func (s *Service) GetBackupPolicy(ctx context.Context, req *omv1.GetBackupPolicyRequest) (*omv1.GetBackupPolicyResponse, error) {
	policy, err := s.readBackupPolicy(s.db.WithContext(ctx), req.GetPolicyId())
	if err != nil {
		return nil, backupPolicyError(err)
	}
	return &omv1.GetBackupPolicyResponse{Policy: policy}, nil
}

// CreateBackupPolicy creates a backup policy with its rules and makes scopes use it.
func (s *Service) CreateBackupPolicy(ctx context.Context, req *omv1.CreateBackupPolicyRequest) (*omv1.CreateBackupPolicyResponse, error) {
	name, err := policyName(req.GetName())
	if err != nil {
		return nil, err
	}
	inputs, err := policyRuleInputs(req.GetRules())
	if err != nil {
		return nil, err
	}
	scopes, err := policyScopeChanges(req.GetScopes())
	if err != nil {
		return nil, err
	}
	var created *omv1.BackupPolicy
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		err := lockPolicyScopes(tx.Querier, scopes)
		if err != nil {
			return err
		}
		policy := &models.OmBackupPolicy{
			Name: name, Description: req.GetDescription(), Enabled: req.Enabled == nil || req.GetEnabled(), Version: 1,
		}
		err = tx.Insert(policy)
		if err != nil {
			return err
		}
		_, err = writePolicyRules(tx, policy.ID, nil, inputs, false)
		if err != nil {
			return err
		}
		_, err = s.writePolicyScopes(tx.Querier, policy.ID, scopes)
		if err != nil {
			return err
		}
		created, err = s.readBackupPolicy(tx.Querier, policy.ID)
		return err
	})
	if err != nil {
		return nil, backupPolicyError(err)
	}
	return &omv1.CreateBackupPolicyResponse{Policy: created}, nil
}

// UpdateBackupPolicy changes a backup policy, its rules, which keep their ids when they stay, and the scopes that use it.
func (s *Service) UpdateBackupPolicy(ctx context.Context, req *omv1.UpdateBackupPolicyRequest) (*omv1.UpdateBackupPolicyResponse, error) {
	var updated *omv1.BackupPolicy
	err := s.changeBackupPolicy(ctx, req, func(tx *reform.TX, deletions *omv1.PreviewBackupPolicyUpdateResponse) error {
		if deletions.GetDigest() != req.GetConfirmedDigest() {
			return status.Errorf(codes.FailedPrecondition, "this change deletes %d backups, now or after the next good one, and not the ones confirmed; preview it again",
				deletions.GetTotalBackups())
		}
		var err error
		updated, err = s.readBackupPolicy(tx.Querier, req.GetPolicyId())
		return err
	})
	if err != nil {
		return nil, backupPolicyError(err)
	}
	return &omv1.UpdateBackupPolicyResponse{Policy: updated}, nil
}

// errOnlyPreviewed undoes a change to a backup policy that was only to be previewed.
var errOnlyPreviewed = errors.New("the change was only previewed")

// PreviewBackupPolicyUpdate makes a change to a backup policy, counts the backups it deletes and undoes it.
func (s *Service) PreviewBackupPolicyUpdate(
	ctx context.Context, req *omv1.PreviewBackupPolicyUpdateRequest,
) (*omv1.PreviewBackupPolicyUpdateResponse, error) {
	var counted *omv1.PreviewBackupPolicyUpdateResponse
	err := s.changeBackupPolicy(ctx, req.GetUpdate(), func(_ *reform.TX, deletions *omv1.PreviewBackupPolicyUpdateResponse) error {
		counted = deletions
		return errOnlyPreviewed
	})
	if !errors.Is(err, errOnlyPreviewed) {
		return nil, backupPolicyError(err)
	}
	return counted, nil
}

// changeBackupPolicy changes a backup policy, its rules and its scopes, and commits when finish, which gets what the change deletes,
// returns no error.
func (s *Service) changeBackupPolicy(
	ctx context.Context, req *omv1.UpdateBackupPolicyRequest, finish func(*reform.TX, *omv1.PreviewBackupPolicyUpdateResponse) error,
) error {
	inputs, err := policyRuleInputs(req.GetRules())
	if err != nil {
		return err
	}
	var name string
	if req.Name != nil {
		name, err = policyName(req.GetName())
		if err != nil {
			return err
		}
	}
	scopes, err := policyScopeChanges(req.GetScopes())
	if err != nil {
		return err
	}
	return s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		err := lockPolicyScopes(tx.Querier, scopes)
		if err != nil {
			return err
		}
		policy, err := models.LockOmBackupPolicy(tx, req.GetPolicyId())
		if err != nil {
			return err
		}
		if policy.Version != req.GetVersion() {
			return status.Error(codes.Aborted, "the backup policy changed since it was read; read it again and repeat the change")
		}
		rules, err := models.ListOmBackupPolicyRules(tx.Querier, policy.ID)
		if err != nil {
			return err
		}
		deletionsNow, err := s.watchPolicy(tx.Querier, policy.ID, rules)
		if err != nil {
			return err
		}
		switchedOn := !policy.Enabled && req.GetEnabled()
		changePolicyFields(policy, req, name)
		err = tx.Update(policy)
		if err != nil {
			return err
		}
		moved, err := writePolicyRules(tx, policy.ID, rules, inputs, switchedOn)
		if err != nil {
			return err
		}
		err = s.writePolicyScopesAndSync(tx.Querier, policy.ID, scopes)
		if err != nil {
			return err
		}
		err = models.UnjudgeOmBackupSchedulesOfRules(tx, moved)
		if err != nil {
			return err
		}
		deletions, err := deletionsNow(tx)
		if err != nil {
			return err
		}
		return finish(tx, deletions)
	})
}

// changePolicyFields sets the checked name and what else a request says of a policy itself, as its next version.
func changePolicyFields(policy *models.OmBackupPolicy, req *omv1.UpdateBackupPolicyRequest, name string) {
	if req.Name != nil {
		policy.Name = name
	}
	if req.Description != nil {
		policy.Description = req.GetDescription()
	}
	if req.Enabled != nil {
		policy.Enabled = req.GetEnabled()
	}
	policy.Version++
}

// DeleteBackupPolicy deletes a backup policy that no scope uses; its rows stay, so its backups can still name its rules.
func (s *Service) DeleteBackupPolicy(ctx context.Context, req *omv1.DeleteBackupPolicyRequest) (*omv1.DeleteBackupPolicyResponse, error) {
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		policy, err := models.LockOmBackupPolicy(tx, req.GetPolicyId())
		if err != nil {
			return err
		}
		// An assignment share-locks the policy until it commits, so this count sees every assignment there is.
		uses, err := models.CountOmSettingUses(tx.Querier, backupPolicyKey, encodeJSON(policy.ID))
		if err != nil {
			return err
		}
		if text := policyUsesText(uses); text != "" {
			return status.Errorf(codes.FailedPrecondition, "the backup policy is used by %s; choose another policy there first", text)
		}
		policy.RemovedAt = new(models.Now())
		err = tx.Update(policy)
		if err != nil {
			return err
		}
		return models.RemoveOmBackupPolicyRules(tx, policy.ID, *policy.RemovedAt)
	})
	if err != nil {
		return nil, backupPolicyError(err)
	}
	return &omv1.DeleteBackupPolicyResponse{}, nil
}

// policyUsesText names how many scopes use a policy, or "" for none.
func policyUsesText(uses models.OmSettingUses) string {
	var parts []string
	if uses.Global {
		parts = append(parts, "the global settings")
	}
	for _, scope := range []struct {
		count int
		noun  string
	}{{uses.Projects, "project"}, {uses.Clusters, "cluster"}} {
		switch {
		case scope.count == 1:
			parts = append(parts, "1 "+scope.noun)
		case scope.count > 1:
			parts = append(parts, fmt.Sprintf("%d %ss", scope.count, scope.noun))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	last := len(parts) - 1
	if last == 0 {
		return parts[0]
	}
	return strings.Join(parts[:last], ", ") + " and " + parts[last]
}

// policyName returns a policy's name without the spaces around it, refusing a blank one.
func policyName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", status.Error(codes.InvalidArgument, "the policy name must not be blank")
	}
	return name, nil
}

// policyRuleInput is a requested rule that passed the checks a request alone decides.
type policyRuleInput struct {
	id         string
	name       string
	enabled    *bool
	cron       string
	timeZone   string
	keepLast   *int
	keepDays   *int
	startLimit *int
}

// policyRuleInputs checks the rules of a request against each other and each by itself.
func policyRuleInputs(rules []*omv1.BackupPolicyRuleInput) ([]policyRuleInput, error) {
	if len(rules) == 0 {
		return nil, status.Error(codes.InvalidArgument, "a policy needs at least one rule")
	}
	names, ids := make(map[string]struct{}, len(rules)), make(map[string]struct{}, len(rules))
	inputs := make([]policyRuleInput, 0, len(rules))
	for _, rule := range rules {
		input := policyRuleInput{
			id: rule.GetRuleId(), name: strings.TrimSpace(rule.GetName()), enabled: rule.Enabled,
			cron: strings.Join(strings.Fields(rule.GetCron()), " "), timeZone: rule.GetTimeZone(),
			keepLast: intOf(rule.KeepLast), keepDays: intOf(rule.KeepDays), startLimit: intOf(rule.StartLimitMinutes),
		}
		if input.name == "" {
			return nil, status.Error(codes.InvalidArgument, "a rule name must not be blank")
		}
		if _, taken := names[input.name]; taken {
			return nil, status.Errorf(codes.InvalidArgument, "two rules are named '%s'", input.name)
		}
		names[input.name] = struct{}{}
		if input.id != "" {
			if _, taken := ids[input.id]; taken {
				return nil, status.Error(codes.InvalidArgument, "two rules have the same rule_id")
			}
			ids[input.id] = struct{}{}
		}
		if (input.keepLast == nil) == (input.keepDays == nil) {
			return nil, status.Errorf(codes.InvalidArgument, "rule '%s': set one of keep_last or keep_days", input.name)
		}
		_, err := duetime.Parse(input.cron, input.timeZone)
		if err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "rule '%s': %s", input.name, err)
		}
		inputs = append(inputs, input)
	}
	return inputs, nil
}

func intOf(v *int32) *int {
	if v == nil {
		return nil
	}
	return new(int(*v))
}

// writePolicyRules makes the requested rules the policy's: it changes the ones named by id, adds the ones without an id
// and removes the rest, and returns the ids of those whose schedule counts from now; with switchedOn, the policy was off.
func writePolicyRules(
	tx *reform.TX, policyID string, current []*models.OmBackupPolicyRule, inputs []policyRuleInput, switchedOn bool,
) ([]string, error) {
	now := models.Now()
	stored := make(map[string]*models.OmBackupPolicyRule, len(current))
	for _, rule := range current {
		stored[rule.ID] = rule
	}
	var moved []string
	for position, input := range inputs {
		if input.id == "" {
			rule := &models.OmBackupPolicyRule{
				PolicyID: policyID, BackupType: models.OmBackupTypeLogical, Enabled: true,
				StartLimitMinutes: models.OmBackupStartLimitDefault, ScheduleSince: now,
			}
			input.applyTo(rule, position)
			err := tx.Insert(rule)
			if err != nil {
				return nil, err
			}
			continue
		}
		rule, ok := stored[input.id]
		if !ok {
			return nil, status.Errorf(codes.InvalidArgument, "rule '%s': rule_id is not a rule of this policy", input.name)
		}
		delete(stored, input.id)
		wasOn, cron, zone := rule.Enabled, rule.Cron, rule.TimeZone
		input.applyTo(rule, position)
		if switchedOn || (!wasOn && rule.Enabled) || rule.Cron != cron || rule.TimeZone != zone {
			rule.ScheduleSince = now
			moved = append(moved, rule.ID)
		}
		err := tx.Update(rule)
		if err != nil {
			return nil, err
		}
	}
	for _, rule := range stored {
		rule.RemovedAt = &now
		err := tx.Update(rule)
		if err != nil {
			return nil, err
		}
	}
	return moved, nil
}

// applyTo sets what the request says on a rule and leaves what it does not say.
func (i policyRuleInput) applyTo(rule *models.OmBackupPolicyRule, position int) {
	rule.Position, rule.Name, rule.Cron, rule.TimeZone = position, i.name, i.cron, i.timeZone
	rule.KeepLast, rule.KeepDays = i.keepLast, i.keepDays
	if i.enabled != nil {
		rule.Enabled = *i.enabled
	}
	if i.startLimit != nil {
		rule.StartLimitMinutes = *i.startLimit
	}
}

// readBackupPolicy reads one policy with its rules and clusters.
func (s *Service) readBackupPolicy(q *reform.Querier, policyID string) (*omv1.BackupPolicy, error) {
	policy, err := models.FindOmBackupPolicy(q, policyID)
	if err != nil {
		return nil, err
	}
	rules, err := models.ListOmBackupPolicyRules(q, policy.ID)
	if err != nil {
		return nil, err
	}
	clusters, err := s.clustersByPolicy(q)
	if err != nil {
		return nil, err
	}
	return backupPolicyToProto(policy, rules, clusters[policy.ID], models.Now()), nil
}

// clustersByPolicy returns the managed clusters each policy applies to, by policy id.
func (s *Service) clustersByPolicy(q *reform.Querier) (map[string][]models.OmClusterSetting, error) {
	settings, err := models.ListOmClusterSettings(q, s.settingsRegistry, backupPolicyKey, "")
	if err != nil {
		return nil, err
	}
	out := make(map[string][]models.OmClusterSetting)
	for _, setting := range settings {
		var id string
		err = json.Unmarshal(setting.Value, &id)
		if err != nil {
			// The cluster's schedule says so, and no policy applies there.
			continue
		}
		out[id] = append(out[id], setting)
	}
	return out, nil
}

// backupPolicyToProto maps a policy, with the rules' next due times after now, to its proto form.
func backupPolicyToProto(
	policy *models.OmBackupPolicy, rules []*models.OmBackupPolicyRule, clusters []models.OmClusterSetting, now time.Time,
) *omv1.BackupPolicy {
	p := &omv1.BackupPolicy{
		PolicyId: policy.ID, Name: policy.Name, Description: policy.Description, Enabled: policy.Enabled, Version: policy.Version,
	}
	for _, rule := range rules {
		p.Rules = append(p.Rules, &omv1.BackupPolicyRule{
			RuleId: rule.ID, Name: rule.Name, Enabled: rule.Enabled, Cron: rule.Cron, TimeZone: rule.TimeZone, Type: rule.BackupType,
			KeepLast: int32Of(rule.KeepLast), KeepDays: int32Of(rule.KeepDays),
			StartLimitMinutes: int32(rule.StartLimitMinutes), //nolint:gosec
			NextDueAt:         nextDueAt(policy, rule, now),
		})
	}
	for _, cluster := range clusters {
		p.Clusters = append(p.Clusters, &omv1.BackupPolicyCluster{
			ClusterId: cluster.ClusterID, Name: cluster.ClusterName, Source: sourceToProto(cluster.Source),
		})
	}
	return p
}

// nextDueAt returns when a rule is due after now, or nil while it is off or its time zone is not known here.
func nextDueAt(policy *models.OmBackupPolicy, rule *models.OmBackupPolicyRule, now time.Time) *timestamppb.Timestamp {
	if !policy.Enabled || !rule.Enabled {
		return nil
	}
	schedule, err := duetime.Parse(rule.Cron, rule.TimeZone)
	if err != nil {
		return nil
	}
	return timestamppb.New(schedule.Next(now))
}

func int32Of(v *int) *int32 {
	if v == nil {
		return nil
	}
	return new(int32(*v)) //nolint:gosec
}

// backupPolicyError maps an error of a policy call to its gRPC status.
func backupPolicyError(err error) error {
	if errors.Is(err, models.ErrNotFound) {
		return status.Error(codes.NotFound, "backup policy not found")
	}
	if _, ok := status.FromError(err); ok {
		return err
	}
	if refused, ok := errors.AsType[*models.InvalidArgumentError](err); ok {
		return status.Error(codes.InvalidArgument, refused.Details)
	}
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" && pqErr.Constraint == "om_backup_policies_live_name" {
		return status.Error(codes.AlreadyExists, "a backup policy with that name already exists")
	}
	return status.Error(codes.Internal, err.Error())
}
