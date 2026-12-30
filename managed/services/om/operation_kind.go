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
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// OperationHook runs inside a driver transaction and must be idempotent.
type OperationHook func(tx *reform.TX, op *models.OmOperation) error

// ReopenHook names the steps a resume runs again; the driver adds a planned next attempt for each one whose
// newest attempt succeeded and keeps that attempt's record.
type ReopenHook func(q *reform.Querier, op *models.OmOperation) ([]StepKey, error)

// OperationAftermath runs a kind's post-commit side effects, which touch pmm-agent and the inventory
// app and so cannot run inside the finalize transaction. Best-effort: it returns no error.
type OperationAftermath func(ctx context.Context, op *models.OmOperation, fx OperationEffects)

// SealPlanHook lets a kind rewrite its sealed params from the checking facts (import expands a seed into
// its members); it MUST reach a fixpoint, returning Changed false once the plan is sealed for a fact set.
type SealPlanHook func(op *models.OmOperation, facts map[string]any, subjectFacts map[string]map[string]any) (SealOutcome, error)

// SealOutcome is a SealPlanHook's result; the driver honours Pending before Changed and reads Params only
// when Changed: Pending rescans, Changed reseals and bumps the plan revision, neither falls through.
type SealOutcome struct {
	Params  []byte
	Changed bool
	Pending bool
}

// AttentionPolicy declares which active attention reasons block a kind from entering running. A
// feature kind registers its own; the gate defaults an unregistered kind to blocked-by-any.
type AttentionPolicy struct {
	ExemptAll     bool
	ExemptReasons map[string]bool
	DeclaredPaths []string
}

// Exempt reports whether a kind ignores an attention reason entirely.
func (p AttentionPolicy) Exempt(reason string) bool {
	return p.ExemptAll || p.ExemptReasons[reason]
}

// ResolveAction is what a person does to an operation that waits for one.
type ResolveAction string

// What a person can do.
const (
	ResolveResume  ResolveAction = "resume"
	ResolveAbandon ResolveAction = "abandon"
	ResolveCancel  ResolveAction = "cancel"
)

// ResolveHook runs in the transaction of a person's action before it moves the operation; a gRPC status error refuses it.
type ResolveHook func(tx *reform.TX, op *models.OmOperation, action ResolveAction) error

// OperationKind is a feature kind's declaration: the knobs the driver reads instead of carrying
// kind-specific code. Later epics register kinds; this ticket ships only a test kind.
type OperationKind struct {
	Kind                    string
	ClusterLess             bool
	ConfirmsFor             func(models.OmOperationTrigger) bool
	ConfirmPhrase           func(op *models.OmOperation) string
	CancellableWhileRunning bool
	Resumable               bool
	// AbandonOnFailure ends a failed operation by itself, so it keeps no lock and waits for nobody.
	AbandonOnFailure      bool
	NonInterruptibleSteps map[string]bool
	LockSet               func(op *models.OmOperation) []LockResource
	Steps                 func(op *models.OmOperation) []StepPlan
	CheckSet              func(op *models.OmOperation) CheckSet
	Subjects              func(op *models.OmOperation) []CheckSubject
	// AgentNodes returns, by check subject, the nodes whose pmm-agent the check cannot do without; it ends early without one.
	AgentNodes     func(op *models.OmOperation) map[string]string
	RequiresVerify func(op *models.OmOperation) bool
	SealPlan       SealPlanHook
	// Replan returns the current plan before each judgement of the check, or nil when it stays as it is.
	Replan func(ctx context.Context, op *models.OmOperation) ([]byte, error)
	// PlanStale reports, under the locks as the operation starts, that the plan has to be made again.
	PlanStale func(ctx context.Context, tx *reform.TX, op *models.OmOperation) (bool, error)
	Deadline  time.Duration
	// DeadlineOf returns an operation's deadline where it depends on its plan, in place of Deadline.
	DeadlineOf      func(op *models.OmOperation) time.Duration
	ApprovalWindow  time.Duration
	Attention       AttentionPolicy
	AuthMethods     []string
	OnVerifyPending OperationHook
	// BeforeLocks runs in the start transaction before the operation takes its locks, and is undone when the start is not made.
	BeforeLocks    OperationHook
	OnEnterRunning OperationHook
	ReopenOnResume ReopenHook
	// BeforeResolve runs before a person's resume, abandon or cancel moves the operation, and may refuse it.
	BeforeResolve ResolveHook
	OnSucceeded   OperationHook
	// OnFailed runs when a running operation fails, which a resume can still take back.
	OnFailed       OperationHook
	OnTerminal     OperationHook
	AfterSucceeded OperationAftermath
}

