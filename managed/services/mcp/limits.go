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
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/percona/pmm/managed/utils/auth"
)

const (
	// Live-inspection calls one caller may have in flight.
	maxLiveCallsPerCaller = 2
	// Live-inspection calls one pmm-managed replica may have in flight.
	maxLiveCallsPerReplica = 8
	// Live-inspection calls one service may have in flight on a replica.
	maxLiveCallsPerService = 1
	// How long a live-inspection call waits for its lookup's metric-call slot, and then for its service's and its caller's
	// slot, before it answers rate_limited.
	liveServiceWait = 10 * time.Second
	// Metric and QAN calls one caller may have in flight.
	maxMetricCallsPerCaller = 4
	// Metric and QAN calls one pmm-managed replica may have in flight.
	maxMetricCallsPerReplica = 8

	// Live-inspection calls per minute one caller may start: what bounds the calls of an agent in a loop.
	liveCallsPerMinute = 10
	// Live-inspection calls one caller may start at once: the plan and the tables of each query of a default
	// pmm_top_queries page. A database still runs one at a time (maxLiveCallsPerService), so a larger burst never adds to
	// what runs there at once, and calls on a slow one can still be refused after liveServiceWait.
	liveCallsBurst = 2 * defaultLimit
	// Metric calls per minute one caller may start, and how many it may start at once.
	metricCallsPerMinute = 60
	metricCallsBurst     = 10
)

// limitHit says which cap refused a call.
type limitHit int

const (
	limitNone limitHit = iota
	limitPerCaller
	limitPerReplica
)

// limiter bounds the calls in flight per key and in total.
type limiter struct {
	// kind names the calls in the answer to a refused one, such as "metric".
	kind      string
	mu        sync.Mutex
	perCaller int
	perTotal  int
	total     int
	byKey     map[string]int
	// released is closed, and replaced, whenever a slot is released.
	released chan struct{}
}

func newLimiter(kind string, perCaller, total int) *limiter {
	return &limiter{kind: kind, perCaller: perCaller, perTotal: total, byKey: map[string]int{}, released: make(chan struct{})}
}

// refusal is the rate_limited answer to a call that hit refused, or nil for limitNone.
func (l *limiter) refusal(hit limitHit) error {
	switch hit {
	case limitPerCaller:
		return newToolError(codeRateLimited,
			"at most %d %s calls can be in flight for these credentials; retry when one finishes", l.perCaller, l.kind)
	case limitPerReplica:
		return newToolError(codeRateLimited, "this replica already has %d %s calls in flight; retry when one finishes", l.perTotal, l.kind)
	case limitNone:
	}
	return nil
}

// acquire takes a slot for key. It returns a release function and limitNone, or nil
// and the cap that refused the call; the per-caller cap is checked first.
func (l *limiter) acquire(key string) (func(), limitHit) {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.acquireLocked(key)
}

// acquireWait is acquire, but while the per-caller cap refuses the call it waits for a release,
// for at most wait or until ctx is done; the per-replica cap still refuses at once.
func (l *limiter) acquireWait(ctx context.Context, key string, wait time.Duration) (func(), limitHit, error) {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		l.mu.Lock()
		release, hit := l.acquireLocked(key)
		released := l.released
		l.mu.Unlock()
		if hit != limitPerCaller {
			return release, hit, nil
		}

		select {
		case <-released:
		case <-timer.C:
			return nil, limitPerCaller, nil
		case <-ctx.Done():
			return nil, limitPerCaller, ctx.Err()
		}
	}
}

func (l *limiter) acquireLocked(key string) (func(), limitHit) {
	hit := l.hitLocked(key)
	if hit != limitNone {
		return nil, hit
	}
	l.takeLocked(key)

	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()

			l.freeLocked(key)
		})
	}, limitNone
}

// hitLocked returns the cap that refuses key a slot, the per-caller cap first, or limitNone.
func (l *limiter) hitLocked(key string) limitHit {
	switch {
	case l.byKey[key] >= l.perCaller:
		return limitPerCaller
	case l.total >= l.perTotal:
		return limitPerReplica
	default:
		return limitNone
	}
}

