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
	"fmt"
	"sort"

	goversion "github.com/hashicorp/go-version"

	omv1 "github.com/percona/pmm/api/om/v1"
)

// pbmRecommendedVersion is the backup-agent version below which a member draws an upgrade advisory.
const pbmRecommendedVersion = "2.17.0"

// applyPbmImportFacts folds a candidate member's backup-agent host facts into its import-report entry.
func applyPbmImportFacts(member *omv1.ImportReportMember, facts map[string]any) {
	member.PbmInstalled = factBool(facts, factPbmHostInstalled)
	member.PbmPackageVersion = factOptionalString(facts, factPbmHostPackageVersion)
	member.PbmUnitActive = factOptionalString(facts, factPbmHostUnitActive)
	member.PbmUriOnCommandLine = factBool(facts, factPbmHostURIOnCommandLine)
	member.PbmUriNamesDatabase = factOptionalBool(facts, factPbmHostURINamesDatabase)
}

// pbmMemberFacts pairs a data-bearing member's host with its backup-agent facts.
type pbmMemberFacts struct {
	host  string
	facts map[string]any
}

// pbmInstalledMembers returns the data-bearing members running the backup agent, each with its facts.
func pbmInstalledMembers(members []importMember, factsByHost map[string]map[string]any) []pbmMemberFacts {
	installed := make([]pbmMemberFacts, 0, len(members))
	for _, member := range members {
		if member.IsArbiter {
			continue
		}
		facts := factsByHost[member.Host]
		if factBool(facts, factPbmHostInstalled) {
			installed = append(installed, pbmMemberFacts{host: member.Host, facts: facts})
		}
	}
	return installed
}

// pbmImportAdvisories returns advisory-only lines about the replica set's backup readiness from the
// candidate members' host facts, naming hosts and versions but never a credential.
func pbmImportAdvisories(members []importMember, factsByHost map[string]map[string]any) []string {
	installed := pbmInstalledMembers(members, factsByHost)
	if len(installed) == 0 {
		return nil
	}

	advisories := make([]string, 0, len(members))
	advisories = append(advisories, pbmReadinessAdvisories(members, factsByHost)...)
	advisories = append(advisories, pbmVersionAdvisories(installed)...)
	advisories = append(advisories, pbmConnectionStringAdvisories(installed)...)
	if len(advisories) == 0 {
		return nil
	}
	return advisories
}

// pbmReadinessAdvisories flags a data-bearing member that lacks the backup agent other members run, or
// that has it installed but not running.
func pbmReadinessAdvisories(members []importMember, factsByHost map[string]map[string]any) []string {
	advisories := make([]string, 0, len(members))
	for _, member := range members {
		if member.IsArbiter {
			continue
		}
		facts := factsByHost[member.Host]
		if !factBool(facts, factPbmHostInstalled) {
			advisories = append(advisories, fmt.Sprintf("Member %s has no backup agent installed, but other members do.", member.Host))
			continue
		}
		active := factString(facts, factPbmHostUnitActive)
		if active != "" && active != "active" {
			advisories = append(advisories, fmt.Sprintf("Member %s has the backup agent installed but its service is %s.", member.Host, active))
		}
	}
	return advisories
}

// pbmVersionAdvisories flags backup-agent versions that differ across members or fall below the
// recommended version.
func pbmVersionAdvisories(installed []pbmMemberFacts) []string {
	recommended, _ := goversion.NewVersion(pbmRecommendedVersion)
	advisories := make([]string, 0, len(installed))
	seen := map[string]struct{}{}
	for _, member := range installed {
		raw := factString(member.facts, factPbmHostPackageVersion)
		if raw == "" {
			continue
		}
		seen[raw] = struct{}{}
		parsed, err := goversion.NewVersion(raw)
		if err == nil && recommended != nil && parsed.LessThan(recommended) {
			advisories = append(advisories, fmt.Sprintf("Member %s runs backup agent %s, older than the recommended %s.", member.host, raw, pbmRecommendedVersion))
		}
	}
	if len(seen) > 1 {
		versions := make([]string, 0, len(seen))
		for version := range seen {
			versions = append(versions, version)
		}
		sort.Strings(versions)
		advisories = append(advisories, fmt.Sprintf("Members run different backup agent versions: %v.", versions))
	}
	return advisories
}

// pbmConnectionStringAdvisories flags a member whose backup connection string names a database or sits
// on the agent command line, each a restore or exposure risk.
func pbmConnectionStringAdvisories(installed []pbmMemberFacts) []string {
	advisories := make([]string, 0, len(installed))
	for _, member := range installed {
		if factBool(member.facts, factPbmHostURINamesDatabase) {
			advisories = append(advisories, fmt.Sprintf("Member %s has a backup connection string that names a database, which can narrow a restore.", member.host))
		}
		if factBool(member.facts, factPbmHostURIOnCommandLine) {
			advisories = append(advisories, fmt.Sprintf("Member %s has its backup connection string on the agent command line, readable by local users.", member.host))
		}
	}
	return advisories
}
