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

package duetime

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseBackupScheduleRefusals(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		cron, zone string
		want       error
	}{
		"empty":                        {"", "UTC", errFields},
		"four fields":                  {"0 2 * *", "UTC", errFields},
		"seconds":                      {"0 0 2 * * *", "UTC", errFields},
		"a word":                       {"@daily", "UTC", errFields},
		"an interval":                  {"@every 2h", "UTC", errFields},
		"a zone in the expression":     {"CRON_TZ=Europe/Warsaw 0 2 * * *", "UTC", errFields},
		"a zone and nothing else":      {"TZ=Europe/Warsaw", "UTC", errFields},
		"out of range":                 {"60 2 * * *", "UTC", errFields},
		"every minute":                 {"* * * * *", "UTC", errOften},
		"twice an hour":                {"0,30 * * * *", "UTC", errOften},
		"twice in one hour of the day": {"0,59 3 * * *", "UTC", errOften},
		"twice in one hour of a year":  {"10-11 3 29 2 *", "UTC", errOften},
		"never":                        {"0 2 30 2 *", "UTC", errNever},
		"no minute at all":             {", 2 * * *", "UTC", errNever},
		"no zone":                      {"0 2 * * *", "", errZone},
		"the server's zone":            {"0 2 * * *", "Local", errZone},
		"an unknown zone":              {"0 2 * * *", "Europe/Nowhere", errZone},
		"a path":                       {"0 2 * * *", "../etc/passwd", errZone},
		"not an IANA name":             {"0 2 * * *", "right/Europe/Warsaw", errZone},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := Parse(tc.cron, tc.zone)
			assert.Equal(t, tc.want, err)
		})
	}
	for _, cron := range []string{"0 * * * *", "0,0 * * * *", "5/60 * * * *", "59 23,0 * * *", "0 2 29 2 *", "0 2 * * MON"} {
		_, err := Parse(cron, "UTC")
		assert.NoError(t, err, cron)
	}
}

func TestBackupScheduleNext(t *testing.T) {
	t.Parallel()

	const local = "2006-01-02 15:04 -07:00"
	for name, tc := range map[string]struct {
		cron, zone string
		after      string
		want       []string
	}{
		"no clock change": {
			"30 2 * * *", "Europe/Warsaw", "2026-06-01 02:30 +02:00",
			[]string{"2026-06-02 02:30 +02:00", "2026-06-03 02:30 +02:00"},
		},
		"monthly": {
			"0 4 31 * *", "UTC", "2026-01-31 04:00 +00:00",
			[]string{"2026-03-31 04:00 +00:00", "2026-05-31 04:00 +00:00"},
		},
		"leap day": {
			"0 4 29 2 *", "UTC", "2026-01-31 04:00 +00:00",
			[]string{"2028-02-29 04:00 +00:00"},
		},
		"daily in the gap": {
			"30 2 * * *", "Europe/Warsaw", "2026-03-28 02:30 +01:00",
			[]string{"2026-03-29 03:00 +02:00", "2026-03-30 02:30 +02:00"},
		},
		"daily in the repeated hour": {
			"30 2 * * *", "Europe/Warsaw", "2026-10-24 02:30 +02:00",
			[]string{"2026-10-25 02:30 +02:00", "2026-10-26 02:30 +01:00"},
		},
		"weekly in the gap, America": {
			"15 2 * * 0", "America/New_York", "2026-03-01 02:15 -05:00",
			[]string{"2026-03-08 03:00 -04:00", "2026-03-15 02:15 -04:00"},
		},
		"midnight in the gap": {
			"0 0 * * *", "Africa/Cairo", "2026-04-23 00:00 +02:00",
			[]string{"2026-04-24 01:00 +03:00", "2026-04-25 00:00 +03:00"},
		},
		"two hours, one in the gap": {
			"30 2,3 * * *", "Europe/Warsaw", "2026-03-28 03:30 +01:00",
			[]string{"2026-03-29 03:00 +02:00", "2026-03-30 02:30 +02:00", "2026-03-30 03:30 +02:00"},
		},
		"the gap ends at another due time": {
			"0 2,3 * * *", "Europe/Warsaw", "2026-03-28 03:00 +01:00",
			[]string{"2026-03-29 03:00 +02:00", "2026-03-30 02:00 +02:00"},
		},
		"daily in a gap of 30 minutes": {
			"15 2 * * *", "Australia/Lord_Howe", "2026-10-03 02:15 +10:30",
			[]string{"2026-10-04 02:30 +11:00", "2026-10-05 02:15 +11:00"},
		},
		"daily in 30 repeated minutes": {
			"45 1 * * *", "Australia/Lord_Howe", "2026-04-04 01:45 +11:00",
			[]string{"2026-04-05 01:45 +11:00", "2026-04-06 01:45 +10:30"},
		},
		"hourly over the gap": {
			"30 * * * *", "Europe/Warsaw", "2026-03-29 00:30 +01:00",
			[]string{"2026-03-29 01:30 +01:00", "2026-03-29 03:30 +02:00", "2026-03-29 04:30 +02:00"},
		},
		"hourly over the repeated hour": {
			"30 * * * *", "Europe/Warsaw", "2026-10-25 01:30 +02:00",
			[]string{"2026-10-25 02:30 +02:00", "2026-10-25 02:30 +01:00", "2026-10-25 03:30 +01:00"},
		},
		"hourly over a gap of 30 minutes": {
			"0 * * * *", "Australia/Lord_Howe", "2026-10-04 01:00 +10:30",
			[]string{"2026-10-04 02:30 +11:00", "2026-10-04 04:00 +11:00", "2026-10-04 05:00 +11:00"},
		},
		"hourly over 30 repeated minutes": {
			"45 * * * *", "Australia/Lord_Howe", "2026-04-05 00:45 +11:00",
			[]string{"2026-04-05 01:45 +11:00", "2026-04-05 02:45 +10:30", "2026-04-05 03:45 +10:30"},
		},
		"asked between the two passes": {
			"30 2 * * *", "Europe/Warsaw", "2026-10-25 02:10 +01:00",
			[]string{"2026-10-26 02:30 +01:00"},
		},
		"a change of two hours": {
			"30 1 * * *", "Antarctica/Troll", "2026-03-28 01:30 +00:00",
			[]string{"2026-03-29 03:00 +02:00", "2026-03-30 01:30 +02:00"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			schedule, err := Parse(tc.cron, tc.zone)
			require.NoError(t, err)
			at, err := time.Parse(local, tc.after)
			require.NoError(t, err)
			for _, want := range tc.want {
				at = schedule.Next(at)
				assert.Equal(t, want, at.In(schedule.location).Format(local))
			}
		})
	}
}