// Confirms reports whether an operation of this kind confirms before running for a trigger.
func (k OperationKind) Confirms(trigger models.OmOperationTrigger) bool {
	if k.ConfirmsFor == nil {
		return false
	}
	return k.ConfirmsFor(trigger)
}

// deadline returns how long an operation of this kind may run.
func (k OperationKind) deadline(op *models.OmOperation) time.Duration {
	if k.DeadlineOf == nil {
		return k.Deadline
	}
	return k.DeadlineOf(op)
}

// beforeResolve runs the kind's hook of a person's action, if it has one.
func (k OperationKind) beforeResolve(tx *reform.TX, op *models.OmOperation, action ResolveAction) error {
	if k.BeforeResolve == nil {
		return nil
	}
	return k.BeforeResolve(tx, op, action)
}

// approvalExpiredBy is who an operation cancelled for waiting past its kind's approval window is cancelled by.
const approvalExpiredBy = "approval_window"

// deadlineFromNow returns the absolute deadline a duration from now, or nil when the kind sets none, so
// an operation created now is reaped once it outlives its kind's deadline.
func deadlineFromNow(d time.Duration) *time.Time {
	if d <= 0 {
		return nil
	}
	t := time.Now().Add(d)
	return &t
}

// confirmPhrase is the server-validated phrase this kind seals on an operation at confirmation
// time, empty when the kind requires none.
func (k OperationKind) confirmPhrase(op *models.OmOperation) string {
	if k.ConfirmPhrase == nil {
		return ""
	}
	return k.ConfirmPhrase(op)
}

// checkProfile returns the scan profile an operation's readiness facts are collected under.
func checkProfile(op *models.OmOperation) string {
	switch op.Kind {
	case allowWritesKind:
		return restoreRunProfile
	case releaseKind:
		if releaseParamsOf(op).KeepStorageKey {
			return scanProfileManaged
		}
		return pbmUninstallKind + "_check"
	}
	return op.Kind + "_check"
}

// OperationRegistry is the set of known operation kinds; a feature registers its kind here.
type OperationRegistry struct {
	kinds map[string]OperationKind
}

// NewOperationRegistry returns an empty registry.
func NewOperationRegistry() *OperationRegistry {
	return &OperationRegistry{kinds: make(map[string]OperationKind)}
}

// Register adds a kind, rejecting a blank or duplicate name.
func (r *OperationRegistry) Register(kind OperationKind) error {
	if kind.Kind == "" {
		return errors.New("operation registry: kind must not be empty")
	}
	_, exists := r.kinds[kind.Kind]
	if exists {
		return fmt.Errorf("operation registry: kind '%s' is already registered", kind.Kind)
	}
	r.kinds[kind.Kind] = kind
	return nil
}

// withApprovalWindow returns the registered kinds that set an approval window, by name.
func (r *OperationRegistry) withApprovalWindow() []OperationKind {
	var kinds []OperationKind
	for _, kind := range r.kinds {
		if kind.ApprovalWindow > 0 {
			kinds = append(kinds, kind)
		}
	}
	slices.SortFunc(kinds, func(a, b OperationKind) int { return strings.Compare(a.Kind, b.Kind) })
	return kinds
}

// abandonedOnFailure returns the names of the registered kinds whose failed operations end by themselves, sorted.
func (r *OperationRegistry) abandonedOnFailure() []string {
	var names []string
	for name, kind := range r.kinds {
		if kind.AbandonOnFailure {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// Kind returns a registered kind.
func (r *OperationRegistry) Kind(name string) (OperationKind, bool) {
	kind, ok := r.kinds[name]
	return kind, ok
}
