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

package checks

import (
	"fmt"
	"maps"
	"net"
	"slices"
	"strconv"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/percona/pmm/managed/pi/starlark"
	"github.com/percona/pmm/version"
)

var privateNetworks []*net.IPNet

// GetFuncsForVersion returns predefined functions for specified check version.
func GetFuncsForVersion(version uint32) (map[string]starlark.GoFunc, error) {
	switch version {
	case 1, 2: //nolint:mnd
		return map[string]starlark.GoFunc{
			"parse_version":      parseVersion,
			"format_version_num": formatVersionNum,
		}, nil
	default:
		return nil, fmt.Errorf("unsupported check version: %d", version)
	}
}

// parseVersion accepts a single string argument (version), and returns map[string]interface{}
// with keys: major, minor, patch (int64), num (MMmmpp, int64), and rest (string).
func parseVersion(args ...any) (any, error) {
	if l := len(args); l != 1 {
		return nil, fmt.Errorf("expected 1 argument, got %d", l)
	}

	s, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("expected string argument, got %[1]T (%[1]v)", args[0])
	}

	p, err := version.Parse(s)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"major":   int64(p.Major),
		"minor":   int64(p.Minor),
		"patch":   int64(p.Patch),
		"rest":    p.Rest,
		"num":     int64(p.Num),
		"numrest": int64(p.NumRest),
	}, nil
}

// formatVersionNum accepts a single int64 argument (version num MMmmpp or MMmmppRRR), and returns
// MM.mm.pp or MM.mm.pp-RRR as a string.
func formatVersionNum(args ...any) (any, error) {
	if l := len(args); l != 1 {
		return nil, fmt.Errorf("expected 1 argument, got %d", l)
	}

	num, ok := args[0].(int64)
	if !ok {
		return nil, fmt.Errorf("expected int64 argument, got %[1]T (%[1]v)", args[0])
	}
	// process numbers with a rest part included
	if num > 10000000 { //nolint:mnd
		p := &version.Parsed{
			Major:   int(num / 10000000),     //nolint:mnd
			Minor:   int(num / 100000 % 100), //nolint:mnd
			Patch:   int(num / 1000 % 100),   //nolint:mnd
			Rest:    "-" + strconv.FormatInt(num%1000, 10),
			NumRest: int(num % 1000), //nolint:mnd
		}

		return p.String(), nil
	}

	p := &version.Parsed{
		Major: int(num / 10000),     //nolint:mnd
		Minor: int(num / 100 % 100), //nolint:mnd
		Patch: int(num % 100),       //nolint:mnd
	}

	return p.String(), nil
}

// GetAdditionalContext returns additional functions to be used in check scripts.
func GetAdditionalContext() map[string]starlark.GoFunc {
	return additionalContext(time.Now)
}

// additionalContext returns the functions of GetAdditionalContext, with current_date and days_until reading the clock now.
// Tests pass a fixed clock, so they don't share any state.
func additionalContext(now func() time.Time) map[string]starlark.GoFunc {
	return map[string]starlark.GoFunc{
		"ip_is_private":      ipIsPrivate,
		"parse_version":      parseVersion,
		"format_version_num": formatVersionNum,
		"current_date":       currentDate(now),
		"days_until":         daysUntil(now),

		"flatten_diagnostic_data": flattenDiagnosticData,
	}
}

// diagnosticDataSections are the sections that MongoDB 8.0 sharded-cluster members group getDiagnosticData into,
// in merge order: a key that several sections report takes the value of the last one, the mongod's own shard section.
var diagnosticDataSections = []string{"router", "common", "shard"}

