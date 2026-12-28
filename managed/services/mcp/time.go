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
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// day is the unit of the "d" suffix in relative time expressions.
const day = 24 * time.Hour

// maxLookbackYears bounds how far back a time expression may reach, relative
// ("now-2d") or absolute (RFC3339). It is far beyond any PMM retention window,
// keeps the relative multiplication inside int64, and stops a caller from
// sending QAN a scan window measured in millennia.
const (
	maxLookbackYears = 10
	maxLookback      = maxLookbackYears * 365 * day
)

// maxLookahead bounds how far into the future an RFC3339 time may reach; a day
// covers any clock skew.
const maxLookahead = day

// relativeTime matches "now-1h", "now - 30m", "now-2d", "now-45s".
var relativeTime = regexp.MustCompile(`(?i)^now\s*-\s*(\d+)\s*([smhd])$`)

// parseTime resolves "now", a relative expression such as "now-1h", or an
// RFC3339 timestamp. PMM's QAN endpoints accept absolute timestamps only, so
// relative expressions are converted here.
func parseTime(expr string, now time.Time) (time.Time, error) {
	t := strings.TrimSpace(expr)
	if t == "" || strings.EqualFold(t, "now") {
		return now, nil
	}

	if m := relativeTime.FindStringSubmatch(t); m != nil {
		unit := map[string]time.Duration{"s": time.Second, "m": time.Minute, "h": time.Hour, "d": day}[strings.ToLower(m[2])]
		// Bound n before multiplying: n*unit wraps int64 nanoseconds for large n, and
		// a number too long for int64 is out of range too, not malformed.
		n, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil || n > int64(maxLookback/unit) {
			return time.Time{}, outOfRange(expr)
		}
		return now.Add(-time.Duration(n) * unit), nil
	}

	parsed, err := time.Parse(time.RFC3339, t)
	if err != nil {
		return time.Time{}, newToolError(codeInvalidInput,
			"invalid time '%s': use RFC3339 (2026-09-14T10:00:00Z) or a relative expression such as now-1h", echo(expr))
	}
	if parsed.Before(now.Add(-maxLookback)) || parsed.After(now.Add(maxLookahead)) {
		return time.Time{}, outOfRange(expr)
	}
	return parsed, nil
}

func outOfRange(expr string) *toolError {
	return newToolError(codeInvalidInput, "time '%s' is out of range; the maximum lookback is %d years, and times may be at most %dh ahead",
		echo(expr), maxLookbackYears, int(maxLookahead/time.Hour))
}

// parseWindow resolves a period_from / period_to pair to UTC times in whole seconds, as results show them:
// period_to defaults to now, and period_from to one hour before period_to.
func parseWindow(from, to string, now time.Time) (time.Time, time.Time, error) {
	end, err := parseTime(to, now)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	end = end.UTC().Truncate(time.Second)
	if from == "" {
		return end.Add(-hourWindow), end, nil
	}
	start, err := parseTime(from, now)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	start = start.UTC().Truncate(time.Second)
	if !end.After(start) && to == "" {
		return time.Time{}, time.Time{}, newToolError(codeInvalidInput, "period_from (%s) must be before now", echo(from))
	}
	if !end.After(start) {
		return time.Time{}, time.Time{}, newToolError(codeInvalidInput, "period_to (%s) must be after period_from (%s)", echo(to), echo(from))
	}
	return start, end, nil
}

// fmtNum renders a number without an exponent, in the fewest digits that read back as the same float64.
func fmtNum(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// fmtNum3 rounds to three decimals before rendering, like the QAN UI, and a number under 0.01 to three significant
// digits, so that the time of a fast query doesn't read as 0.
func fmtNum3(f float64) string {
	// Negative zero would render as "-0".
	if f == 0 {
		return "0"
	}
	if math.Abs(f) < 0.01 { //nolint:mnd
		rounded, err := strconv.ParseFloat(strconv.FormatFloat(f, 'g', 3, 64), 64)
		if err == nil {
			return fmtNum(rounded)
		}
	}
	return fmtNum(math.Round(f*1000) / 1000) //nolint:mnd
}

func fmtSeconds(f float64) string {
	return fmtNum3(f) + "s"
}
