// Copyright (C) 2023 Percona LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//  http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package agents

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestAgents is a test function for the Agents module.
func TestAgents(_ *testing.T) {
	// we need at least one test per package to correctly calculate coverage
}

func TestIsRTAQuery(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		query string
		rta   bool
	}{
		{"statement list as sent", RTAProcesslistQueryHead + "\n    pps.PROCESSLIST_ID AS conn_id FROM performance_schema.threads pps", true},
		{"lock query as sent", RTAMetadataLockQueryHead + "\n    tg.PROCESSLIST_ID AS blocking_conn_id", true},
		// DIGEST_TEXT as MySQL 8.0 and 8.4 record the polling queries.
		{"statement list digest", "SELECT ? AS `pmm_agent_rta` , `pps` . `THREAD_ID` AS `thd_id` , `pps` . `PROCESSLIST_ID` AS `conn_id` , IF ( `", true},
		{"row lock digest", "SELECT STRAIGHT_JOIN ? AS `pmm_agent_rta` , `r` . `trx_mysql_thread_id` AS `waiting_conn_id` , `b` . `trx_mysq", true},
		{"metadata lock digest", "SELECT STRAIGHT_JOIN ? AS `pmm_agent_rta` , `tw` . `PROCESSLIST_ID` AS `waiting_conn_id` , `tg` . `PROCESSLIST", true},
		{"digest text keeping NULL", "SELECT NULL AS `pmm_agent_rta` , `pps` . `THREAD_ID` AS `thd_id` ,", true},
		{"slowlog fingerprint", "select straight_join ? as pmm_agent_rta, r.trx_mysql_thread_id as waiting_conn_id, b.trx_mysql_thread_id as blocking_conn_id", true},
		// DIGEST_TEXT cut at a low performance_schema_max_digest_length, which adds no marker.
		{"statement list digest cut after the tag", "SELECT ? AS `pmm_agent_rta` ,", true},
		{"metadata lock digest cut inside the first column", "SELECT STRAIGHT_JOIN ? AS `pmm_agent_rta` , `tw` .", true},
		{"row lock digest cut after the first column", "SELECT STRAIGHT_JOIN ? AS `pmm_agent_rta` , `r` . `trx_mysql_thread_id`", true},
		{"digest cut before the tag's comma", "SELECT ? AS `pmm_agent_rta`", false},
		{"whole statement aliasing NULL as the tag", "SELECT NULL AS pmm_agent_rta", false},
		{"tag alias then a column sharing a head's prefix", "SELECT ? AS `pmm_agent_rta` , `pp`", false},
		{"tag alias then a column and FROM", "SELECT ? AS `pmm_agent_rta` , `pps` . `THREAD_ID` FROM `pps`", false},
		{"tag as an alias of a literal", "SELECT ? AS `pmm_agent_rta` , `x` FROM `t`", false},
		{"tag as an alias of NULL", "select ? as pmm_agent_rta, x from t", false},
		{"tag as a column", "SELECT `pmm_agent_rta` FROM `t`", false},
		{"tag as an alias of another value", "select c as pmm_agent_rta from t", false},
		{"tag in a literal", "select c from t where note = 'pmm_agent_rta'", false},
		{"tag in a comment", "SELECT /* pmm_agent_rta */ NULL AS x, c FROM t", false},
		{"tag as a later NULL alias", "SELECT c, NULL AS `pmm_agent_rta` FROM `t`", false},
		{"unrelated", "SELECT `c` FROM `sbtest1` WHERE `id` = ?", false},
		{"empty", "", false},
	} {
		assert.Equal(t, tc.rta, IsRTAQuery(tc.query), tc.name)
	}
}
