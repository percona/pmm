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
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestScore(t *testing.T) {
	t.Parallel()
	sc, reasons := score(queryStats{calls: 10, total: 100, blocks: 100}, nil)
	assert.Equal(t, 100, sc)
	assert.Empty(t, reasons)

	a := &planAnalysis{}
	a.seqScans = append(a.seqScans, struct {
		relation string
		rows     int64
	}{"customers", 50000})
	a.sorts = append(a.sorts, struct {
		rows       int64
		underLimit bool
	}{20000, false}, struct {
		rows       int64
		underLimit bool
	}{90000, true})
	sc, reasons = score(queryStats{calls: 2, total: 200, blocks: 4000}, a)
	assert.Equal(t, 15, sc)
	assert.Equal(t, []string{
		"seq scan on customers (~50000 rows)",
		"sort of ~20000 rows without limit pushdown",
		"2000 shared blocks per call",
		"mean time 100.0 ms",
	}, reasons)
}

func TestParseComments(t *testing.T) {
	t.Parallel()
	c := parseComments("agent='data-assistant',tool='run_sql',prompt_version='v2',traceparent='00-ab%2Dcd'")
	assert.Equal(t, "data-assistant", c["agent"])
	assert.Equal(t, "v2", c["prompt_version"])
	assert.Equal(t, "00-ab-cd", c["traceparent"])
}

func TestDiff(t *testing.T) {
	t.Parallel()
	var got []string
	n := diff(nil, map[string]string{"a": "1"}, func(k string, _, _ *string) { got = append(got, k) })
	assert.Zero(t, n, "the first snapshot is the baseline")

	prev := map[string]string{"setting:ef": "40", "index:x": "def", "index:gone": "d"}
	cur := map[string]string{"setting:ef": "1", "index:x": "def", "index:new": "d2"}
	n = diff(prev, cur, func(k string, old, now *string) {
		got = append(got, k+" "+changeVerb(old, now)+" "+orDash(old)+" -> "+orDash(now))
	})
	assert.Equal(t, 3, n)
	assert.Equal(t, []string{"index:gone removed d -> -", "index:new added - -> d2", "setting:ef changed 40 -> 1"}, got)
}
