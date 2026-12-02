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

package om

import (
	"encoding/json"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
)

func importOp(t *testing.T, params importParams) *models.OmOperation {
	t.Helper()
	raw, err := json.Marshal(params)
	require.NoError(t, err)
	return &models.OmOperation{ID: "op-1", Kind: importKind, Params: raw, ParamsRevision: 1}
}

func TestImportRequiresVerify(t *testing.T) {
	member := []importMember{{MemberID: "m-1", Host: "mongo-1:27017"}}
	assert.True(t, importRequiresVerify(importOp(t, importParams{Route: importRouteShowCommand, Members: member})),
		"a sealed show-command import is gated on verification")
	assert.False(t, importRequiresVerify(importOp(t, importParams{Route: importRouteAdminCreds, Members: member})),
		"the admin-credential route creates the user itself and needs no gate")
	assert.False(t, importRequiresVerify(importOp(t, importParams{Route: importRouteShowCommand})),
		"an import whose members are not sealed yet is not gated")
}

func TestAutomationDSN(t *testing.T) {
	address := "127.0.0.1"
	port := uint16(27017)
	dsn := automationDSN(&models.Service{Address: &address, Port: &port}, "p@ss/w+rd=")

	parsed, err := url.Parse(dsn)
	require.NoError(t, err)
	assert.Equal(t, "mongodb", parsed.Scheme)
	assert.Equal(t, "127.0.0.1:27017", parsed.Host)
	assert.Equal(t, automationUsername, parsed.User.Username())
	password, _ := parsed.User.Password()
	assert.Equal(t, "p@ss/w+rd=", password, "the password survives URL encoding round-trip")
	assert.Equal(t, "admin", parsed.Query().Get("authSource"))
	assert.Equal(t, "true", parsed.Query().Get("directConnection"))
}

func TestAutomationDSNDefaults(t *testing.T) {
	dsn := automationDSN(&models.Service{}, "secret")
	parsed, err := url.Parse(dsn)
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:27017", parsed.Host, "a service with no bind address and port falls back to the local default")
}
