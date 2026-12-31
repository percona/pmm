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

package models

import (
	"container/list"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"sync"

	"golang.org/x/sync/singleflight"
)

const (
	// Bound heap usage (~2.5 MB worst case) while comfortably covering large PMM
	// deployments with thousands of exporters.
	defaultPasswordHashCacheCapacity = 16384
	saltLengthPrefixBytes            = 8
)

type passwordHashCacheEntry struct {
	key  [sha256.Size]byte
	hash string
}

// passwordHashCache memoizes deterministic bcrypt hashes keyed by a length-prefixed
// SHA-256 digest of (salt, password) so plaintext passwords are never retained in heap.
type passwordHashCache struct {
	mu       sync.Mutex
	capacity int
	items    map[[sha256.Size]byte]*list.Element
	order    *list.List
	group    singleflight.Group
}

func newPasswordHashCache(capacity int) *passwordHashCache {
	return &passwordHashCache{
		capacity: capacity,
		items:    make(map[[sha256.Size]byte]*list.Element),
		order:    list.New(),
	}
}

func passwordHashCacheKey(password, salt string) [sha256.Size]byte {
	hasher := sha256.New()
	var lenBuf [saltLengthPrefixBytes]byte
	binary.LittleEndian.PutUint64(lenBuf[:], uint64(len(salt)))
	_, _ = hasher.Write(lenBuf[:])
	_, _ = io.WriteString(hasher, salt)
	_, _ = io.WriteString(hasher, password)

	var key [sha256.Size]byte
	hasher.Sum(key[:0])
	return key
}

func (c *passwordHashCache) get(key [sha256.Size]byte) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	elem, ok := c.items[key]
	if !ok {
		return "", false
	}

	c.order.MoveToFront(elem)
	entry, ok := elem.Value.(*passwordHashCacheEntry)
	if !ok {
		return "", false
	}

	return entry.hash, true
}

func (c *passwordHashCache) set(key [sha256.Size]byte, hash string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if elem, ok := c.items[key]; ok {
		if entry, ok := elem.Value.(*passwordHashCacheEntry); ok {
			entry.hash = hash
		}
		c.order.MoveToFront(elem)
		return
	}

	elem := c.order.PushFront(&passwordHashCacheEntry{
		key:  key,
		hash: hash,
	})
	c.items[key] = elem

	for c.order.Len() > c.capacity {
		oldest := c.order.Back()
		if oldest == nil {
			break
		}
		c.order.Remove(oldest)
		if oldEntry, ok := oldest.Value.(*passwordHashCacheEntry); ok {
			delete(c.items, oldEntry.key)
		}
	}
}

func (c *passwordHashCache) getOrCompute(
	password, salt string,
	compute func(password, salt string) (string, error),
) (string, error) {
	if c.capacity <= 0 {
		return compute(password, salt)
	}

	key := passwordHashCacheKey(password, salt)
	if hash, ok := c.get(key); ok {
		return hash, nil
	}

	val, err, _ := c.group.Do(string(key[:]), func() (any, error) {
		if hash, ok := c.get(key); ok {
			return hash, nil
		}

		hash, computeErr := compute(password, salt)
		if computeErr != nil {
			return "", computeErr
		}

		c.set(key, hash)
		return hash, nil
	})
	if err != nil {
		return "", err
	}

	hash, ok := val.(string)
	if !ok {
		return "", errors.New("unexpected password hash cache value type")
	}

	return hash, nil
}
