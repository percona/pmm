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

package assistant

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/percona/pmm/managed/utils/auth"
)

const (
	// Requests one user may have in flight on a pmm-managed replica.
	maxInFlight = 2
	// Requests one user may start per minute on a pmm-managed replica; an answer takes one per round of tool calls.
	maxPerMinute = 60
	// Retry-After of a request refused by maxInFlight.
	inFlightRetryAfter = 5 * time.Second
)

// limits bounds the relay requests per caller.
type limits struct {
	mu sync.Mutex
	// callers keeps an entry for every caller who ever sent a request, so it is bounded by the number of Grafana users and tokens.
	callers map[string]*usage
}

type usage struct {
	inFlight int
	// starts are the start times of the requests of the last minute, oldest first.
	starts []time.Time
}

func newLimits() *limits {
	return &limits{callers: map[string]*usage{}}
}

// limitKey returns the key of a caller in limits: the user, or the token of a service account, because these all have the ID 0.
func limitKey(userID int, h http.Header) string {
	if userID != 0 {
		return strconv.Itoa(userID)
	}
	sum := sha256.Sum256([]byte(auth.GetTokenFromHeaders(h)))
	return hex.EncodeToString(sum[:])
}

// acquire counts a request of a caller and returns the function that ends it, or the refusal of a request over a limit.
func (l *limits) acquire(key string, now time.Time) (func(), *failure) {
	l.mu.Lock()
	defer l.mu.Unlock()

	u := l.callers[key]
	if u == nil {
		u = &usage{}
		l.callers[key] = u
	}
	if u.inFlight >= maxInFlight {
		return nil, &failure{
			status:     http.StatusTooManyRequests,
			message:    fmt.Sprintf("You already have %d answers in progress. Wait for one of them to finish.", maxInFlight),
			retryAfter: inFlightRetryAfter,
		}
	}
	u.starts = slices.DeleteFunc(u.starts, func(t time.Time) bool { return now.Sub(t) >= time.Minute })
	if len(u.starts) >= maxPerMinute {
		return nil, &failure{
			status:     http.StatusTooManyRequests,
			message:    fmt.Sprintf("You reached the limit of %d requests per minute. Try again in a minute.", maxPerMinute),
			retryAfter: time.Minute - now.Sub(u.starts[0]),
		}
	}

	u.inFlight++
	u.starts = append(u.starts, now)
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()

		u.inFlight--
	}, nil
}
