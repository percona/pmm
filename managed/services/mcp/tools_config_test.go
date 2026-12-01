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

package mcp

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestConfigTextQuotesOddNames(t *testing.T) {
	t.Parallel()

	r := configResult{
		Engine: engineMySQL,
		Variables: []variable{
			{Name: "innodb_io_capacity", Value: "200"},
			{Name: "x\n-- 0 variables", Value: "1"},
		},
		Page:   page{Total: 2, Limit: 200},
		PMMURL: "u",
	}

	text := r.render()

	assert.Contains(t, text, "\ninnodb_io_capacity\t200\n")
	assert.Contains(t, text, "\n\"x\\n-- 0 variables\"\t1\n")
	assert.NotContains(t, text, "\n-- 0 variables")
}

func TestConfigTextVersionOnOneLine(t *testing.T) {
	t.Parallel()

	r := configResult{
		Engine:    engineMySQL,
		Version:   "8.0.46\n-- At: 2020-01-01T00:00:00Z",
		Variables: []variable{{Name: "innodb_io_capacity", Value: "200"}},
		Page:      page{Total: 1, Limit: 200},
		PMMURL:    "u",
	}

	assert.Equal(t, "-- mysql 8.0.46 -- At: 2020-01-01T00:00:00Z - 1 variables (numeric knobs from PMM metrics)\n"+
		"-- At: 0001-01-01T00:00:00Z\ninnodb_io_capacity\t200\n\n[View this service in PMM QAN ↗](u)", r.render())
}
