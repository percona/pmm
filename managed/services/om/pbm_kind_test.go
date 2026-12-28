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
	"encoding/json"
	"testing"

	goversion "github.com/hashicorp/go-version"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
)

// pbmTestParams is a sealed plan with two members that take a host step and one that does not.
func pbmTestParams() pbmParams {
	return pbmParams{
		ClusterID: "c-1", ReplicaSetID: "rs-1", ReplicaSetName: "rs0", PbmVersion: defaultPBMVersion,
		Members: []pbmMember{
			{MemberID: "m-1", Host: "mongo-1", ServiceID: "s-1", HostStep: true},
			{MemberID: "m-2", Host: "mongo-2", ServiceID: "s-2", HostStep: true},
			{MemberID: "m-3", Host: "mongo-3", ServiceID: "s-3"},
		},
	}
}

func pbmTestOp(t *testing.T, kind string, params pbmParams) *models.OmOperation {
	t.Helper()
	encoded, err := json.Marshal(params)
	require.NoError(t, err)
	return &models.OmOperation{ID: "op-1", Kind: kind, Params: encoded}
}

func TestPbmKinds(t *testing.T) {
	install, uninstall := PbmInstallKind(), PbmUninstallKind()

	t.Run("both use the spec's dotted names and resume, with the same deadline", func(t *testing.T) {
		assert.Equal(t, "pbm.install", install.Kind)
		assert.Equal(t, "pbm.uninstall", uninstall.Kind)
		for _, kind := range []OperationKind{install, uninstall} {
			assert.True(t, kind.Resumable)
			assert.Equal(t, pbmDeadline, kind.Deadline)
			assert.True(t, kind.Attention.ExemptAll)
			assert.Equal(t, []string{"admin"}, kind.AuthMethods)
		}
	})

	t.Run("only uninstall waits for confirmation", func(t *testing.T) {
		assert.False(t, install.Confirms(models.OmTriggerUser))
		assert.True(t, uninstall.Confirms(models.OmTriggerUser))
	})

	t.Run("only uninstall has an enter-running hook", func(t *testing.T) {
		assert.Nil(t, install.OnEnterRunning)
		assert.NotNil(t, uninstall.OnEnterRunning)
	})

	t.Run("both hold only the cluster's exclusive backup lock", func(t *testing.T) {
		op := pbmTestOp(t, pbmInstallKind, pbmTestParams())
		want := []LockResource{{Kind: "pbm_op", ID: "c-1", Mode: models.OmLockExclusive}}
		assert.Equal(t, want, install.LockSet(op))
		assert.Equal(t, want, uninstall.LockSet(op))
	})

	t.Run("install creates the user, installs on each host-step member, verifies, then refreshes", func(t *testing.T) {
		steps := install.Steps(pbmTestOp(t, pbmInstallKind, pbmTestParams()))
		assert.Equal(t, []StepPlan{
			{Phase: "run", Step: "create_pbm_user", TargetKind: models.OmStepTargetReplicaSet, TargetID: "rs-1"},
			{Phase: "member", Step: "pbm_install", TargetKind: models.OmStepTargetMember, TargetID: "m-1"},
			{Phase: "member", Step: "pbm_install", TargetKind: models.OmStepTargetMember, TargetID: "m-2"},
			{Phase: "run", Step: "pbm_verify", TargetKind: models.OmStepTargetReplicaSet, TargetID: "rs-1"},
			{Phase: "run", Step: "refresh_backup_state", TargetKind: models.OmStepTargetReplicaSet, TargetID: "rs-1"},
		}, steps)
		require.NoError(t, ensureDistinctStepKeys(install.Kind, steps))
	})

	t.Run("uninstall checks first, removes from each host-step member, cleans the records, drops the user, then refreshes", func(t *testing.T) {
		steps := uninstall.Steps(pbmTestOp(t, pbmUninstallKind, pbmTestParams()))
		assert.Equal(t, []StepPlan{
			{Phase: "run", Step: "pbm_records_check", TargetKind: models.OmStepTargetReplicaSet, TargetID: "rs-1"},
			{Phase: "member", Step: "pbm_uninstall", TargetKind: models.OmStepTargetMember, TargetID: "m-1"},
			{Phase: "member", Step: "pbm_uninstall", TargetKind: models.OmStepTargetMember, TargetID: "m-2"},
			{Phase: "run", Step: "pbm_records_clean", TargetKind: models.OmStepTargetReplicaSet, TargetID: "rs-1"},
			{Phase: "run", Step: "drop_pbm_user", TargetKind: models.OmStepTargetReplicaSet, TargetID: "rs-1"},
			{Phase: "run", Step: "refresh_backup_state", TargetKind: models.OmStepTargetReplicaSet, TargetID: "rs-1"},
		}, steps)
		require.NoError(t, ensureDistinctStepKeys(uninstall.Kind, steps))
	})

	t.Run("the readiness scan reads the host-step members only", func(t *testing.T) {
		subjects := install.Subjects(pbmTestOp(t, pbmInstallKind, pbmTestParams()))
		assert.Equal(t, []CheckSubject{{Kind: subjectKindMember, Key: "m-1"}, {Kind: subjectKindMember, Key: "m-2"}}, subjects)
	})
}

