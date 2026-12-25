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
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	omv1 "github.com/percona/pmm/api/om/v1"
)

func TestApplyPbmImportFactsFoldsHostFacts(t *testing.T) {
	member := &omv1.ImportReportMember{Host: "h1"}
	applyPbmImportFacts(member, map[string]any{
		factPbmHostInstalled:        true,
		factPbmHostPackageVersion:   "2.17.0",
		factPbmHostUnitActive:       "active",
		factPbmHostURIOnCommandLine: true,
		factPbmHostURINamesDatabase: true,
	})
	assert.True(t, member.PbmInstalled)
	require.NotNil(t, member.PbmPackageVersion)
	assert.Equal(t, "2.17.0", *member.PbmPackageVersion)
	require.NotNil(t, member.PbmUnitActive)
	assert.Equal(t, "active", *member.PbmUnitActive)
	assert.True(t, member.PbmUriOnCommandLine)
	require.NotNil(t, member.PbmUriNamesDatabase)
	assert.True(t, *member.PbmUriNamesDatabase)
}

func TestPbmImportAdvisoriesEmptyWhenNoAgentAnywhere(t *testing.T) {
	members := []importMember{{Host: "h1"}, {Host: "h2"}}
	factsByHost := map[string]map[string]any{
		"h1": {factPbmHostInstalled: false},
		"h2": {factPbmHostInstalled: false},
	}
	assert.Nil(t, pbmImportAdvisories(members, factsByHost), "a cluster with no backup agent draws no advisories")
}

func TestPbmImportAdvisoriesFlagsMissingAgent(t *testing.T) {
	members := []importMember{{Host: "h1"}, {Host: "h2"}}
	factsByHost := map[string]map[string]any{
		"h1": {factPbmHostInstalled: true, factPbmHostUnitActive: "active", factPbmHostPackageVersion: defaultPBMVersion},
		"h2": {factPbmHostInstalled: false},
	}
	advisories := pbmImportAdvisories(members, factsByHost)
	require.Len(t, advisories, 1)
	assert.Contains(t, advisories[0], "h2")
	assert.Contains(t, advisories[0], "no backup agent")
}

func TestPbmImportAdvisoriesFlagsInactiveService(t *testing.T) {
	members := []importMember{{Host: "h1"}}
	factsByHost := map[string]map[string]any{
		"h1": {factPbmHostInstalled: true, factPbmHostUnitActive: "failed", factPbmHostPackageVersion: defaultPBMVersion},
	}
	advisories := pbmImportAdvisories(members, factsByHost)
	require.Len(t, advisories, 1)
	assert.Contains(t, advisories[0], "failed")
}

func TestPbmImportAdvisoriesFlagsVersionSkewAndOldVersion(t *testing.T) {
	members := []importMember{{Host: "h1"}, {Host: "h2"}}
	factsByHost := map[string]map[string]any{
		"h1": {factPbmHostInstalled: true, factPbmHostUnitActive: "active", factPbmHostPackageVersion: "2.17.0"},
		"h2": {factPbmHostInstalled: true, factPbmHostUnitActive: "active", factPbmHostPackageVersion: "2.18.0-1.jammy"},
	}
	assert.Equal(t, []string{
		"Member h1 runs backup agent 2.17.0, older than the recommended " + defaultPBMVersion + ".",
		"Members run different backup agent versions: [2.17.0 2.18.0-1.jammy].",
	}, pbmImportAdvisories(members, factsByHost))
}

func TestPbmImportAdvisoriesFlagsConnectionStringRisks(t *testing.T) {
	members := []importMember{{Host: "h1"}}
	factsByHost := map[string]map[string]any{
		"h1": {
			factPbmHostInstalled:        true,
			factPbmHostUnitActive:       "active",
			factPbmHostPackageVersion:   defaultPBMVersion,
			factPbmHostURINamesDatabase: true,
			factPbmHostURIOnCommandLine: true,
		},
	}
	advisories := pbmImportAdvisories(members, factsByHost)
	joined := assertJoin(advisories)
	assert.Contains(t, joined, "names a database")
	assert.Contains(t, joined, "command line")
}

func TestPbmImportAdvisoriesSkipsArbiters(t *testing.T) {
	members := []importMember{
		{Host: "h1", IsArbiter: false},
		{Host: "arb", IsArbiter: true},
	}
	factsByHost := map[string]map[string]any{
		"h1":  {factPbmHostInstalled: true, factPbmHostUnitActive: "active", factPbmHostPackageVersion: defaultPBMVersion},
		"arb": {factPbmHostInstalled: false},
	}
	assert.Nil(t, pbmImportAdvisories(members, factsByHost), "an arbiter without a backup agent is not a gap")
}

func assertJoin(lines []string) string {
	return strings.Join(lines, "\n")
}
