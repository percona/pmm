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

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// Findings on collections that were renamed or dropped while a backup ran.
const (
	restoreFindingAtRisk         = backupWarningAtRisk
	restoreFindingMayStop        = backupWarningMayStop
	restoreFindingRenamesUnknown = "renames_unknown"
	restoreFindingMayStopUnknown = "restore_may_stop_unknown"
)

// backupRisks are the namespaces that make a backup doubtful, each list nil when it is not known.
type backupRisks struct {
	// AtRisk are the namespaces of which the backup may lack data.
	AtRisk *[]string
	// MayStop are the namespaces that can stop a restore after it dropped the current data.
	MayStop *[]string
}

// findBackupRisks returns what the manifest of a backup says of its risks; without a manifest they are not known.
func findBackupRisks(q *reform.Querier, backupID string) (backupRisks, error) {
	manifest := &models.OmBackupManifest{}
	err := q.FindByPrimaryKeyTo(manifest, backupID)
	if errors.Is(err, reform.ErrNoRows) {
		return backupRisks{}, nil
	}
	if err != nil {
		return backupRisks{}, fmt.Errorf("failed to read the manifest of backup %s: %w", backupID, err)
	}
	return risksOf(manifest)
}

// risksOf decodes the risks a manifest names.
func risksOf(manifest *models.OmBackupManifest) (backupRisks, error) {
	var risks backupRisks
	for _, list := range []struct {
		encoded []byte
		into    **[]string
	}{{manifest.NamespacesAtRisk, &risks.AtRisk}, {manifest.RestoreMayStop, &risks.MayStop}} {
		if list.encoded == nil {
			continue
		}
		err := json.Unmarshal(list.encoded, list.into)
		if err != nil {
			return backupRisks{}, fmt.Errorf("failed to decode the risks of backup %s: %w", manifest.BackupID, err)
		}
	}
	return risks, nil
}

// recordedRisks returns the risks a manifest step read, and for a list it could not tell the one an earlier read did.
func recordedRisks(tx *reform.TX, backupID string, found *pbmHostStepResult) (backupRisks, error) {
	risks := backupRisks{AtRisk: found.NamespacesAtRisk, MayStop: found.RestoreMayStop}
	earlier, err := findBackupRisks(tx.Querier, backupID)
	if err != nil {
		return risks, err
	}
	if risks.AtRisk == nil {
		risks.AtRisk = earlier.AtRisk
	}
	if risks.MayStop == nil {
		risks.MayStop = earlier.MayStop
	}
	return risks, nil
}

// findings returns what to know of the risks before a restore; they name namespaces, so they are for admins only.
func (r backupRisks) findings() []restoreFinding {
	var findings []restoreFinding
	switch {
	case r.AtRisk == nil:
		findings = append(findings, restoreFinding{Code: restoreFindingRenamesUnknown, Text: "PMM could not tell whether collections were " +
			"renamed while the backup ran; if they were, the backup may lack data of them"})
	case len(*r.AtRisk) > 0:
		findings = append(findings, restoreFinding{Code: restoreFindingAtRisk, Text: fmt.Sprintf("collections were renamed while the backup "+
			"ran, so it may lack data of %s; prefer another backup, or take a new one", pbmNamedHosts(*r.AtRisk))})
	}
	switch {
	case r.MayStop == nil:
		findings = append(findings, restoreFinding{Code: restoreFindingMayStopUnknown, Text: "PMM could not tell whether a collection that was " +
			"renamed or dropped while the backup ran can stop the restore; if one can, the restore fails after the current data is deleted"})
	case len(*r.MayStop) > 0:
		findings = append(findings, restoreFinding{Code: restoreFindingMayStop, Text: fmt.Sprintf("collections were renamed or dropped while "+
			"the backup ran (%s), so the restore can fail after the current data is deleted; choose another backup", pbmNamedHosts(*r.MayStop))})
	}
	return findings
}

// GetBackupRisks returns the namespaces that were renamed or dropped while a backup ran; it is admin-only, since it names them.
func (s *Service) GetBackupRisks(ctx context.Context, req *omv1.GetBackupRisksRequest) (*omv1.GetBackupRisksResponse, error) {
	q := s.db.WithContext(ctx)
	backup, err := findListedBackup(q, req.GetBackupId())
	if err != nil {
		return nil, err
	}
	risks, err := findBackupRisks(q, backup.ID)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	resp := &omv1.GetBackupRisksResponse{NamespacesAtRiskKnown: risks.AtRisk != nil, RestoreMayStopKnown: risks.MayStop != nil}
	if risks.AtRisk != nil {
		resp.NamespacesAtRisk = *risks.AtRisk
	}
	if risks.MayStop != nil {
		resp.RestoreMayStop = *risks.MayStop
	}
	return resp, nil
}
