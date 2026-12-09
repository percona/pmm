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
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
)

const t0 = 1796827680.0

func values(vs ...float64) []point {
	pts := make([]point, len(vs))
	for i, v := range vs {
		pts[i] = point{t: t0 + float64(i*120), v: v, ok: true}
	}
	return pts
}

func counts(kn ...[2]float64) []point {
	pts := make([]point, len(kn))
	for i, x := range kn {
		pts[i] = point{t: t0 + float64(i*120), k: x[0], n: x[1]}
	}
	return pts
}

func repeat(v float64, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func concat(parts ...[]float64) []float64 {
	var out []float64
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func repeatKN(k, n float64, times int) [][2]float64 {
	out := make([][2]float64, times)
	for i := range out {
		out[i] = [2]float64{k, n}
	}
	return out
}

func TestDetect(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		vals          []float64
		bad           string
		minDelta      float64
		floor, ratio  float64
		wantOnsets    []int
		wantRecovered []int
	}{
		{
			name: "flat", vals: repeat(1000, 20), bad: "up", minDelta: 3000, floor: 300, ratio: 2.5,
		},
		{
			name: "step up and back", vals: concat(repeat(1000, 10), repeat(9000, 6), repeat(1000, 6)),
			bad: "up", minDelta: 3000, floor: 300, ratio: 2.5, wantOnsets: []int{9}, wantRecovered: []int{16},
		},
		{
			name: "still bad", vals: concat(repeat(1000, 10), repeat(9000, 6)),
			bad: "up", minDelta: 3000, floor: 300, ratio: 2.5, wantOnsets: []int{9}, wantRecovered: []int{-1},
		},
		{
			name: "below ratio", vals: concat(repeat(10000, 10), repeat(14000, 6)),
			bad: "up", minDelta: 3000, floor: 300, ratio: 2.5,
		},
		{
			name: "drop down", vals: concat(repeat(0.9, 8), repeat(0.3, 6), repeat(0.9, 6)),
			bad: "down", minDelta: 0.2, floor: 0.02, wantOnsets: []int{7}, wantRecovered: []int{14},
		},
		{
			name: "two episodes", vals: concat(repeat(1000, 8), repeat(9000, 4), repeat(1000, 8), repeat(9000, 4)),
			bad: "up", minDelta: 3000, floor: 300, ratio: 2.5, wantOnsets: []int{7, 19}, wantRecovered: []int{12, -1},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			found := detect(values(tc.vals...), tc.bad, tc.minDelta, tc.floor, tc.ratio, 4, 3)
			require.Len(t, found, len(tc.wantOnsets))
			for i, a := range found {
				assert.InDelta(t, t0+float64(tc.wantOnsets[i]*120), a.onset, 0)
				if tc.wantRecovered[i] < 0 {
					assert.Zero(t, a.recovered)
				} else {
					assert.InDelta(t, t0+float64(tc.wantRecovered[i]*120), a.recovered, 0)
				}
			}
		})
	}
}

func TestDetectSkipsMissingValues(t *testing.T) {
	t.Parallel()
	pts := values(concat(repeat(1000, 10), repeat(9000, 6))...)
	pts[3].ok = false
	found := detect(pts, "up", 3000, 300, 2.5, 4, 3)
	require.Len(t, found, 1)
	assert.InDelta(t, pts[9].t, found[0].onset, 0)
	assert.InDelta(t, 1000, found[0].before, 0)
	assert.InDelta(t, 9000, found[0].worst, 0)
}

