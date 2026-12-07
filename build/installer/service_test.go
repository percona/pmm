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

package main

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestHostAddresses(t *testing.T) {
	t.Parallel()

	for _, a := range hostAddresses() {
		ip := net.ParseIP(a)
		if assert.NotNil(t, ip, a) {
			assert.NotNil(t, ip.To4(), a)
			assert.False(t, ip.IsLoopback(), a)
		}
	}
}