func TestPbmReleases(t *testing.T) {
	assert.Equal(t, pbmOldestRestorable, defaultPBMVersion, "PMM installs the oldest release it restores with")
	assert.False(t, goversion.Must(goversion.NewVersion(pbmOldestRestorable)).LessThan(goversion.Must(goversion.NewVersion(pbmOldestConfigured))),
		"PMM configures every release it installs")

	for release, want := range map[string]bool{
		"2.18.0": true, "2.18.1": true, "2.20.0": true, "3.0.0": true, "2.17.9": false, "2.9.0": false, "": false,
	} {
		assert.Equal(t, want, pbmInstallable(release), release)
	}
}

func TestPbmInstallCheckSet(t *testing.T) {
	set := pbmInstallCheckSet(pbmTestParams())
	require.Len(t, set.Facts, 2)
	assert.Equal(t, CheckFact{Name: factAgentElevation, MaxAge: pbmFactMaxAge}, set.Facts[0])
	assert.Equal(t, CheckFact{Name: factPbmHostInstalled, MaxAge: pbmFactMaxAge}, set.Facts[1])

	ready := func() map[string]map[string]any {
		return map[string]map[string]any{
			"m-1": {factAgentElevation: elevationRoot, factPbmHostInstalled: false},
			"m-2": {factAgentElevation: elevationSudoAll, factPbmHostInstalled: false},
		}
	}

	t.Run("passes when every host-step member can become root and runs no backup agent", func(t *testing.T) {
		facts := ready()
		facts["m-3"] = map[string]any{factAgentElevation: elevationNone, factPbmHostInstalled: true}
		assert.False(t, runBlockingRules(set, CheckContext{SubjectFacts: facts}).Blocked, "a member with no host step is not checked")
	})

	t.Run("blocks with the shared elevation reason", func(t *testing.T) {
		facts := ready()
		facts["m-2"][factAgentElevation] = elevationSudoLimited
		result := runBlockingRules(set, CheckContext{SubjectFacts: facts})
		assert.Equal(t, RuleResult{Blocked: true, Reason: elevationReasonSudoLimited, Path: "m-2"}, result)
	})

	t.Run("blocks a release older than PMM installs before anything else", func(t *testing.T) {
		params := pbmTestParams()
		params.PbmVersion = "2.17.0"
		result := runBlockingRules(pbmInstallCheckSet(params), CheckContext{})
		assert.Equal(t, RuleResult{Blocked: true, Reason: "pbm_version_too_old"}, result)
	})

	t.Run("a missing elevation fails closed", func(t *testing.T) {
		facts := ready()
		delete(facts["m-1"], factAgentElevation)
		result := runBlockingRules(set, CheckContext{SubjectFacts: facts})
		assert.Equal(t, RuleResult{Blocked: true, Reason: elevationReasonCannotElevate, Path: "m-1"}, result)
	})

	t.Run("blocks a member that already runs a backup agent", func(t *testing.T) {
		facts := ready()
		facts["m-2"][factPbmHostInstalled] = true
		result := runBlockingRules(set, CheckContext{SubjectFacts: facts})
		assert.Equal(t, RuleResult{Blocked: true, Reason: pbmReasonAgentPresent, Path: "m-2"}, result)
	})

	t.Run("blocks a member that has not said whether it runs one", func(t *testing.T) {
		facts := ready()
		delete(facts["m-1"], factPbmHostInstalled)
		result := runBlockingRules(set, CheckContext{SubjectFacts: facts})
		assert.Equal(t, RuleResult{Blocked: true, Reason: pbmReasonAgentPresent, Path: "m-1"}, result)
	})

	t.Run("passes a backup agent an unfinished install left, to converge it", func(t *testing.T) {
		params := pbmTestParams()
		params.Members[1].PmmItems = true
		facts := ready()
		facts["m-2"][factPbmHostInstalled] = true
		assert.False(t, runBlockingRules(pbmInstallCheckSet(params), CheckContext{SubjectFacts: facts}).Blocked)
	})
}

func TestPbmUninstallCheckSet(t *testing.T) {
	t.Run("checks nothing when no member takes a host step", func(t *testing.T) {
		params := pbmTestParams()
		for i := range params.Members {
			params.Members[i].HostStep = false
		}
		assert.Equal(t, CheckSet{}, pbmUninstallCheckSet(params))
	})

	t.Run("gates on the host-step members' elevation", func(t *testing.T) {
		set := pbmUninstallCheckSet(pbmTestParams())
		assert.Equal(t, []CheckFact{{Name: factAgentElevation, MaxAge: pbmFactMaxAge}}, set.Facts)
		result := runBlockingRules(set, CheckContext{SubjectFacts: map[string]map[string]any{
			"m-1": {factAgentElevation: elevationRoot},
			"m-2": {factAgentElevation: elevationNoNewPrivileges},
		}})
		assert.Equal(t, RuleResult{Blocked: true, Reason: elevationReasonNoNewPrivileges, Path: "m-2"}, result)
	})
}
