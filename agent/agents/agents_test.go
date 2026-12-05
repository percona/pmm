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
		// DIGEST_TEXT as MySQL 8.0 and 8.4 record the polling queries.
		{"statement list digest", "SELECT ? AS `pmm_agent_rta` , `pps` . `THREAD_ID` AS `thd_id` , `pps` . `PROCESSLIST_ID` AS `conn_id` , IF ( `", true},
		{"row lock digest", "SELECT STRAIGHT_JOIN ? AS `pmm_agent_rta` , `r` . `trx_mysql_thread_id` AS `waiting_conn_id` , `b` . `trx_mysq", true},
		{"metadata lock digest", "SELECT STRAIGHT_JOIN ? AS `pmm_agent_rta` , `tw` . `PROCESSLIST_ID` AS `waiting_conn_id` , `tg` . `PROCESSLIST", true},
		{"statement list fingerprint", "select ? as pmm_agent_rta, pps.thread_id as thd_id, pps.processlist_id as conn_id", true},
		{"lock fingerprint", "select straight_join ? as pmm_agent_rta, r.trx_mysql_thread_id as waiting_conn_id, b.trx_mysql_thread_id as blocking_conn_id", true},
		{"tag as a later alias", "SELECT `c` , ? AS `pmm_agent_rta` FROM `t`", false},
		{"tag as a column and table", "SELECT `pmm_agent_rta` FROM `pmm_agent_rta` WHERE `id` = ?", false},
		{"unrelated", "SELECT `c` FROM `sbtest1` WHERE `id` = ?", false},
		{"empty", "", false},
	} {
		assert.Equal(t, tc.rta, IsRTAQuery(tc.query), tc.name)
	}
}
