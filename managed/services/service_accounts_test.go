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

package services

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/utils/logger"
)

// removerFunc adapts a function to ServiceAccountRemover.
type removerFunc func(ctx context.Context, nodeName string, force bool) (string, error)

func (f removerFunc) DeleteServiceAccount(ctx context.Context, nodeName string, force bool) (string, error) {
	return f(ctx, nodeName, force)
}

func TestRemoveNodeServiceAccount(t *testing.T) {
	t.Parallel()

	t.Run("the cleanup carries a deadline and outlives the request", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(logger.Set(t.Context(), t.Name()))
		cancel()

		called := false
		warning := RemoveNodeServiceAccount(ctx, removerFunc(func(ctx context.Context, nodeName string, force bool) (string, error) {
			called = true
			_, ok := ctx.Deadline()
			assert.True(t, ok, "the cleanup has to give up on an unresponsive Grafana")
			require.NoError(t, ctx.Err(), "the Node is gone, so a client which gave up must not leave the account behind")
			assert.Equal(t, "test-node", nodeName)
			assert.False(t, force)

			return "the account is kept", nil
		}), "test-node")

		assert.True(t, called)
		assert.Equal(t, "the account is kept", warning)
	})

	t.Run("a node without an account is not a failure", func(t *testing.T) {
		t.Parallel()

		warning := RemoveNodeServiceAccount(logger.Set(t.Context(), t.Name()), removerFunc(func(context.Context, string, bool) (string, error) {
			return "", fmt.Errorf("%w: pmm-agent-sa-test-node", ErrServiceAccountNotFound)
		}), "test-node")

		assert.Empty(t, warning)
	})

	t.Run("the failure of Grafana is reported", func(t *testing.T) {
		t.Parallel()

		warning := RemoveNodeServiceAccount(logger.Set(t.Context(), t.Name()), removerFunc(func(context.Context, string, bool) (string, error) {
			return "", errors.New("connection refused")
		}), "test-node")

		assert.Equal(t, "Node test-node was removed, but its Grafana service account was not deleted,"+
			" so the token of its pmm-agent is still live: connection refused", warning)
	})
}