func TestDetectRate(t *testing.T) {
	t.Parallel()
	spike := slices.Concat(repeatKN(0, 2, 10), [][2]float64{{1, 1}}, repeatKN(0, 2, 10))
	outage := slices.Concat(repeatKN(0, 2, 10), repeatKN(2, 2, 5), repeatKN(0, 2, 5))
	ongoing := slices.Concat(repeatKN(0, 2, 10), repeatKN(2, 2, 5))

	for _, tc := range []struct {
		name          string
		kn            [][2]float64
		wantOnset     int
		wantRecovered int
	}{
		{name: "one failed task of one is not an incident", kn: spike, wantOnset: -1},
		{name: "outage and recovery", kn: outage, wantOnset: 10, wantRecovered: 15},
		{name: "still failing", kn: ongoing, wantOnset: 10, wantRecovered: -1},
		{name: "no tasks", kn: repeatKN(0, 0, 20), wantOnset: -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			found := detectRate(counts(tc.kn...), "up", 0.25)
			if tc.wantOnset < 0 {
				assert.Empty(t, found)
				return
			}
			require.Len(t, found, 1)
			a := found[0]
			assert.InDelta(t, t0+float64(tc.wantOnset*120), a.onset, 0)
			assert.InDelta(t, 0, a.before, 1e-9)
			assert.InDelta(t, 1, a.after, 1e-9)
			assert.InDelta(t, 1, a.worst, 1e-9)
			if tc.wantRecovered < 0 {
				assert.Zero(t, a.recovered)
			} else {
				assert.InDelta(t, t0+float64(tc.wantRecovered*120), a.recovered, 0)
			}
		})
	}
}

func TestVersionAnomalies(t *testing.T) {
	t.Parallel()
	end := t0 + 3*3600
	row := func(pv string, n, mean, vr, first, last float64) chRow {
		return chRow{"ent": "data-assistant", "pv": pv, "n": n, "mean": mean, "var": vr, "first": first, "last": last}
	}
	for _, tc := range []struct {
		name      string
		rows      []chRow
		want      bool
		recovered float64
	}{
		{
			name: "worse new version",
			rows: []chRow{row("v1", 50, 80, 25, t0, t0+3600), row("v2", 20, 40, 25, t0+3600, end-60)},
			want: true,
		},
		{
			name:      "older worse version",
			rows:      []chRow{row("v2", 20, 40, 25, t0+3600, t0+5000), row("v1", 50, 80, 25, t0, end-60)},
			want:      true,
			recovered: t0 + 5120,
		},
		{
			name:      "worse version no longer used",
			rows:      []chRow{row("v1", 50, 80, 25, t0, t0+3600), row("v2", 20, 40, 25, t0+3600, end-1200)},
			want:      true,
			recovered: end - 1200 + 120,
		},
		{
			name: "small difference",
			rows: []chRow{row("v1", 50, 80, 25, t0, t0+3600), row("v2", 20, 70, 25, t0+3600, end-60)},
		},
		{
			name: "too few scores",
			rows: []chRow{row("v1", 50, 80, 25, t0, t0+3600), row("v2", 5, 40, 25, t0+3600, end-60)},
		},
		{
			name: "one version",
			rows: []chRow{row("v1", 50, 80, 25, t0, t0+3600)},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			found := versionAnomalies(tc.rows, end, 120)
			if !tc.want {
				assert.Empty(t, found)
				return
			}
			require.Len(t, found, 1)
			a := found[0]
			assert.Equal(t, "sql:data-assistant", a.entity)
			assert.Equal(t, "SQL quality score of prompt v2 (vs v1)", a.label)
			assert.InDelta(t, t0+3600, a.onset, 0)
			assert.InDelta(t, tc.recovered, a.recovered, 0)
		})
	}
}