// flattenDiagnosticData accepts the data document of getDiagnosticData and returns it with the sections that
// MongoDB 8.0 sharded-cluster members report merged into the top level in a fixed order.
// Other versions report a flat document, which it returns unchanged.
func flattenDiagnosticData(args ...any) (any, error) {
	if l := len(args); l != 1 {
		return nil, fmt.Errorf("expected 1 argument, got %d", l)
	}

	data, ok := args[0].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("expected dict argument, got %[1]T (%[1]v)", args[0])
	}

	res := make(map[string]any, len(data))
	for k, v := range data {
		if _, isSection := v.(map[string]any); !isSection || !slices.Contains(diagnosticDataSections, k) {
			res[k] = v
		}
	}

	for _, name := range diagnosticDataSections {
		if section, ok := data[name].(map[string]any); ok {
			maps.Copy(res, section)
		}
	}

	return res, nil
}

const dateLayout = "2006-01-02"

// currentDate returns a function that takes no arguments and returns today's UTC date, by the clock now, as a YYYY-MM-DD string.
func currentDate(now func() time.Time) starlark.GoFunc {
	return func(args ...any) (any, error) {
		if l := len(args); l != 0 {
			return nil, fmt.Errorf("expected 0 arguments, got %d", l)
		}

		return now().UTC().Format(dateLayout), nil
	}
}

// daysUntil returns a function that returns the whole days from today (UTC), by the clock now,
// until a YYYY-MM-DD date as int64, negative for a past date.
func daysUntil(now func() time.Time) starlark.GoFunc {
	return func(args ...any) (any, error) {
		if l := len(args); l != 1 {
			return nil, fmt.Errorf("expected 1 argument, got %d", l)
		}

		s, ok := args[0].(string)
		if !ok {
			return nil, fmt.Errorf("expected string argument, got %[1]T (%[1]v)", args[0])
		}

		d, err := time.Parse(dateLayout, s)
		if err != nil {
			return nil, fmt.Errorf("failed to parse '%s': %w", s, err)
		}

		today := now().UTC().Truncate(24 * time.Hour) //nolint:mnd

		return int64(d.Sub(today) / (24 * time.Hour)), nil //nolint:mnd
	}
}

// ipIsPrivate accepts a single string argument (IP address or a network in CIDR notation) and
// returns true for a private address or a network that lies fully inside a private block, otherwise false.
// It returns nil in case of an invalid argument.
func ipIsPrivate(args ...any) (any, error) {
	log := logrus.WithField("component", "checks")

	if l := len(args); l != 1 {
		return nil, fmt.Errorf("expected 1 argument, got %d", l)
	}

	ip, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("expected string argument, got %[1]T (%[1]v)", args[0])
	}

	ipAddress := net.ParseIP(ip)
	if ipAddress == nil {
		// check if string was in CIDR notation
		_, ipNet, err := net.ParseCIDR(ip)
		if err != nil {
			log.Errorf("invalid ip/network address: '%s'", ip)
			return nil, nil //nolint:nilnil,nilerr
		}
		ones, bits := ipNet.Mask.Size()
		for _, network := range privateNetworks {
			privateOnes, privateBits := network.Mask.Size()
			if bits == privateBits && ones >= privateOnes && network.Contains(ipNet.IP) {
				return true, nil
			}
		}
		return false, nil
	}

	for _, network := range privateNetworks {
		if network.Contains(ipAddress) {
			return true, nil
		}
	}
	return false, nil
}

//nolint:gochecknoinits
func init() {
	// full list of reserved network addresses https://en.wikipedia.org/wiki/Reserved_IP_addresses
	privateAddressBlocks := []string{
		"10.0.0.0/8",
		"172.16.0.0/12",
		"192.168.0.0/16",
		"100.64.0.0/10",
		"192.0.0.0/24",
		"198.18.0.0/15",
		"169.254.0.0/16",
		"224.0.0.0/24",
		"127.0.0.0/8",

		"fc00::/7",
		"fe80::/10",
		"::1/128",
	}

	for _, b := range privateAddressBlocks {
		_, network, err := net.ParseCIDR(b)
		if err != nil {
			panic(err)
		}
		privateNetworks = append(privateNetworks, network)
	}
}
