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

package dump

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPMMDumpEnv(t *testing.T) {
	t.Parallel()

	env := pmmDumpEnv([]string{"PATH=/usr/bin", "PMM_DEBUG=1", "PMM_TOKEN=inherited", "PMM_DUMP_PASS=inherited", "PMM_PASS=inherited"})
	assert.Equal(t, []string{"PATH=/usr/bin", "PMM_DEBUG=1"}, env, "the variables of pmm-dump are its caller's only")
}

func TestPMMDumpCommandDropsInheritedVariables(t *testing.T) {
	t.Setenv("PMM_TOKEN", "inherited")
	t.Setenv("PMM_DUMP_PASS", "inherited")

	urls := &URLs{ClickhouseURL: "tcp://127.0.0.1:9000/pmm", VMURL: "http://127.0.0.1:9090/prometheus"}
	cmd := pmmDumpCommand(t.Context(), urls, "d1", nil, &Params{Cookie: "session"})

	assert.Contains(t, cmd.Env, "PMM_COOKIE=session")
	assert.NotContains(t, cmd.Env, "PMM_TOKEN=inherited")
	assert.NotContains(t, cmd.Env, "PMM_DUMP_PASS=inherited")
}
