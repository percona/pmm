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

package alerting

import (
	"context"
	"math"
	"sort"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	alerting "github.com/percona/pmm/api/alerting/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services"
)

// thresholdScopeFromAPI converts a scope from the wire, defaulting to node.
//
// Cluster is carried by the schema, the resolver and the proto, but cannot be resolved
// yet, so it is rejected as unimplemented rather than as invalid.
func thresholdScopeFromAPI(scope alerting.ThresholdScope) (models.ThresholdScope, error) {
	switch scope {
	case alerting.ThresholdScope_THRESHOLD_SCOPE_UNSPECIFIED, alerting.ThresholdScope_THRESHOLD_SCOPE_NODE:
		return models.ThresholdScopeNode, nil
	case alerting.ThresholdScope_THRESHOLD_SCOPE_SERVICE:
		return models.ThresholdScopeService, nil
	case alerting.ThresholdScope_THRESHOLD_SCOPE_CLUSTER:
		return "", status.Error(codes.Unimplemented, "Cluster-scoped threshold overrides are not supported yet.")
	}

	// do not add `default:` to make exhaustive linter do its job

	return "", status.Errorf(codes.InvalidArgument, "Unknown threshold scope '%s'.", scope.String())
}

func thresholdScopeToAPI(scope models.ThresholdScope) alerting.ThresholdScope {
	switch scope {
	case models.ThresholdScopeNode:
		return alerting.ThresholdScope_THRESHOLD_SCOPE_NODE
	case models.ThresholdScopeService:
		return alerting.ThresholdScope_THRESHOLD_SCOPE_SERVICE
	case models.ThresholdScopeCluster:
		return alerting.ThresholdScope_THRESHOLD_SCOPE_CLUSTER
	}

	// do not add `default:` to make exhaustive linter do its job

	return alerting.ThresholdScope_THRESHOLD_SCOPE_UNSPECIFIED
}

func thresholdScopesToAPI(scopes []string) []alerting.ThresholdScope {
	res := make([]alerting.ThresholdScope, 0, len(scopes))
	for _, scope := range scopes {
		res = append(res, thresholdScopeToAPI(models.ThresholdScope(scope)))
	}

	return res
}

// checkThresholdTargetExists rejects an override aimed at something that is not there.
// A cluster is a label value rather than an inventory entity, so its existence cannot be
// checked - and should not be, since a cluster override may legitimately precede the
// services that will join it.
func checkThresholdTargetExists(q *reform.Querier, scope models.ThresholdScope, target string) error {
	switch scope {
	case models.ThresholdScopeNode:
		_, err := models.FindNodeByID(q, target)

		return err
	case models.ThresholdScopeService:
		_, err := models.FindServiceByID(q, target)

		return err
	case models.ThresholdScopeCluster:
		return nil
	}

	// do not add `default:` to make exhaustive linter do its job

	return nil
}

// thresholdLookups remembers the rules and targets one request has already read, so a
// batch that touches the same rule or target many times reads each once.
type thresholdLookups struct {
	rules   map[string]*models.AlertRule
	targets map[models.ThresholdTarget]struct{}
}

func newThresholdLookups() *thresholdLookups {
	return &thresholdLookups{
		rules:   make(map[string]*models.AlertRule),
		targets: make(map[models.ThresholdTarget]struct{}),
	}
}

func (l *thresholdLookups) rule(q *reform.Querier, ruleID string) (*models.AlertRule, error) {
	if rule, ok := l.rules[ruleID]; ok {
		return rule, nil
	}

	rule, err := models.FindAlertRuleByID(q, ruleID)
	if err != nil {
		return nil, err
	}

	l.rules[ruleID] = rule

	return rule, nil
}

func (l *thresholdLookups) checkTargetExists(q *reform.Querier, scope models.ThresholdScope, target string) error {
	key := models.ThresholdTarget{Scope: scope, Target: target}
	if _, ok := l.targets[key]; ok {
		return nil
	}

	err := checkThresholdTargetExists(q, scope, target)
	if err != nil {
		return err
	}

	l.targets[key] = struct{}{}

	return nil
}

