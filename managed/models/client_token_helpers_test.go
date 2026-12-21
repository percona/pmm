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

package models_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/testdb"
)

func TestClientTokens(t *testing.T) {
	sqlDB := testdb.Open(t, models.SetupFixtures, nil)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })

	nodeA, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
		NodeName: "token-node-a", Address: "10.1.0.1",
	})
	require.NoError(t, err)
	nodeB, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
		NodeName: "token-node-b", Address: "10.1.0.2",
	})
	require.NoError(t, err)

	t.Run("a token resolves to its node and is stored only as a hash", func(t *testing.T) {
		row, token, err := models.CreateClientToken(db.Querier, nodeA.NodeID)
		require.NoError(t, err)
		require.Regexp(t, "^"+models.ClientTokenPrefix+"[0-9a-f]{64}$", token, "token must be identifiable without a round-trip")
		assert.NotContains(t, row.TokenHash, token)
		assert.Equal(t, models.HashClientToken(token), row.TokenHash)

		nodeID, err := models.FindNodeIDByClientToken(db.Querier, token)
		require.NoError(t, err)
		assert.Equal(t, nodeA.NodeID, nodeID)
	})

	t.Run("each node gets a distinct token", func(t *testing.T) {
		_, tokenA, err := models.CreateClientToken(db.Querier, nodeA.NodeID)
		require.NoError(t, err)
		_, tokenB, err := models.CreateClientToken(db.Querier, nodeB.NodeID)
		require.NoError(t, err)
		require.NotEqual(t, tokenA, tokenB)

		gotA, err := models.FindNodeIDByClientToken(db.Querier, tokenA)
		require.NoError(t, err)
		gotB, err := models.FindNodeIDByClientToken(db.Querier, tokenB)
		require.NoError(t, err)
		assert.Equal(t, nodeA.NodeID, gotA)
		assert.Equal(t, nodeB.NodeID, gotB)
	})

	t.Run("unknown and foreign credentials are refused", func(t *testing.T) {
		for _, token := range []string{
			models.ClientTokenPrefix + "not-a-real-token",
			"glsa_something_grafana",
			"",
		} {
			_, err := models.FindNodeIDByClientToken(db.Querier, token)
			require.ErrorIs(t, err, models.ErrInvalidClientToken, "token = %q", token)
		}
	})

	t.Run("a node registered before PMM issued tokens has none", func(t *testing.T) {
		node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
			NodeName: "token-node-legacy", Address: "10.1.0.4",
		})
		require.NoError(t, err)

		issued, err := models.NodeHasClientToken(db.Querier, node.NodeID)
		require.NoError(t, err)
		assert.False(t, issued)

		_, _, err = models.CreateClientToken(db.Querier, node.NodeID)
		require.NoError(t, err)

		issued, err = models.NodeHasClientToken(db.Querier, node.NodeID)
		require.NoError(t, err)
		assert.True(t, issued)
	})

	t.Run("removing the node revokes its tokens", func(t *testing.T) {
		node, err := models.CreateNode(db.Querier, models.GenericNodeType, &models.CreateNodeParams{
			NodeName: "token-node-gone", Address: "10.1.0.3",
		})
		require.NoError(t, err)
		_, token, err := models.CreateClientToken(db.Querier, node.NodeID)
		require.NoError(t, err)

		require.NoError(t, models.RemoveNode(db.Querier, node.NodeID, models.RemoveCascade))

		_, err = models.FindNodeIDByClientToken(db.Querier, token)
		require.ErrorIs(t, err, models.ErrInvalidClientToken)
	})
}
