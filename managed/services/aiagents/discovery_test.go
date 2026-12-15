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

package aiagents

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestObservedAgents(t *testing.T) {
	t.Parallel()
	row := func(name, source, kind string, events, first, last float64) chRow {
		return chRow{"name": name, "source": source, "kind": kind, "events": events, "first_seen": first, "last_seen": last}
	}
	for _, tc := range []struct {
		name     string
		rows     []chRow
		governed map[string]bool
		want     []ObservedAgent
	}{
		{
			name: "merged by name, newest first",
			rows: []chRow{
				row("claude-dev", "traces", "OpenTelemetry GenAI client", 10, 100, 500),
				row("crewai-bot", "traces", "OpenTelemetry GenAI agent", 3, 50, 900),
				row("claude-dev", "metrics", "Claude Code", 7, 80, 400),
				row("claude-dev", "qan", "SQL tagged agent=", 2, 300, 600),
			},
			want: []ObservedAgent{
				{Name: "crewai-bot", Sources: []string{"traces"}, Kinds: []string{"OpenTelemetry GenAI agent"}, Events: 3, FirstSeen: 50, LastSeen: 900},
				{
					Name: "claude-dev", Sources: []string{"traces", "metrics", "qan"},
					Kinds: []string{"OpenTelemetry GenAI client", "Claude Code", "SQL tagged agent="}, Events: 19, FirstSeen: 80, LastSeen: 600,
				},
			},
		},
		{
			name: "same kind listed once",
			rows: []chRow{
				row("bot", "traces", "OpenTelemetry GenAI client", 1, 10, 20),
				row("bot", "metrics", "OpenTelemetry GenAI client", 1, 5, 30),
			},
			want: []ObservedAgent{
				{Name: "bot", Sources: []string{"traces", "metrics"}, Kinds: []string{"OpenTelemetry GenAI client"}, Events: 2, FirstSeen: 5, LastSeen: 30},
			},
		},
		{
			name: "governed, stack and PMM's own SQL left out; Claude Code's default name kept",
			rows: []chRow{
				row("support-bot", "traces", "OpenTelemetry GenAI agent", 1, 1, 2),
				row("llm-gateway", "traces", "OpenTelemetry GenAI client", 1, 1, 2),
				row("claude-code", "metrics", "Claude Code", 1, 1, 2),
				row("pgstatmonitor", "qan", "SQL tagged agent=", 1, 1, 2),
				row("", "qan", "SQL tagged agent=", 1, 1, 2),
				row("pmm-lookalike", "traces", "OpenTelemetry GenAI client", 1, 1, 2),
			},
			governed: map[string]bool{"support-bot": true},
			want: []ObservedAgent{
				{Name: "claude-code", Sources: []string{"metrics"}, Kinds: []string{"Claude Code"}, Events: 1, FirstSeen: 1, LastSeen: 2},
				{Name: "pmm-lookalike", Sources: []string{"traces"}, Kinds: []string{"OpenTelemetry GenAI client"}, Events: 1, FirstSeen: 1, LastSeen: 2},
			},
		},
		{
			name: "nothing seen",
			want: []ObservedAgent{},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, observedAgents(tc.rows, tc.governed))
		})
	}
}

func TestObservedAgentJSON(t *testing.T) {
	t.Parallel()
	b, err := json.Marshal(observedAgents([]chRow{
		{"name": "bot", "source": "traces", "kind": "OpenTelemetry GenAI client", "events": uint64(4), "first_seen": uint32(10), "last_seen": uint32(20)},
	}, nil))
	require.NoError(t, err)
	assert.JSONEq(t, `[{"name": "bot", "sources": ["traces"], "kinds": ["OpenTelemetry GenAI client"], "events": 4,
		"first_seen": 10, "last_seen": 20}]`, string(b))
}