func TestBuildChanges(t *testing.T) {
	t.Parallel()
	in := &rcaInput{
		changes: []chRow{
			{"t": t0 + 10, "ev": "db.change", "db": "shop", "kind": "setting", "obj": "hnsw.ef_search", "chg": "added", "old": "", "new": "1"},
			{
				"t": t0 + 20, "ev": "db.change", "db": "shop", "kind": "index", "obj": "docs_embedding_idx", "chg": "removed",
				"old": "CREATE INDEX docs_embedding_idx ON public.docs USING hnsw (embedding)", "new": "",
			},
			{
				"t": t0 + 30, "ev": "db.change", "db": "gateway", "kind": "model", "obj": "mac-agent", "chg": "changed",
				"old": "qwen at http://a", "new": "llama at http://b",
			},
			{
				"t": t0 + 40, "ev": "agent.audit", "agent": "data-assistant", "action": "config", "actor": "admin",
				"detail": `{"prompt_version": "v2", "burst_until": 123}`,
			},
			{"t": t0 + 50, "ev": "agent.audit", "agent": "coding-agent", "action": "budget", "actor": "admin", "detail": `{"max_budget": 5.0}`},
			{"t": t0 + 60, "ev": "agent.audit", "agent": "dba-agent", "action": "approve", "actor": "admin", "tool": "create_index", "result": "approved"},
			{"t": t0 + 70, "ev": "agent.audit", "agent": "dba-agent", "action": "mcp.call", "actor": "gateway"},
		},
		recall: []chRow{
			{"t": t0, "ef": "40", "idx": "true"},
			{"t": t0 + 60, "ef": "1", "idx": "true"},
			{"t": t0 + 600, "ef": "1", "idx": "false"},
		},
		agent: []chRow{
			{"t": t0, "ent": "data-assistant", "pvs": []string{"v1"}},
			{"t": t0 + 120, "ent": "data-assistant", "pvs": []string{"v1", "v2"}},
		},
	}
	changes := buildChanges(in)
	got := make([]string, 0, len(changes))
	for _, c := range changes {
		got = append(got, c.kind+" | "+c.text)
	}
	assert.Equal(t, []string{
		"db.setting | shop: setting hnsw.ef_search set (default → 1)",
		"db.index | shop: index docs_embedding_idx removed",
		"gateway.model | gateway: model mac-agent now llama at http://b (was qwen at http://a)",
		"prompt | data-assistant: prompt version set to v2",
		"traffic | data-assistant: traffic burst started",
		"budget | coding-agent: budget set to 5.0 USD",
		"approval | dba-agent: create_index approved",
		"probe | HNSW index on docs gone (seen by the recall probe)",
	}, got, "the ef_search probe at t0+60 and the trace probe of v2 confirm logged changes")
}

func TestMergeChanges(t *testing.T) {
	t.Parallel()
	otel := []chRow{
		{"t": t0 + 10, "ev": "db.change", "db": "shop", "kind": "setting", "obj": "work_mem", "chg": "changed", "old": "4MB", "new": "1GB"},
		{"t": t0 + 30, "ev": "agent.audit", "agent": "dba-agent", "action": "block", "actor": "admin", "result": "ok", "detail": "{}"},
	}
	audit := auditChangeRows([]*models.AIAgentAudit{
		{TS: time.Unix(int64(t0)+15, 0), Action: "db.change", Detail: `{"database": "shop", "kind": "setting", "object": "work_mem", "change": "changed", "old": "4MB", "new": "1GB"}`},
		{TS: time.Unix(int64(t0)+20, 0), Action: "db.change", Detail: `{"database": "shop", "kind": "setting", "object": "work_mem", "change": "changed", "old": "1GB", "new": "4MB"}`},
		{TS: time.Unix(int64(t0)+31, 0), Actor: "admin", Agent: "dba-agent", Action: "block", Result: "ok", Detail: "{}"},
		{TS: time.Unix(int64(t0)+40, 0), Actor: "admin", Agent: "dba-agent", Action: "retire"},
	})
	require.Len(t, audit, 3)
	merged := mergeChanges(otel, audit)
	ts := make([]float64, 0, len(merged))
	for _, r := range merged {
		ts = append(ts, r.f("t"))
	}
	assert.Equal(t, []float64{t0 + 10, t0 + 20, t0 + 30}, ts)
}

func anomalyOf(sig, ent string, onset, recovered, z float64) *anomaly {
	def := signalByName[sig]
	a := &anomaly{
		onset: onset, recovered: recovered, z: z, signal: sig, layer: def.layer, label: def.label, name: ent,
		before: 0, after: 1, worst: 1,
	}
	a.entity, a.agent = entityOf(sig, ent)
	if i := len("model:"); len(ent) > i && ent[:i] == "model:" {
		a.name = ent[i:]
	}
	return a
}

