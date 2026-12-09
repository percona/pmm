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


package models

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestOtelRetentionFollowsDataRetention(t *testing.T) {
	t.Parallel()
	s := &Settings{DataRetention: 45 * 24 * time.Hour}
	assert.Equal(t, 45, s.GetOtelLogsRetentionDays())
	assert.Equal(t, 45, s.GetOtelTracesRetentionDays())
	assert.Equal(t, 45, s.GetOtelMetricsRetentionDays())

	logs := 3
	s.Otel.LogsRetentionDays = &logs
	assert.Equal(t, 3, s.GetOtelLogsRetentionDays())
	assert.Equal(t, 45, s.GetOtelTracesRetentionDays())

	empty := &Settings{}
	assert.Equal(t, OtelLogsRetentionDaysDefault, empty.GetOtelLogsRetentionDays())
	assert.Equal(t, OtelClickHouseMetricsRetentionDaysDefault, empty.GetOtelMetricsRetentionDays())
}

func TestOtelRetentionZeroFollowsDataRetention(t *testing.T) {
	t.Parallel()
	zero, ten := 0, 10
	assert.NoError(t, validateOtelSettingsParams(&ChangeSettingsParams{OtelLogsRetentionDays: &zero}))
	minus := -1
	assert.Error(t, validateOtelSettingsParams(&ChangeSettingsParams{OtelLogsRetentionDays: &minus}))
	assert.NoError(t, validateOtelSettingsParams(&ChangeSettingsParams{OtelTracesRetentionDays: &ten}))
}
