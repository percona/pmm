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
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
)

// parityFixture holds the query rows of one window and the report the Python prototype made from them.
type parityFixture struct {
	Hours   float64             `json:"hours"`
	End     float64             `json:"end"`
	Depends map[string][]string `json:"depends"`
	Rows    map[string][]chRow  `json:"rows"`
	Audit   []struct {
		TS     float64 `json:"ts"`
		Actor  string  `json:"actor"`
		Agent  string  `json:"agent"`
		Action string  `json:"action"`
		Tool   string  `json:"tool"`
		Result string  `json:"result"`
		Detail string  `json:"detail"`
	} `json:"audit"`
	Expected any `json:"expected"`
}

func TestIncidentsParity(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join("testdata", "rca-*.json"))
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			t.Parallel()
			b, err := os.ReadFile(file)
			require.NoError(t, err)
			var fx parityFixture
			require.NoError(t, decodeJSON(b, &fx))

			audit := make([]*models.AIAgentAudit, 0, len(fx.Audit))
			for _, a := range fx.Audit {
				audit = append(audit, &models.AIAgentAudit{
					TS: time.UnixMicro(int64(a.TS * 1e6)), Actor: a.Actor, Agent: a.Agent, Action: a.Action, Tool: a.Tool,
					Result: a.Result, Detail: a.Detail,
				})
			}
			in := &rcaInput{
				agent: fx.Rows["agent"], gateway: fx.Rows["gateway"], keys: fx.Rows["keys"], sqlEval: fx.Rows["sql_eval"],
				recall: fx.Rows["recall"], versions: fx.Rows["versions"],
				changes: mergeChanges(fx.Rows["changes"], auditChangeRows(audit)),
			}
			deps := agentDeps{}
			for name, d := range fx.Depends {
				deps[name] = set(d...)
			}
			report := analyze(in, deps, fx.Hours, fx.End, bucketFor(fx.Hours), nil)

			out, err := json.Marshal(report)
			require.NoError(t, err)
			var got any
			require.NoError(t, decodeJSON(out, &got))
			if diff := jsonDiff("", fx.Expected, got); diff != "" {
				t.Fatalf("Go report differs from the Python one: %s", diff)
			}
		})
	}
}

func decodeJSON(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	return d.Decode(v)
}

// jsonDiff returns the first difference between two decoded JSON values; numbers may differ by float rounding.
func jsonDiff(path string, want, got any) string {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return fmt.Sprintf("%s: want object, got %v", path, got)
		}
		for k := range w {
			if _, ok := g[k]; !ok {
				return fmt.Sprintf("%s.%s: missing", path, k)
			}
		}
		for k := range g {
			if _, ok := w[k]; !ok {
				return fmt.Sprintf("%s.%s: unexpected", path, k)
			}
		}
		for k, wv := range w {
			if d := jsonDiff(path+"."+k, wv, g[k]); d != "" {
				return d
			}
		}
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return fmt.Sprintf("%s: want %d items, got %v", path, len(w), got)
		}
		for i := range w {
			if d := jsonDiff(fmt.Sprintf("%s[%d]", path, i), w[i], g[i]); d != "" {
				return d
			}
		}
	case json.Number:
		g, ok := got.(json.Number)
		if !ok {
			return fmt.Sprintf("%s: want %s, got %v", path, w, got)
		}
		wf, _ := w.Float64()
		gf, _ := g.Float64()
		if math.Abs(wf-gf) > 1e-9*math.Max(1, math.Abs(wf)) {
			return fmt.Sprintf("%s: want %s, got %s", path, w, g)
		}
	default:
		if want != got {
			return fmt.Sprintf("%s: want %#v, got %#v", path, want, got)
		}
	}
	return ""
}
