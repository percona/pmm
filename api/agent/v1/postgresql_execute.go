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

package agentv1

// PostgreSQLExecuteResult is the JSON output of the PostgreSQL execute action.
type PostgreSQLExecuteResult struct {
	// RowsAffected is the count from the statement's command tag: rows changed, or rows returned by a SELECT.
	RowsAffected int64 `json:"rows_affected"`
	// Columns and Rows are set when the statement returns rows; values are JSON scalars, other types become text.
	Columns []string `json:"columns,omitempty"`
	Rows    [][]any  `json:"rows,omitempty"`
	// Truncated reports that the statement returned more rows than max_rows.
	Truncated bool `json:"truncated,omitempty"`
}
