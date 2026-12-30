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
	"slices"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// What a clean_pbm_records step does.
const (
	pbmRecordsRead  = "read"
	pbmRecordsClean = "clean"
)

// pbmReasonKeysLeft ends a clean-up after which PBM's records still hold keys.
const pbmReasonKeysLeft = "secrets_left"

// cleanedRecords is what a clean_pbm_records step counted in each of PBM's collections, never what it found.
type cleanedRecords struct {
	Collections []cleanedCollection `json:"collections"`
}

// cleanedCollection counts the documents of a collection with keys: those found, changed and left.
type cleanedCollection struct {
	Name    string `json:"name"`
	Found   int    `json:"found"`
	Changed int    `json:"changed"`
	// Left is unset when the answer does not say it.
	Left *int `json:"left"`
}

// left reports whether a collection still holds keys.
func (r cleanedRecords) left() bool {
	for _, collection := range r.Collections {
		if *collection.Left > 0 {
			return true
		}
	}
	return false
}

// pbmRecordsWithKeys are the collections of PBM's that can hold a storage or an encryption key.
var pbmRecordsWithKeys = []string{"pbmBackups", "pbmCmd", "pbmConfig"}

// complete reports whether the counts are of each of those collections and say what is left there.
func (r cleanedRecords) complete() bool {
	var names []string
	for _, collection := range r.Collections {
		if collection.Left == nil {
			return false
		}
		names = append(names, collection.Name)
	}
	slices.Sort(names)
	return slices.Equal(names, pbmRecordsWithKeys)
}

// runRecordsStep asks whether PBM works on the cluster before an uninstall touches a member, or clears the storage and encryption
// keys from PBM's records once the agents are gone.
func (e *pbmStepExecutor) runRecordsStep(
	ctx context.Context, stepName, idempotencyKey string, epoch int64, params pbmParams, ref pbmStepRef,
) (StepResultKind, []byte, error) {
	password, err := e.automationPassword(params)
	if err != nil {
		return "", nil, err
	}
	if len(ref.Targets) == 0 {
		ref.Targets = e.recordsTargets(ctx, params)
	}
	if len(ref.Targets) == 0 {
		return pbmStepResult(StepResultBlocked, pbmStepRef{Reason: pbmReasonNoAgentConnected})
	}
	action := pbmRecordsRead
	if stepName == pbmRecordsCleanStep {
		action = pbmRecordsClean
	}
	kind, found, err := e.readBackup(ctx, idempotencyKey, epoch, params, &ref, extensionsPbmHostStepRequest{
		StepKind: pbmHostStepCleanRecords,
		Params:   extensionsPbmHostStepParams{Action: action, Login: &writeBlockLogin{Username: params.AutomationUsername}},
		Secret:   &password,
	}, 0, 0)
	if isUnknownStep(err) {
		ref.Reason = pbmReasonExtensionsTooOld
		return pbmStepResult(StepResultFailed, ref)
	}
	if err != nil {
		return "", nil, err
	}
	if found != nil && action == pbmRecordsClean && found.Records.left() {
		kind, ref.Reason = StepResultFailed, pbmReasonKeysLeft
	}
	return pbmStepResult(kind, ref)
}

// isUnknownStep reports whether PMM Extensions refused a request because it does not know what it asks for.
func isUnknownStep(err error) bool {
	return slices.Contains([]codes.Code{codes.InvalidArgument, codes.Unimplemented}, status.Code(err))
}

// recordsTargets returns the members PMM has a way to, the primary first, as only that one can change PBM's records.
func (e *pbmStepExecutor) recordsTargets(ctx context.Context, params pbmParams) []int {
	primary := e.primaryIndex(ctx, params)
	var targets []int
	for i, member := range params.Members {
		switch {
		case member.ExecutorHost == "":
		case i == primary:
			targets = append([]int{i}, targets...)
		default:
			targets = append(targets, i)
		}
	}
	return targets
}

// deleteClusterStorageKey deletes the storage key typed for the cluster itself; one of its project or of all clusters stays.
func deleteClusterStorageKey(tx *reform.TX, clusterID string) error {
	target := models.ClusterSettingTarget(clusterID)
	err := models.LockOmSettingScope(tx.Querier, target)
	if err != nil {
		return err
	}
	_, err = models.DropOmSettingOverride(tx.Querier, target, backupCredentialsKey)
	return err
}
