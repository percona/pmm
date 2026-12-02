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
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// importSteps returns the import's post-confirm catalogue: the admin-creds route creates PMM's automation
// user on the replica set, while the show-command route has the operator run createUser and dispatches none.
func importSteps(op *models.OmOperation) []StepPlan {
	params := importParamsOf(op)
	if params.Route != importRouteAdminCreds {
		return nil
	}
	return []StepPlan{{
		Phase:      importCreateUserPhase,
		Step:       importCreateUserStep,
		TargetKind: models.OmStepTargetReplicaSet,
		TargetID:   params.ReplicaSetID,
	}}
}

// importOnEnterRunning creates the cluster, members, secrets and owned items from the sealed plan when an
// import is confirmed; it lands once the import_check scan and report sealing exist.
func importOnEnterRunning(_ *reform.TX, _ *models.OmOperation) error {
	return status.Error(codes.Unimplemented, "import confirm is not yet implemented")
}

// importOnSucceeded flips the imported cluster to managed and deletes the operation-scoped administrator
// secret once the automation user is in place.
func importOnSucceeded(_ *reform.TX, _ *models.OmOperation) error {
	return status.Error(codes.Unimplemented, "import success is not yet implemented")
}

// importOnTerminal compensates a non-successful import by soft-deleting the rows it created and deleting
// the secrets it added, leaving the cluster monitored as before.
func importOnTerminal(_ *reform.TX, _ *models.OmOperation) error {
	return status.Error(codes.Unimplemented, "import compensation is not yet implemented")
}
