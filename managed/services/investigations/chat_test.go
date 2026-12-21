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

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/adre"
)

func TestInvestigationRunTimeoutCoversTwoAnswers(t *testing.T) {
	// A run waits for the report and then for its formatting, each up to HolmesGPT's answer limit.
	assert.Greater(t, investigationRunTimeout, 2*adre.ChatMaxDuration)
}

func TestInvestigationSystemPromptDrawsCharts(t *testing.T) {
	t.Parallel()
	sqlDB, _, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	settings := &models.Settings{}

	// With no Holmes config to read, the prompt gets no Kubernetes guidance, only the charts.
	got := investigationSystemPrompt(reform.NewDB(sqlDB, postgresql.Dialect, nil), settings)
	assert.True(t, strings.HasPrefix(got, adre.ResolveChatSystemPrompt(settings, "investigation")))
	assert.True(t, strings.HasSuffix(got, "\n\n"+adre.ChartGuidance))
}

func TestRunReportKeepsTheCharts(t *testing.T) {
	t.Parallel()
	const chart = "```chart ds=\"Metrics\" title=\"Lag\"\nmysql_slave_status_seconds_behind_source\n```"
	formatted := []byte(`{"summary":"Lag grew.","sections":[{"title":"Next Steps","type":"remediation_steps","content":"1. Fix it."}]}`)

	report, err := runReport(formatted, "## Evidence\n"+chart+"\n\n## Recommendations\n1. Fix it.")
	require.NoError(t, err)
	assert.Equal(t, []Section{
		{Title: "Charts", Type: BlockTypeMarkdown, Content: chart},
		{Title: "Next Steps", Type: BlockTypeRemediationSteps, Content: "1. Fix it."},
	}, report.Sections)

	_, err = runReport([]byte("not json"), chart)
	require.Error(t, err)
}
