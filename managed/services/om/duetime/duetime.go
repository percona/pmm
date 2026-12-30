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

// Package duetime computes when the rule of a backup policy is due.
package duetime

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

const (
	// The least time between two due times of one rule.
	minInterval = time.Hour
	// How far around a time a clock change can move what is due there.
	window = 26 * time.Hour
	// A time so far away that it is on the other side of a clock change.
	besideClockChange = 24 * time.Hour
	// The bit of every hour of the day, as a parsed schedule stores its hours.
	everyHour = 1<<24 - 1
)

var (
	errFields = errors.New("cron must have five fields: minute, hour, day of month, month and day of week")
	errOften  = errors.New("the schedule must not run more often than once an hour")
	errNever  = errors.New("the schedule never runs")
	errZone   = errors.New("time_zone must be an IANA time zone, such as Europe/Warsaw")
)

var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

// Schedule gives the due times of a rule: a cron expression read in a time zone.
type Schedule struct {
	// walls gives the wall times of the expression, written as UTC so that no clock change touches them.
	walls    *cron.SpecSchedule
	location *time.Location
}

// Parse reads a rule's cron expression and time zone, refusing a schedule that never runs or that runs
// more than once an hour.
func Parse(expression, zone string) (*Schedule, error) {
	location, err := loadTimeZone(zone)
	if err != nil {
		return nil, err
	}
	if strings.Contains(expression, "=") {
		return nil, errFields
	}
	parsed, err := cronParser.Parse(expression)
	if err != nil {
		return nil, errFields
	}
	walls, ok := parsed.(*cron.SpecSchedule)
	if !ok {
		return nil, fmt.Errorf("unexpected schedule type %T", parsed)
	}
	walls.Location = time.UTC

	// Every due hour has the same minutes, so the first two due times are the closest.
	first := walls.Next(time.Date(2023, time.December, 31, 23, 59, 59, 0, time.UTC))
	if first.IsZero() {
		return nil, errNever
	}
	if walls.Next(first).Sub(first) < minInterval {
		return nil, errOften
	}
	return &Schedule{walls: walls, location: location}, nil
}

// loadTimeZone returns an IANA time zone, refusing the names that stand for the server's own.
func loadTimeZone(zone string) (*time.Location, error) {
	if zone == "" || zone == "Local" || strings.HasPrefix(zone, "posix/") || strings.HasPrefix(zone, "right/") {
		return nil, errZone
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return nil, errZone
	}
	return location, nil
}

// Next returns the first due time after the given one, with a wall time that the clock skips due right after the gap and
// one that comes twice due once, except for an hourly rule.
func (s *Schedule) Next(after time.Time) time.Time {
	wall := wallClock(after.In(s.location))
	horizon := wall.Add(window)
	var due []time.Time
	for w := s.walls.Next(wall.Add(-window)); !w.IsZero(); w = s.walls.Next(w) {
		due = append(due, s.instants(w)...)
		if w.After(horizon) {
			break
		}
	}
	slices.SortFunc(due, time.Time.Compare)

	var previous time.Time
	for _, t := range due {
		if !previous.IsZero() && t.Sub(previous) < minInterval {
			continue
		}
		if t.After(after) {
			return t
		}
		previous = t
	}
	return time.Time{}
}

// instants returns when a wall time is due.
func (s *Schedule) instants(wall time.Time) []time.Time {
	before, after := s.offsetAt(wall.Add(-besideClockChange)), s.offsetAt(wall.Add(besideClockChange))
	first, second := wall.Add(-before), wall.Add(-after)
	firstValid, secondValid := s.shows(first, wall), s.shows(second, wall)
	switch {
	case firstValid && secondValid && !first.Equal(second) && s.walls.Hour&everyHour == everyHour:
		return []time.Time{first, second}
	case firstValid:
		return []time.Time{first}
	case secondValid:
		return []time.Time{second}
	default:
		gapEnd, _ := first.In(s.location).ZoneBounds()
		return []time.Time{gapEnd.UTC()}
	}
}

// offsetAt returns the zone's distance from UTC at a time.
func (s *Schedule) offsetAt(t time.Time) time.Duration {
	_, seconds := t.In(s.location).Zone()
	return time.Duration(seconds) * time.Second
}

// shows reports whether the zone's clocks show a wall time at t.
func (s *Schedule) shows(t, wall time.Time) bool {
	return wallClock(t.In(s.location)).Equal(wall)
}

// wallClock returns what the clock of t's zone shows, written as UTC.
func wallClock(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
}