// TestBackupScheduleNextOverAYear walks whole years of due times, clock changes included.
func TestBackupScheduleNextOverAYear(t *testing.T) {
	t.Parallel()

	zones := []string{
		"UTC", "Europe/Warsaw", "America/New_York", "America/Santiago", "Australia/Lord_Howe", "Asia/Kathmandu",
		"Africa/Casablanca", "Antarctica/Troll", "Pacific/Chatham",
	}
	start := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	end := start.AddDate(1, 0, 0)
	for _, zone := range zones {
		t.Run(zone, func(t *testing.T) {
			t.Parallel()

			// a due time depends on the clock changes near it only, so one minute walks the hours of the whole year
			assertHourly(t, "30 * * * *", zone, start, end)
			changes := clockChanges(t, zone, start, end)
			assert.Equal(t, zone == "UTC" || zone == "Asia/Kathmandu", len(changes) == 0)
			for _, minute := range []string{"0", "15", "30", "45"} {
				daily := walkSchedule(t, minute+" 2 * * *", zone, start, end)
				assert.Len(t, daily, 365, "one run on every night")
				for i := 1; i < len(daily); i++ {
					assert.NotEqual(t, daily[i-1].Format(time.DateOnly), daily[i].Format(time.DateOnly))
				}
				for _, change := range changes {
					assertHourly(t, minute+" * * * *", zone, change.Add(-2*window), change.Add(2*window))
				}
			}
		})
	}
}

// assertHourly checks that a schedule of every hour is due an hour apart between start and end.
func assertHourly(t *testing.T, cron, zone string, start, end time.Time) {
	t.Helper()
	hourly := walkSchedule(t, cron, zone, start, end)
	assert.Greater(t, len(hourly), int(end.Sub(start).Hours())-3)
	for i := 1; i < len(hourly); i++ {
		interval := hourly[i].Sub(hourly[i-1])
		if zone == "Australia/Lord_Howe" {
			assert.Contains(t, []time.Duration{time.Hour, 90 * time.Minute}, interval, "%s", hourly[i])
			continue
		}
		assert.Equal(t, time.Hour, interval, "%s", hourly[i])
	}
}

// clockChanges returns when the clocks of a zone change between start and end.
func clockChanges(t *testing.T, zone string, start, end time.Time) []time.Time {
	t.Helper()
	location, err := time.LoadLocation(zone)
	require.NoError(t, err)
	var changes []time.Time
	for _, change := start.In(location).ZoneBounds(); !change.IsZero() && change.Before(end); _, change = change.ZoneBounds() {
		changes = append(changes, change)
	}
	return changes
}

// walkSchedule returns the due times of a schedule after start and not after end, in the schedule's zone.
func walkSchedule(t *testing.T, cron, zone string, start, end time.Time) []time.Time {
	t.Helper()
	schedule, err := Parse(cron, zone)
	require.NoError(t, err)
	var due []time.Time
	for at := schedule.Next(start); !at.After(end); at = schedule.Next(at) {
		require.False(t, at.IsZero())
		due = append(due, at.In(schedule.location))
	}
	return due
}
