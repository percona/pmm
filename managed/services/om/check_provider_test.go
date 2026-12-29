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
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
)

// scanProfiles are the profiles PMM Extensions collects facts under; it refuses any other.
var scanProfiles = []string{
	scanProfileManaged, scanProfileImportCheck, scanProfileInstallCheck, scanProfileUninstallCheck, "pbm.install_check", "pbm.uninstall_check",
	"pbm.configure_check", "backup.run_check", "backup.delete_check", "restore.check_check", "restore.run_check",
}

// fakeFactReader answers for each subject under the managed profile and under check, or under every one of scanProfiles without it.
type fakeFactReader struct {
	check string
	facts map[string]map[string]any
	at    map[string]time.Time
	errs  map[string]error
}

func (f *fakeFactReader) Observation(_ context.Context, _, subjectKey, profile string) (map[string]any, time.Time, error) {
	known := slices.Contains(scanProfiles, profile)
	if f.check != "" {
		known = profile == f.check || profile == scanProfileManaged
	}
	if !known {
		return nil, time.Time{}, fmt.Errorf("no facts are collected under profile '%s'", profile)
	}
	return f.facts[subjectKey], f.at[subjectKey], f.errs[subjectKey]
}

// countingFactReader counts the reads of a fakeFactReader.
type countingFactReader struct {
	*fakeFactReader

	reads int
}

func (f *countingFactReader) Observation(ctx context.Context, kind, subjectKey, profile string) (map[string]any, time.Time, error) {
	f.reads++
	return f.fakeFactReader.Observation(ctx, kind, subjectKey, profile)
}

func installOp(t *testing.T, nodeIDs ...string) *models.OmOperation {
	t.Helper()
	params, err := json.Marshal(installParams{NodeIDs: nodeIDs})
	require.NoError(t, err)
	return &models.OmOperation{Kind: installKind, Params: params}
}

func nodeFacts() map[string]any {
	return passingInstallFacts()
}

func TestCheckInputsAggregatesAndPasses(t *testing.T) {
	now := time.Now()
	a := nodeFacts()
	a[factFreeSpaceBytes] = float64(10 << 30)
	b := nodeFacts()
	b[factFreeSpaceBytes] = float64(6 << 30)
	reader := &fakeFactReader{
		facts: map[string]map[string]any{"node-a": a, "node-b": b},
		at:    map[string]time.Time{"node-a": now.Add(-time.Minute), "node-b": now.Add(-2 * time.Minute)},
	}
	provider := &factCheckProvider{reader: reader, now: func() time.Time { return now }}

	set, facts, ages, subjectFacts, err := provider.CheckInputs(t.Context(), installOp(t, "node-a", "node-b"), InstallKind())
	require.NoError(t, err)
	assert.Equal(t, true, facts[factRepoReachable])
	assert.InDelta(t, float64(6<<30), facts[factFreeSpaceBytes], 0, "the least free space wins")
	assert.Equal(t, 2*time.Minute, ages[factFreeSpaceBytes], "the oldest age wins")
	assert.False(t, runBlockingRules(set, CheckContext{Facts: facts, SubjectFacts: subjectFacts}).Blocked)
}

func TestCheckInputsBuildsCheckSetWithTheOperation(t *testing.T) {
	reader := &fakeFactReader{
		facts: map[string]map[string]any{"node-a": nodeFacts()},
		at:    map[string]time.Time{"node-a": time.Now()},
	}
	provider := &factCheckProvider{reader: reader, now: time.Now}
	op := installOp(t, "node-a")

	var got *models.OmOperation
	kind := OperationKind{
		Kind: installKind,
		Subjects: func(*models.OmOperation) []CheckSubject {
			return []CheckSubject{{Kind: subjectKindInstallNode, Key: "node-a"}}
		},
		CheckSet: func(o *models.OmOperation) CheckSet {
			got = o
			return CheckSet{}
		},
	}

	set, facts, _, _, err := provider.CheckInputs(t.Context(), op, kind)
	require.NoError(t, err)
	assert.Same(t, op, got, "the kind builds its check set with the operation in hand")
	assert.Empty(t, set.Facts, "the returned set is the one the per-op func produced")
	assert.Empty(t, facts, "an empty check set aggregates no facts")
}

func TestCheckInputsBlocksWhenOneNodeFails(t *testing.T) {
	now := time.Now()
	a := nodeFacts()
	b := nodeFacts()
	b[factNoMongod] = false
	reader := &fakeFactReader{
		facts: map[string]map[string]any{"node-a": a, "node-b": b},
		at:    map[string]time.Time{"node-a": now, "node-b": now},
	}
	provider := &factCheckProvider{reader: reader, now: func() time.Time { return now }}

	set, facts, _, _, err := provider.CheckInputs(t.Context(), installOp(t, "node-a", "node-b"), InstallKind())
	require.NoError(t, err)
	assert.Equal(t, false, facts[factNoMongod])
	block := runBlockingRules(set, CheckContext{Facts: facts})
	assert.True(t, block.Blocked)
	assert.Equal(t, factNoMongod, block.Path)
}