func TestGroupIncidents(t *testing.T) {
	t.Parallel()
	deps := agentDeps{
		"support-bot":    set("vector:docs", "model:mac-agent", "db:shop"),
		"data-assistant": set("db:shop", "model:mac-agent"),
		"coding-agent":   set("mcp:app_db", "db:shop_dev"),
	}
	names := []string{"coding-agent", "data-assistant", "support-bot"}

	t.Run("model outage hits two agents", func(t *testing.T) {
		t.Parallel()
		anomalies := []*anomaly{
			anomalyOf("errors", "support-bot", t0+240, t0+1200, 8),
			anomalyOf("errors", "data-assistant", t0+240, t0+1200, 6),
			anomalyOf("model_errors", "model:mac-agent", t0+120, t0+1080, 12),
			anomalyOf("latency", "coding-agent", t0+9000, 0, 4),
		}
		incidents := groupIncidents(anomalies, nil, 120, deps, names)
		require.Len(t, incidents, 2)

		assert.Equal(t, "ongoing", incidents[0].Status)
		assert.Equal(t, "agent", incidents[0].RootCause.Layer)
		assert.Equal(t, "Look at agent:coding-agent in the AI agents dashboards around 17:18 UTC.", incidents[0].RootCause.Fix)

		inc := incidents[1]
		assert.Equal(t, "1796827800-model_errors-mac-agent", inc.ID)
		assert.Equal(t, "resolved", inc.Status)
		require.NotNil(t, inc.Resolved)
		assert.InDelta(t, t0+1200, *inc.Resolved, 0)
		assert.Equal(t, "critical", inc.Severity)
		assert.Equal(t, "Task error rate of support-bot and 1 more agent(s)", inc.Title)
		assert.Equal(t, "model", inc.RootCause.Layer)
		assert.Equal(t, "mac-agent", inc.RootCause.Entity)
		assert.Equal(t, "high", inc.RootCause.Confidence)
		assert.Equal(t, []string{"data-assistant", "support-bot"}, inc.AffectedAgents)
		assert.Len(t, inc.Evidence, 3)
		// model depth 2, earliest +2, z 10/5 +2, explains 2
		assert.InDelta(t, 8, inc.Candidates[0].Score, 1e-9)
		assert.Equal(t, "anomaly", inc.Timeline[0].Type)
		assert.Nil(t, inc.Timeline[0].Actor)
	})

	t.Run("a setting change explains the recall drop", func(t *testing.T) {
		t.Parallel()
		changes := buildChanges(&rcaInput{changes: []chRow{
			{"t": t0 + 100, "ev": "db.change", "db": "shop", "kind": "setting", "obj": "hnsw.ef_search", "chg": "added", "new": "1"},
			{"t": t0 + 110, "ev": "db.change", "db": "shop_dev", "kind": "setting", "obj": "work_mem", "chg": "added", "new": "1GB"},
		}})
		anomalies := []*anomaly{
			anomalyOf("recall", "docs (pgvector)", t0+120, t0+1200, 20),
			anomalyOf("retrieval", "support-bot", t0+240, t0+1200, 5),
		}
		incidents := groupIncidents(anomalies, changes, 120, deps, names)
		require.Len(t, incidents, 1)
		inc := incidents[0]
		assert.Equal(t, "vector store", inc.RootCause.Layer)
		assert.Equal(t, "high", inc.RootCause.Confidence)
		require.NotNil(t, inc.RootCause.Change)
		assert.Equal(t, "shop: setting hnsw.ef_search set (default → 1)", *inc.RootCause.Change)
		assert.Equal(t, "Undo the setting change on shop: `ALTER SYSTEM RESET hnsw.ef_search; SELECT pg_reload_conf();`", inc.RootCause.Fix)
		assert.Equal(t, "Right article retrieved of support-bot", inc.Title)
		require.Len(t, inc.Timeline, 5)
		assert.Equal(t, "change", inc.Timeline[0].Type)
		require.NotNil(t, inc.Timeline[0].Actor)
		assert.Equal(t, "database", *inc.Timeline[0].Actor)
	})

	t.Run("an episode that ended does not join the next", func(t *testing.T) {
		t.Parallel()
		anomalies := []*anomaly{
			anomalyOf("errors", "support-bot", t0, t0+240, 5),
			anomalyOf("latency", "support-bot", t0+600, 0, 5),
		}
		incidents := groupIncidents(anomalies, nil, 120, deps, names)
		require.Len(t, incidents, 2)
		assert.Equal(t, "ongoing", incidents[0].Status)
		assert.Equal(t, "warning", incidents[0].Severity)
	})
}