// resolveThresholdRequest validates one set or clear against the rule registry, and
// returns the rule parameter it addresses. Checks run cheapest-first, so a malformed
// request never reaches the database.
func (l *thresholdLookups) resolveThresholdRequest(
	q *reform.Querier,
	scope models.ThresholdScope,
	target, ruleID, paramName string,
	value *float64,
) (models.AlertRuleParam, error) {
	var zero models.AlertRuleParam

	rule, err := l.rule(q, ruleID)
	if err != nil {
		return zero, err
	}

	// The registry only holds parameters that were overridable when the rule was
	// created, so a parameter missing here is either unknown or not overridable.
	param, ok := rule.Params[paramName]
	if !ok {
		return zero, status.Errorf(codes.NotFound,
			"Rule '%s' has no overridable parameter '%s'.", ruleID, paramName)
	}

	if !param.OverridableAt(scope) {
		return zero, status.Errorf(codes.InvalidArgument,
			"Parameter '%s' cannot be overridden at '%s' scope.", paramName, scope)
	}

	if value != nil {
		err = checkThresholdValue(paramName, param, *value)
		if err != nil {
			return zero, err
		}
	}

	err = l.checkTargetExists(q, scope, target)
	if err != nil {
		return zero, err
	}

	return param, nil
}

// checkThresholdValue guards the value at the API as well as the database. The column's
// CHECK rejects non-finite values too, but reaching it would surface as an opaque
// internal error rather than a bad request.
func checkThresholdValue(paramName string, param models.AlertRuleParam, value float64) error {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return status.Errorf(codes.InvalidArgument, "Threshold for '%s' must be a finite number.", paramName)
	}

	if param.Min != nil && value < *param.Min {
		return status.Errorf(codes.InvalidArgument,
			"Threshold for '%s' must be at least %v.", paramName, *param.Min)
	}

	if param.Max != nil && value > *param.Max {
		return status.Errorf(codes.InvalidArgument,
			"Threshold for '%s' must be at most %v.", paramName, *param.Max)
	}

	return nil
}

// thresholdFromResolved builds the API view of one parameter as it applies to one target.
func thresholdFromResolved(ruleID, paramName string, param models.AlertRuleParam, resolved models.ResolvedThreshold) *alerting.Threshold {
	threshold := &alerting.Threshold{
		RuleId:         ruleID,
		ParamName:      paramName,
		Summary:        param.Summary,
		Unit:           convertParamUnit(models.ParamUnit(param.Unit)),
		DefaultValue:   param.Default,
		EffectiveValue: resolved.Value,
		IsOverridden:   resolved.IsOverridden(),
		AllowedScopes:  thresholdScopesToAPI(param.Scopes),
	}

	if resolved.Source != nil {
		threshold.Scope = thresholdScopeToAPI(resolved.Source.Scope)
		threshold.Target = resolved.Source.Target
	}

	return threshold
}

// ListThresholds returns per-target threshold overrides.
func (s *Service) ListThresholds(_ context.Context, req *alerting.ListThresholdsRequest) (*alerting.ListThresholdsResponse, error) {
	settings, err := models.GetSettings(s.db)
	if err != nil {
		return nil, err
	}

	if !settings.IsAlertingEnabled() {
		return nil, services.ErrAlertingDisabled
	}

	// Converted before the transaction opens: it only reads the request, and a bad scope
	// should be rejected without taking a connection.
	scope, err := thresholdScopeFromAPI(req.Scope)
	if err != nil {
		return nil, err
	}

	var thresholds []*alerting.Threshold

	errTx := s.db.InTransaction(func(tx *reform.TX) error {
		rules, err := s.thresholdRules(tx.Querier, req.RuleId)
		if err != nil {
			return err
		}

		var listing thresholdListing
		if req.Target == "" {
			listing, err = loadAllThresholdOverrides(tx.Querier, req.RuleId)
		} else {
			listing, err = loadTargetThresholdOverrides(tx.Querier, scope, req.Target, req.RuleId)
		}

		if err != nil {
			return err
		}

		byRule := make(map[string][]*models.AlertRuleThresholdOverride, len(rules))
		for _, override := range listing.overrides {
			byRule[override.RuleID] = append(byRule[override.RuleID], override)
		}

		for _, rule := range rules {
			thresholds = append(thresholds,
				thresholdsForRule(rule, byRule[rule.RuleID], listing.inv, listing.targetName, scope)...)
		}

		return nil
	})
	if errTx != nil {
		return nil, errTx
	}

	sortThresholds(thresholds)

	return &alerting.ListThresholdsResponse{Thresholds: thresholds}, nil
}

// thresholdListing is what a listing resolves thresholds from: the override rows, the
// inventory naming their targets, and the requested target's join-label value, which is
// empty when every target is listed.
type thresholdListing struct {
	overrides  []*models.AlertRuleThresholdOverride
	inv        models.ThresholdInventory
	targetName string
}