// takeLocked takes a slot that hitLocked allows; freeLocked frees it.
func (l *limiter) takeLocked(key string) {
	l.byKey[key]++
	l.total++
}

// freeLocked frees a slot of key, once per takeLocked, and wakes the calls that wait for one.
func (l *limiter) freeLocked(key string) {
	l.total--
	l.byKey[key]--
	if l.byKey[key] <= 0 {
		delete(l.byKey, key)
	}
	close(l.released)
	l.released = make(chan struct{})
}

// rateLimiter is a token bucket per key that drops a bucket once it has refilled to its burst,
// so the map holds only recent callers.
type rateLimiter struct {
	mu      sync.Mutex
	rate    float64
	burst   float64
	buckets map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newRateLimiter(perMinute, burst int) *rateLimiter {
	return &rateLimiter{
		rate:    float64(perMinute) / time.Minute.Seconds(),
		burst:   float64(burst),
		buckets: map[string]*bucket{},
	}
}

// take takes one token for key and returns true, or returns the wait until the next token and false.
func (r *rateLimiter) take(key string, now time.Time) (time.Duration, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for k, b := range r.buckets {
		if r.refilled(b, now) >= r.burst {
			delete(r.buckets, k)
		}
	}

	b, ok := r.buckets[key]
	if !ok {
		b = &bucket{tokens: r.burst, last: now}
		r.buckets[key] = b
	}
	b.tokens = r.refilled(b, now)
	// A call that read the time before a later one took the lock must not move last back, or the gap is refilled twice.
	if now.After(b.last) {
		b.last = now
	}

	if b.tokens < 1 {
		return time.Duration((1 - b.tokens) / r.rate * float64(time.Second)), false
	}
	b.tokens--
	return 0, true
}

func (r *rateLimiter) refilled(b *bucket, now time.Time) float64 {
	return min(r.burst, b.tokens+max(0, now.Sub(b.last).Seconds())*r.rate)
}

// takeToken takes one token from r for the caller, or answers rate_limited with retry_after.
func (s *Service) takeToken(r *rateLimiter, a callerAuth) error {
	wait, ok := r.take(a.key, s.now())
	if ok {
		return nil
	}
	te := newToolError(codeRateLimited, "too many calls for these credentials; retry in %d s", retryAfterSeconds(wait))
	te.retryAfter = wait
	return te
}

// callerKey identifies the caller by a hash of its credential: its token when it sent one, so that the same token sent
// as Bearer or Basic, with or without a cookie, counts as one caller, else its Basic-auth user or session cookie.
func callerKey(token, authorization, cookie string) string {
	if token != "" {
		return hashKey("token\x00" + token)
	}

	req := &http.Request{Header: http.Header{"Authorization": {authorization}, "Cookie": {cookie}}}
	user, _, isBasic := req.BasicAuth()
	c, cookieErr := req.Cookie(auth.SessionCookieName)

	if isBasic && cookieErr == nil {
		// Grafana falls back from Basic to the session, so neither value alone identifies the caller.
		return hashKey("basic+session\x00")
	}
	if isBasic {
		// Grafana logins are case-insensitive.
		return hashKey("user\x00" + strings.ToLower(user))
	}
	if cookieErr == nil {
		// Grafana unescapes the session cookie value before looking it up.
		v, err := url.QueryUnescape(c.Value)
		if err != nil {
			v = c.Value
		}
		return hashKey("session\x00" + v)
	}
	return hashKey("")
}

func hashKey(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// startLive starts a live-inspection call on a service: it takes the service's slot and a caller and a replica slot,
// waiting up to liveServiceWait for the first two, and then a token without waiting. When one refuses, it keeps none of
// them and answers rate_limited.
func (s *Service) startLive(ctx context.Context, a callerAuth, serviceID string) (func(), error) {
	release, err := s.waitForLiveSlots(ctx, a, serviceID)
	if err != nil {
		return nil, err
	}
	err = s.takeToken(s.liveRate, a)
	if err != nil {
		release()
		return nil, err
	}
	return release, nil
}

// waitForLiveSlots takes the live-inspection slots of a service and of the caller together. AI clients send calls on one
// and on several services at once, so it waits up to liveServiceWait while either is taken, holding neither: a call that
// waits keeps no other caller off the service. The per-replica cap refuses at once, and a deadline that passes meanwhile
// answers rate_limited too.
func (s *Service) waitForLiveSlots(ctx context.Context, a callerAuth, serviceID string) (func(), error) {
	timer := time.NewTimer(s.liveServiceWait)
	defer timer.Stop()
	for {
		release, busy, hit := s.tryLiveSlots(a.key, serviceID)
		if hit == limitNone {
			return release, nil
		}
		if hit == limitPerReplica {
			return nil, busy.limiter.refusal(hit)
		}

		onService := busy.limiter == s.liveByService
		select {
		case <-busy.released:
		case <-timer.C:
			if onService {
				return nil, newToolError(codeRateLimited,
					"a live-inspection call on this service is still in flight after %s; retry when it finishes", s.liveServiceWait)
			}
			return nil, busy.limiter.refusal(hit)
		case <-ctx.Done():
			switch {
			case !errors.Is(ctx.Err(), context.DeadlineExceeded):
				return nil, ctx.Err()
			case onService:
				return nil, newToolError(codeRateLimited,
					"a live-inspection call on this service is still in flight, and this call ran out of time waiting for it; retry when it finishes")
			default:
				return nil, busy.limiter.refusal(hit)
			}
		}
	}
}

// busyLimiter is the limiter that refused a call, and its released channel at that moment.
type busyLimiter struct {
	limiter  *limiter
	released chan struct{}
}

// tryLiveSlots takes the slots of the service and of the caller, or neither of them and returns the limiter that refused
// one, the service's first. The release frees both at once: a waiting call that saw only one of them free could count a
// full replica and be refused.
func (s *Service) tryLiveSlots(callerKey, serviceID string) (func(), busyLimiter, limitHit) {
	unlock := s.lockLive()
	defer unlock()

	hit := s.liveByService.hitLocked(serviceID)
	if hit != limitNone {
		return nil, busyLimiter{s.liveByService, s.liveByService.released}, hit
	}
	hit = s.live.hitLocked(callerKey)
	if hit != limitNone {
		return nil, busyLimiter{s.live, s.live.released}, hit
	}
	s.liveByService.takeLocked(serviceID)
	s.live.takeLocked(callerKey)

	var once sync.Once
	return func() {
		once.Do(func() {
			unlock := s.lockLive()
			defer unlock()

			s.live.freeLocked(callerKey)
			s.liveByService.freeLocked(serviceID)
		})
	}, busyLimiter{}, limitNone
}

// lockLive locks both live-inspection limiters, always in the same order, and returns the unlock.
func (s *Service) lockLive() func() {
	s.live.mu.Lock()
	s.liveByService.mu.Lock()
	return func() {
		s.liveByService.mu.Unlock()
		s.live.mu.Unlock()
	}
}

// startLiveLookup takes the metric-call slot of a live-inspection tool's lookup. AI clients send several of these calls at
// once, more than a caller's slots, so it waits up to liveServiceWait for one, where the metric tools are refused at once.
func (s *Service) startLiveLookup(ctx context.Context, a callerAuth) (func(), error) {
	release, hit, err := s.metrics.acquireWait(ctx, a.key, s.liveServiceWait)
	if err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return nil, err
	}
	if hit != limitNone {
		return nil, s.metrics.refusal(hit)
	}
	return release, nil
}

// startMetricCall takes a metric token and then a metric slot for the caller, or answers rate_limited.
func (s *Service) startMetricCall(a callerAuth) (func(), error) {
	err := s.takeToken(s.metricRate, a)
	if err != nil {
		return nil, err
	}
	return s.startMetrics(a)
}

// startMetrics takes a metric-call slot for the caller, or answers rate_limited.
func (s *Service) startMetrics(a callerAuth) (func(), error) {
	release, hit := s.metrics.acquire(a.key)
	if hit != limitNone {
		return nil, s.metrics.refusal(hit)
	}
	return release, nil
}