func TestFixFor(t *testing.T) {
	t.Parallel()
	model := anomalyOf("model_errors", "model:mac-agent", t0, 0, 5)
	model.extra.list = []string{"litellm.InternalServerError"}
	refusal := anomalyOf("refusals", "coding-agent", t0, 0, 5)
	refusal.extra = extra{dict: true, budget: 3}
	blocked := anomalyOf("refusals", "coding-agent", t0, 0, 5)
	blocked.extra = extra{dict: true}
	for _, tc := range []struct {
		name   string
		root   *anomaly
		change *change
		want   string
	}{
		{
			"setting changed", model, &change{kind: "db.setting", chg: "changed", object: "work_mem", old: "4MB", database: "shop"},
			"Undo the setting change on shop: `ALTER SYSTEM SET work_mem = '4MB'; SELECT pg_reload_conf();`",
		},
		{
			"index dropped", model, &change{kind: "db.index", chg: "removed", old: "CREATE INDEX i ON t (c)", database: "shop"},
			"Recreate the index on shop: `CREATE INDEX i ON t (c);`",
		},
		{
			"probe ef_search", model, &change{kind: "probe", text: "vector search ef_search 40 → 1 (seen by the recall probe)"},
			"Reset the vector search setting: `ALTER SYSTEM RESET hnsw.ef_search; SELECT pg_reload_conf();`",
		},
		{
			"probe index", model, &change{kind: "probe", text: "HNSW index on docs gone (seen by the recall probe)"},
			"Recreate the HNSW index on docs (vector search falls back to an exact scan without it).",
		},
		{
			"model swapped", model, &change{kind: "gateway.model", object: "mac-agent", old: "qwen"},
			"Compare the agents before and after the model behind mac-agent changed; point mac-agent back to qwen in the gateway if the new model is worse.",
		},
		{"model added", model, &change{kind: "gateway.model", object: "mac-agent"}, "Check the model now behind mac-agent."},
		{
			"prompt with previous", model, &change{kind: "prompt", agent: "data-assistant", previous: "v1"},
			"Roll data-assistant back to prompt v1 in AI > Agents",
		},
		{
			"prompt", model, &change{kind: "prompt", agent: "data-assistant"},
			"Roll data-assistant back to its previous prompt version in AI > Agents",
		},
		{"block", model, &change{kind: "block", agent: "dba-agent"}, "Unblock dba-agent in AI > Agents if the block was not intended."},
		{"budget", model, &change{kind: "budget", agent: "dba-agent"}, "Raise dba-agent's budget in AI > Agents."},
		{"model errors", model, nil, "Check the model server behind mac-agent (last error: litellm.InternalServerError)"},
		{"model latency", anomalyOf("model_latency", "model:mac-agent", t0, 0, 5), nil, "Check the model server behind mac-agent."},
		{"mcp", anomalyOf("mcp_errors", "mcp:pmm", t0, 0, 5), nil, "Check the MCP server pmm and the database it reaches."},
		{"budget hit", refusal, nil, "coding-agent hit its budget: raise it in AI > Agents, or find what made it spend more."},
		{"blocked key", blocked, nil, "The gateway refuses coding-agent (blocked key): unblock it in AI > Agents if that is not intended."},
		{
			"sql score", anomalyOf("sql_score", "support-bot", t0, 0, 5), nil,
			"Open QAN filtered on agent=support-bot and compare the plans of its new queries with the old ones.",
		},
		{
			"recall", anomalyOf("recall", "docs (pgvector)", t0, 0, 5), nil,
			"Check the vector index and the search settings (hnsw.ef_search) on the docs table.",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, fixFor(tc.root, tc.change))
		})
	}
}