// loadAllThresholdOverrides loads every override row, or every row of one rule.
func loadAllThresholdOverrides(q *reform.Querier, ruleID string) (thresholdListing, error) {
	var listing thresholdListing

	var err error
	if ruleID == "" {
		listing.overrides, err = models.FindAllThresholdOverrides(q)
	} else {
		listing.overrides, err = models.FindThresholdOverridesByRule(q, ruleID)
	}

	if err != nil {
		return listing, err
	}

	listing.inv, err = loadThresholdInventory(q, listing.overrides)

	return listing, err
}

// loadTargetThresholdOverrides loads the override rows that can reach one target.
func loadTargetThresholdOverrides(
	q *reform.Querier,
	scope models.ThresholdScope,
	target, ruleID string,
) (thresholdListing, error) {
	var listing thresholdListing

	chain := []models.ThresholdTarget{{Scope: scope, Target: target}}

	switch scope {
	case models.ThresholdScopeNode:
		node, err := models.FindNodeByID(q, target)
		if err != nil {
			return listing, err
		}

		listing.targetName = node.NodeName
		listing.inv.NodeNames = map[string]string{target: node.NodeName}

	case models.ThresholdScopeService:
		service, err := models.FindServiceByID(q, target)
		if err != nil {
			return listing, err
		}

		listing.targetName = service.ServiceName
		listing.inv.ServiceNames = map[string]string{target: service.ServiceName}

	case models.ThresholdScopeCluster:
		return listing, status.Error(codes.InvalidArgument, "Cluster is not a listable target.")
	}

	// do not add `default:` to make exhaustive linter do its job

	var err error

	listing.overrides, err = models.FindThresholdOverridesForTargets(q, chain, ruleID)

	return listing, err
}

// thresholdsForRule reports one registry row's thresholds. With no target it reports only
// what has actually been overridden; with a target it reports every parameter of the rule
// that can be overridden at the requested scope, falling back to that rule's own default
// where nothing overrides it.
func thresholdsForRule(
	rule *models.AlertRule,
	overrides []*models.AlertRuleThresholdOverride,
	inv models.ThresholdInventory,
	targetName string,
	scope models.ThresholdScope,
) []*alerting.Threshold {
	var thresholds []*alerting.Threshold

	for paramName, param := range rule.Params {
		// Listing a parameter the write path rejects puts a field in the UI that cannot
		// be saved, and one rejected row rolls back the whole batch.
		if targetName != "" && !param.OverridableAt(scope) {
			continue
		}

		resolved := models.ResolveThresholds(filterOverridesByParam(overrides, paramName), inv)

		if targetName == "" {
			for _, entry := range resolved {
				thresholds = append(thresholds, thresholdFromResolved(rule.RuleID, paramName, param, entry))
			}

			continue
		}

		entry, ok := resolved[targetName]
		if !ok {
			entry = models.ResolvedThreshold{Value: param.Default}
		}

		thresholds = append(thresholds, thresholdFromResolved(rule.RuleID, paramName, param, entry))
	}

	return thresholds
}

// thresholdRules returns the registry rows to report on, honouring an optional filter.
func (s *Service) thresholdRules(q *reform.Querier, ruleID string) ([]*models.AlertRule, error) {
	if ruleID != "" {
		rule, err := models.FindAlertRuleByID(q, ruleID)
		if err != nil {
			return nil, err
		}

		return []*models.AlertRule{rule}, nil
	}

	return models.FindAlertRules(q)
}

func filterOverridesByParam(overrides []*models.AlertRuleThresholdOverride, paramName string) []*models.AlertRuleThresholdOverride {
	filtered := make([]*models.AlertRuleThresholdOverride, 0, len(overrides))
	for _, override := range overrides {
		if override.ParamName == paramName {
			filtered = append(filtered, override)
		}
	}

	return filtered
}

// sortThresholds gives the response a stable order, since it is assembled from map
// iteration over a rule's parameters.
func sortThresholds(thresholds []*alerting.Threshold) {
	sort.Slice(thresholds, func(i, j int) bool {
		if thresholds[i].RuleId != thresholds[j].RuleId {
			return thresholds[i].RuleId < thresholds[j].RuleId
		}

		if thresholds[i].ParamName != thresholds[j].ParamName {
			return thresholds[i].ParamName < thresholds[j].ParamName
		}

		return thresholds[i].Target < thresholds[j].Target
	})
}