func TestCheckInputsCarriesPerSubjectFacts(t *testing.T) {
	now := time.Now()
	reader := &fakeFactReader{
		facts: map[string]map[string]any{
			"node-a": {"marker_run_id": "run-a", "owned_packages": []string{"percona-server-mongodb"}},
			"node-b": {"marker_run_id": "run-b", "owned_packages": []string{"percona-mongodb-mongosh"}},
		},
		at: map[string]time.Time{"node-a": now, "node-b": now},
	}
	provider := &factCheckProvider{reader: reader, now: func() time.Time { return now }}
	kind := OperationKind{
		Kind: installKind,
		Subjects: func(*models.OmOperation) []CheckSubject {
			return []CheckSubject{
				{Kind: subjectKindInstallNode, Key: "node-a"},
				{Kind: subjectKindInstallNode, Key: "node-b"},
			}
		},
		CheckSet: func(*models.OmOperation) CheckSet { return CheckSet{} },
	}

	_, facts, _, subjectFacts, err := provider.CheckInputs(t.Context(), installOp(t, "node-a", "node-b"), kind)
	require.NoError(t, err)

	assert.Equal(t, "run-a", subjectFacts["node-a"]["marker_run_id"])
	assert.Equal(t, "run-b", subjectFacts["node-b"]["marker_run_id"])
	assert.Equal(t, []string{"percona-server-mongodb"}, subjectFacts["node-a"]["owned_packages"], "a list fact reaches a rule per subject")

	_, hasMarker := facts["marker_run_id"]
	assert.False(t, hasMarker, "an undeclared fact is not aggregated")
	_, hasPackages := facts["owned_packages"]
	assert.False(t, hasPackages, "an undeclared fact is not aggregated")
}

func TestCheckInputsFoldsAndAgesAStringFact(t *testing.T) {
	now := time.Now()
	reader := &fakeFactReader{
		facts: map[string]map[string]any{
			"node-a": {factAgentElevation: elevationRoot},
			"node-b": {factAgentElevation: elevationNone},
		},
		at: map[string]time.Time{"node-a": now.Add(-time.Minute), "node-b": now.Add(-3 * time.Minute)},
	}
	provider := &factCheckProvider{reader: reader, now: func() time.Time { return now }}
	kind := OperationKind{
		Kind: installKind,
		Subjects: func(*models.OmOperation) []CheckSubject {
			return []CheckSubject{
				{Kind: subjectKindInstallNode, Key: "node-a"},
				{Kind: subjectKindInstallNode, Key: "node-b"},
			}
		},
		CheckSet: func(*models.OmOperation) CheckSet {
			return CheckSet{Facts: []CheckFact{{Name: factAgentElevation, MaxAge: time.Minute}}}
		},
	}

	_, facts, ages, _, err := provider.CheckInputs(t.Context(), installOp(t, "node-a", "node-b"), kind)
	require.NoError(t, err)
	assert.Equal(t, elevationNone, facts[factAgentElevation], "a declared string fact folds to its least")
	assert.Equal(t, 3*time.Minute, ages[factAgentElevation], "the oldest subject ages the fact")
	assert.True(t, staleOrMissing(kind.CheckSet(nil), facts, ages), "a fact older than its max age reads as stale")
}

func TestCheckInputsStringFactMissingFromOneSubject(t *testing.T) {
	now := time.Now()
	reader := &fakeFactReader{
		facts: map[string]map[string]any{
			"node-a": {factAgentElevation: elevationRoot},
			"node-b": {},
		},
		at: map[string]time.Time{"node-a": now, "node-b": now},
	}
	provider := &factCheckProvider{reader: reader, now: func() time.Time { return now }}
	kind := OperationKind{
		Kind: installKind,
		Subjects: func(*models.OmOperation) []CheckSubject {
			return []CheckSubject{
				{Kind: subjectKindInstallNode, Key: "node-a"},
				{Kind: subjectKindInstallNode, Key: "node-b"},
			}
		},
		CheckSet: func(*models.OmOperation) CheckSet {
			return CheckSet{Facts: []CheckFact{{Name: factAgentElevation, MaxAge: time.Minute}}}
		},
	}

	_, facts, ages, _, err := provider.CheckInputs(t.Context(), installOp(t, "node-a", "node-b"), kind)
	require.NoError(t, err)
	_, present := facts[factAgentElevation]
	assert.False(t, present, "a fact missing from one subject is not aggregated")
	assert.True(t, staleOrMissing(kind.CheckSet(nil), facts, ages), "a missing declared fact re-scans until every subject carries it")
}

func TestCheckInputsLeavesOutAMissingFact(t *testing.T) {
	now := time.Now()
	a := nodeFacts()
	b := nodeFacts()
	delete(b, factPackageManagerPresent)
	reader := &fakeFactReader{
		facts: map[string]map[string]any{"node-a": a, "node-b": b},
		at:    map[string]time.Time{"node-a": now, "node-b": now},
	}
	provider := &factCheckProvider{reader: reader, now: func() time.Time { return now }}

	set, facts, _, _, err := provider.CheckInputs(t.Context(), installOp(t, "node-a", "node-b"), InstallKind())
	require.NoError(t, err)
	_, present := facts[factPackageManagerPresent]
	assert.False(t, present, "a fact missing from a node is left out so its rule blocks")
	block := runBlockingRules(set, CheckContext{Facts: facts})
	assert.True(t, block.Blocked)
	assert.Equal(t, factPackageManagerPresent, block.Path)
}
