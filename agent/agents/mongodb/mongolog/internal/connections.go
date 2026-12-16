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

import "container/list"

// maxConnectionUsers caps the connections tracked for user attribution, well above typical concurrent connection counts.
const maxConnectionUsers = 100_000

// connectionUsers maps client addresses to authenticated users, evicting the least recently used entry when full.
type connectionUsers struct {
	limit int
	// order holds *connection values, most recently used first.
	order   *list.List
	entries map[string]*list.Element
}

type connection struct {
	remote string
	user   string
}

func newConnectionUsers(limit int) *connectionUsers {
	return &connectionUsers{
		limit:   limit,
		order:   list.New(),
		entries: make(map[string]*list.Element),
	}
}

// add stores the user of the connection from remote.
func (c *connectionUsers) add(remote, user string) {
	if e, ok := c.entries[remote]; ok {
		if conn, ok := e.Value.(*connection); ok {
			conn.user = user
		}
		c.order.MoveToFront(e)
		return
	}

	if c.order.Len() >= c.limit {
		if conn, ok := c.order.Remove(c.order.Back()).(*connection); ok {
			delete(c.entries, conn.remote)
		}
	}
	c.entries[remote] = c.order.PushFront(&connection{remote: remote, user: user})
}

// user returns the user of the connection from remote.
func (c *connectionUsers) user(remote string) (string, bool) {
	e, ok := c.entries[remote]
	if !ok {
		return "", false
	}
	c.order.MoveToFront(e)
	conn, ok := e.Value.(*connection)
	if !ok {
		return "", false
	}
	return conn.user, true
}

// remove forgets the connection from remote.
func (c *connectionUsers) remove(remote string) {
	e, ok := c.entries[remote]
	if !ok {
		return
	}
	c.order.Remove(e)
	delete(c.entries, remote)
}

// len returns the number of tracked connections.
func (c *connectionUsers) len() int {
	return len(c.entries)
}