// SetThreshold overrides one rule parameter for one target.
func (s *Service) SetThreshold(ctx context.Context, req *alerting.SetThresholdRequest) (*alerting.SetThresholdResponse, error) {
	settings, err := models.GetSettings(s.db)
	if err != nil {
		return nil, err
	}

	if !settings.IsAlertingEnabled() {
		return nil, services.ErrAlertingDisabled
	}

	var threshold *alerting.Threshold

	errTx := s.db.InTransaction(func(tx *reform.TX) error {
		scope, err := thresholdScopeFromAPI(req.Scope)
		if err != nil {
			return err
		}

		param, err := newThresholdLookups().resolveThresholdRequest(tx.Querier, scope, req.Target, req.RuleId, req.ParamName, &req.Value)
		if err != nil {
			return err
		}

		override, err := models.UpsertThresholdOverride(tx.Querier, req.RuleId, req.ParamName, scope, req.Target, req.Value)
		if err != nil {
			return err
		}

		threshold = thresholdFromOverride(param, override)

		return nil
	})
	if errTx != nil {
		return nil, errTx
	}

	s.maybeReconcile(ctx)

	return &alerting.SetThresholdResponse{Threshold: threshold}, nil
}

// ClearThreshold removes an override so the target falls back to the rule's default.
func (s *Service) ClearThreshold(ctx context.Context, req *alerting.ClearThresholdRequest) (*alerting.ClearThresholdResponse, error) {
	settings, err := models.GetSettings(s.db)
	if err != nil {
		return nil, err
	}

	if !settings.IsAlertingEnabled() {
		return nil, services.ErrAlertingDisabled
	}

	errTx := s.db.InTransaction(func(tx *reform.TX) error {
		scope, err := thresholdScopeFromAPI(req.Scope)
		if err != nil {
			return err
		}

		_, err = newThresholdLookups().resolveThresholdRequest(tx.Querier, scope, req.Target, req.RuleId, req.ParamName, nil)
		if err != nil {
			return err
		}

		return models.ClearThresholdOverride(tx.Querier, req.RuleId, req.ParamName, scope, req.Target)
	})
	if errTx != nil {
		return nil, errTx
	}

	s.maybeReconcile(ctx)

	return &alerting.ClearThresholdResponse{}, nil
}

// BatchUpdateThresholds applies several set and clear operations in one transaction, so
// a client editing many rows at once never lands a partial result it cannot report.
func (s *Service) BatchUpdateThresholds(ctx context.Context, req *alerting.BatchUpdateThresholdsRequest) (*alerting.BatchUpdateThresholdsResponse, error) {
	settings, err := models.GetSettings(s.db)
	if err != nil {
		return nil, err
	}

	if !settings.IsAlertingEnabled() {
		return nil, services.ErrAlertingDisabled
	}

	thresholds := make([]*alerting.Threshold, 0, len(req.Updates))

	errTx := s.db.InTransaction(func(tx *reform.TX) error {
		thresholds = thresholds[:0]
		lookups := newThresholdLookups()

		for _, update := range req.Updates {
			scope, err := thresholdScopeFromAPI(update.Scope)
			if err != nil {
				return err
			}

			param, err := lookups.resolveThresholdRequest(tx.Querier, scope, update.Target, update.RuleId, update.ParamName, update.Value)
			if err != nil {
				return err
			}

			if update.Value == nil {
				err = models.ClearThresholdOverride(tx.Querier, update.RuleId, update.ParamName, scope, update.Target)
				if err != nil {
					return err
				}

				continue
			}

			override, err := models.UpsertThresholdOverride(tx.Querier, update.RuleId, update.ParamName, scope, update.Target, *update.Value)
			if err != nil {
				return err
			}

			thresholds = append(thresholds, thresholdFromOverride(param, override))
		}

		return nil
	})
	if errTx != nil {
		return nil, errTx
	}

	s.maybeReconcile(ctx)

	return &alerting.BatchUpdateThresholdsResponse{Thresholds: thresholds}, nil
}

// thresholdFromOverride reports a just-written override, the most specific one its target can have.
func thresholdFromOverride(param models.AlertRuleParam, override *models.AlertRuleThresholdOverride) *alerting.Threshold {
	return thresholdFromResolved(override.RuleID, override.ParamName, param,
		models.ResolvedThreshold{Value: override.Value, Source: override})
}
