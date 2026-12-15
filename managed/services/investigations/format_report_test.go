// Copyright (C) 2023 Percona LLC
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as
// published by the Free Software Foundation, either version 3 of the
// License, or (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program. If not, see <http://www.gnu.org/licenses/>.

package investigations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseRemediationSteps_skipsCodeFences(t *testing.T) {
	t.Parallel()
	// Holmes wraps commands in fenced blocks; splitting line-by-line must not turn the ``` markers into
	// steps (which the UI would render as empty code boxes).
	content := "1. Verify ownership.\n" +
		"```bash\n" +
		"ls -ld /var/lib/mysql\n" +
		"chown -R mysql:mysql /var/lib/mysql\n" +
		"```\n" +
		"2. Restart MySQL.\n" +
		"```\n" +
		"systemctl restart mysql\n" +
		"```"
	steps := parseRemediationSteps(content)
	assert.Equal(t, []string{
		"Verify ownership.",
		"ls -ld /var/lib/mysql",
		"chown -R mysql:mysql /var/lib/mysql",
		"Restart MySQL.",
		"systemctl restart mysql",
	}, steps)
	for _, s := range steps {
		assert.False(t, strings.HasPrefix(s, "```"), "no step should be a code-fence marker: %q", s)
	}
}

func TestAddChartSection(t *testing.T) {
	t.Parallel()
	const lag = "```chart ds=\"Metrics\" title=\"Replica lag\" from=\"2026-12-10T17:00:00Z\" to=\"2026-12-10T17:30:00Z\" unit=\"s\"\n" +
		"max by (service_name) (mysql_slave_status_seconds_behind_source)\n" +
		"```"
	const commits = "```chart ds=\"ClickHouse\" title=\"Commits\"\n" +
		"SELECT $__timeInterval(period_start) AS t, SUM(num_queries) FROM pmm.metrics WHERE $__timeFilter(period_start) GROUP BY t ORDER BY t\n" +
		"```"
	raw := "## Summary\nLag grew.\n\n## Evidence\n### Lag\n" + lag + "\n\n```sql\nSHOW REPLICA STATUS\\G\n```\n\n" + commits + "\n\n## Recommendations\n1. Fix it."

	t.Run("adds the report's chart blocks before the next steps", func(t *testing.T) {
		t.Parallel()
		fr := FormattedReport{Sections: []Section{
			{Title: "Key Findings", Type: BlockTypeFinding, Content: "Lag grew."},
			{Title: "Next Steps", Type: BlockTypeRemediationSteps, Content: "1. Fix it."},
		}}
		addChartSection(&fr, raw)
		assert.Equal(t, []Section{
			{Title: "Key Findings", Type: BlockTypeFinding, Content: "Lag grew."},
			{Title: "Charts", Type: BlockTypeMarkdown, Content: lag + "\n\n" + commits},
			{Title: "Next Steps", Type: BlockTypeRemediationSteps, Content: "1. Fix it."},
		}, fr.Sections)
	})

	t.Run("appends when there are no next steps", func(t *testing.T) {
		t.Parallel()
		fr := FormattedReport{Sections: []Section{{Title: "Key Findings", Type: BlockTypeFinding, Content: "x"}}}
		addChartSection(&fr, lag)
		assert.Equal(t, Section{Title: "Charts", Type: BlockTypeMarkdown, Content: lag}, fr.Sections[1])
	})

	t.Run("leaves a report without charts alone", func(t *testing.T) {
		t.Parallel()
		fr := FormattedReport{Sections: []Section{{Title: "Key Findings", Type: BlockTypeFinding, Content: "x"}}}
		addChartSection(&fr, "## Summary\nNo charts.\n```sql\nSELECT 1\n```")
		assert.Len(t, fr.Sections, 1)
	})

	t.Run("does not repeat charts the formatter already kept", func(t *testing.T) {
		t.Parallel()
		fr := FormattedReport{Sections: []Section{{Title: "Evidence", Type: BlockTypeMarkdown, Content: lag}}}
		addChartSection(&fr, raw)
		assert.Len(t, fr.Sections, 1)
	})
}