func TestFmtValue(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		sig  string
		v    float64
		want string
	}{
		{"errors", 0.125, "12%"},
		{"errors", 1, "100%"},
		{"latency", 999.6, "1000 ms"},
		{"latency", 2450, "2.5 s"},
		{"latency", 250, "250 ms"},
		{"recall", 0.5, "0.5"},
		{"recall", 0.98765, "0.988"},
		{"sql_score", 72.5, "72"},
		{"sql_score", 0.0001234, "0.000123"},
	} {
		assert.Equal(t, tc.want, fmtValue(tc.sig, tc.v), "%s %v", tc.sig, tc.v)
	}
}

func TestPyRound(t *testing.T) {
	t.Parallel()
	assert.InDelta(t, 0.12, pyRound(0.125, 2), 0)
	assert.InDelta(t, 2.0, pyRound(2.5, 0), 0)
	assert.InDelta(t, 3.9, pyRound(3.86, 1), 0)
	assert.InDelta(t, 6.46, pyRound(6.456666, 2), 0)
}

func TestChRow(t *testing.T) {
	t.Parallel()
	r := chRow{"u": uint32(7), "n": json.Number("12"), "nan": "nan", "arr": []any{"a", "", "b"}, "js": `["x",""]`, "one": "y"}
	assert.InDelta(t, 7, r.f("u"), 0)
	assert.InDelta(t, 12, r.f("n"), 0)
	_, ok := r.num("nan")
	assert.False(t, ok)
	_, ok = r.num("missing")
	assert.False(t, ok)
	assert.Equal(t, []string{"a", "b"}, r.list("arr"))
	assert.Equal(t, []string{"x"}, r.list("js"))
	assert.Equal(t, []string{"y"}, r.list("one"))
	assert.Empty(t, r.list("missing"))
}

func TestAnalyzeEmpty(t *testing.T) {
	t.Parallel()
	rep := analyze(&rcaInput{}, agentDeps{}, 3, t0+3*3600, 120, nil)
	assert.Empty(t, rep.Incidents)
	assert.NotNil(t, rep.Incidents)
	assert.NotNil(t, rep.Changes)
	assert.NotNil(t, rep.Notes)
	assert.Equal(t, IncidentWindow{Start: t0, End: t0 + 3*3600, Hours: 3, BucketS: 120}, rep.Window)
	assert.Equal(t, "## No incidents in the last 3 h\n\nNo agent, gateway, database or vector-search signal moved out of its normal range.",
		rep.Markdown)
	b, err := json.Marshal(rep)
	require.NoError(t, err)
	assert.JSONEq(t, `{"window": {"start": 1796827680, "end": 1796838480, "hours": 3, "bucket_s": 120}, "incidents": [],
		"changes": [], "notes": [], "markdown": "## No incidents in the last 3 h\n\nNo agent, gateway, database or vector-search signal moved out of its normal range."}`,
		string(b))
}

func TestBucketAndRange(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 120, bucketFor(3))
	assert.Equal(t, 300, bucketFor(12))
	assert.Equal(t, 600, bucketFor(24))
	assert.Equal(t, "Timestamp >= fromUnixTimestamp64Milli(toInt64(1796827680000)) AND Timestamp < fromUnixTimestamp64Milli(toInt64(1796838480500))",
		timeRange(t0, t0+3*3600+0.5))
}
