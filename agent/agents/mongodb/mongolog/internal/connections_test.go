// Copyright (C) 2023 Percona LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//  http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package mongolog

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func assertUser(t *testing.T, c *connectionUsers, remote, expected string) {
	t.Helper()
	user, ok := c.user(remote)
	assert.True(t, ok, remote)
	assert.Equal(t, expected, user, remote)
}

func assertNoUser(t *testing.T, c *connectionUsers, remote string) {
	t.Helper()
	_, ok := c.user(remote)
	assert.False(t, ok, remote)
}

func TestConnectionUsers(t *testing.T) {
	t.Parallel()

	t.Run("EvictsLeastRecentlyUsed", func(t *testing.T) {
		t.Parallel()
		c := newConnectionUsers(2)
		c.add("10.0.0.1:1", "alice")
		c.add("10.0.0.1:2", "bob")
		c.add("10.0.0.1:3", "carol")

		assert.Equal(t, 2, c.len())
		assertNoUser(t, c, "10.0.0.1:1")
		assertUser(t, c, "10.0.0.1:2", "bob")
		assertUser(t, c, "10.0.0.1:3", "carol")
	})

	t.Run("LookupKeepsEntry", func(t *testing.T) {
		t.Parallel()
		c := newConnectionUsers(2)
		c.add("10.0.0.1:1", "alice")
		c.add("10.0.0.1:2", "bob")
		assertUser(t, c, "10.0.0.1:1", "alice")
		c.add("10.0.0.1:3", "carol")

		assert.Equal(t, 2, c.len())
		assertUser(t, c, "10.0.0.1:1", "alice")
		assertNoUser(t, c, "10.0.0.1:2")
		assertUser(t, c, "10.0.0.1:3", "carol")
	})

	t.Run("AddReplacesUserAndKeepsEntry", func(t *testing.T) {
		t.Parallel()
		c := newConnectionUsers(2)
		c.add("10.0.0.1:1", "alice")
		c.add("10.0.0.1:2", "bob")
		c.add("10.0.0.1:1", "carol")
		c.add("10.0.0.1:3", "dave")

		assert.Equal(t, 2, c.len())
		assertUser(t, c, "10.0.0.1:1", "carol")
		assertNoUser(t, c, "10.0.0.1:2")
		assertUser(t, c, "10.0.0.1:3", "dave")
	})

	t.Run("Remove", func(t *testing.T) {
		t.Parallel()
		c := newConnectionUsers(2)
		c.add("10.0.0.1:1", "alice")
		c.add("10.0.0.1:2", "bob")
		c.remove("10.0.0.1:1")
		c.remove("10.0.0.1:9")

		assert.Equal(t, 1, c.len())
		assertNoUser(t, c, "10.0.0.1:1")
		assertUser(t, c, "10.0.0.1:2", "bob")
	})
}