func TestComputeConfidence(t *testing.T) {
	t.Parallel()
	report := func(conclusions string) FormattedReport {
		return FormattedReport{
			Summary:           "Replication lag grew after 17:05.",
			RootCauseSummary:  "Write load on the source outpaces the replica.",
			ResolutionSummary: "Throttle the load.",
			Evidence: []EvidenceEntry{
				{Kind: "metric"}, {Kind: "metric"}, {Kind: "log"}, {Kind: "config"},
			},
			TimelineEvents: []TimelineEvent{
				{EventTime: "2026-12-10T17:05:00Z"}, {EventTime: "2026-12-10T17:20:00Z"},
			},
			Sections: []Section{
				{Title: "Key Findings", Type: BlockTypeFinding, Content: "Lag grew."},
				{Title: "Conclusions and Possible Root causes", Type: BlockTypeMarkdown, Content: conclusions},
				{Title: "Limitations", Type: BlockTypeMarkdown, Content: "The cause of the row lock waits is not confirmed."},
			},
		}
	}

	t.Run("a complete report without doubts is high", func(t *testing.T) {
		t.Parallel()
		band, score, rationale := ComputeConfidence(report("The write load is the direct cause."))
		assert.Equal(t, "high", band)
		assert.Equal(t, 90, score)
		assert.Equal(t, "From 4 evidence items of 3 kinds, a complete summary and 2 timeline events.", rationale)
	})

	t.Run("an unexplained observation in the conclusions caps it at medium", func(t *testing.T) {
		t.Parallel()
		band, score, rationale := ComputeConfidence(report("The write load is the direct cause. The post-17:20 drop in apply throughput is unexplained."))
		assert.Equal(t, "medium", band)
		assert.Equal(t, 70, score)
		assert.Equal(t, "From 4 evidence items of 3 kinds, a complete summary and 2 timeline events. "+
			"Lowered because the conclusions call something unexplained.", rationale)
	})

	t.Run("an alternative the conclusions rule out keeps it high", func(t *testing.T) {
		t.Parallel()
		band, score, _ := ComputeConfidence(report("The write load is the direct cause. Disk saturation was considered and is not confirmed."))
		assert.Equal(t, "high", band)
		assert.Equal(t, 90, score)
	})

	t.Run("a report without evidence says so", func(t *testing.T) {
		t.Parallel()
		fr := report("The write load is the direct cause.")
		fr.Evidence = []EvidenceEntry{{Kind: "metric"}}
		_, _, rationale := ComputeConfidence(fr)
		assert.Equal(t, "From 1 evidence item of 1 kind, a complete summary and 2 timeline events.", rationale)
		fr.Evidence = nil
		_, _, rationale = ComputeConfidence(fr)
		assert.Contains(t, rationale, "From 0 evidence items of 0 kinds")
		assert.Contains(t, rationale, "Lowered because the report cites no evidence.")
	})

	t.Run("an unexplained observation in the detailed summary counts", func(t *testing.T) {
		t.Parallel()
		fr := report("The write load is the direct cause.")
		fr.SummaryDetailed = "The drop at 17:20 is unexplained."
		band, _, _ := ComputeConfidence(fr)
		assert.Equal(t, "medium", band)
	})

	t.Run("a cause that could not be confirmed counts", func(t *testing.T) {
		t.Parallel()
		for _, doubt := range []string{"The cause could not be confirmed.", "The cause is not yet confirmed."} {
			fr := report("The write load is the direct cause.")
			fr.RootCauseSummary += " " + doubt
			band, _, _ := ComputeConfidence(fr)
			assert.Equal(t, "medium", band, doubt)
		}
	})

	t.Run("doubts in the summary count too", func(t *testing.T) {
		t.Parallel()
		fr := report("The write load is the direct cause.")
		fr.RootCauseSummary += " The cause of the slowdown is not confirmed."
		band, _, rationale := ComputeConfidence(fr)
		assert.Equal(t, "medium", band)
		assert.Contains(t, rationale, "Lowered because the conclusions call something not confirmed.")
	})
}
