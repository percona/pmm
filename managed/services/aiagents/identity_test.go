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

package aiagents

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
)

const (
	testIssuer   = "https://agent-platform.example"
	testAudience = "https://pmm.example" + wagTokenPath
	testGateway  = "http://litellm:4000"
	testSub      = "shop/support-bot"
)

type fakeAudit struct {
	actor, agent, action, result string
	detail                       any
}

type fakeIdentityStore struct {
	mu         sync.Mutex
	platformsL []*models.AIAgentPlatform
	jtis       map[string]time.Time
	identities map[int64]*models.AIAgentIdentity
	agents     map[string]bool
	audits     []fakeAudit
}

func newFakeIdentityStore() *fakeIdentityStore {
	return &fakeIdentityStore{
		jtis:       make(map[string]time.Time),
		identities: make(map[int64]*models.AIAgentIdentity),
		agents:     map[string]bool{"support-bot": true},
	}
}

func (f *fakeIdentityStore) platforms() ([]*models.AIAgentPlatform, error) { return f.platformsL, nil }

func (f *fakeIdentityStore) purgeJTIs(before time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, exp := range f.jtis {
		if exp.Before(before) {
			delete(f.jtis, k)
		}
	}
	return nil
}

func (f *fakeIdentityStore) useJTI(iss, jti string, exp time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.jtis[iss+" "+jti]; ok {
		return false, nil
	}
	f.jtis[iss+" "+jti] = exp
	return true, nil
}

func (f *fakeIdentityStore) seeIdentity(iss, sub, nickname string, ts time.Time) (*models.AIAgentIdentity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, i := range f.identities {
		if i.Iss == iss && i.Sub == sub {
			i.LastSeen, i.Nickname = ts, nickname
			i.Seen++
			c := *i
			return &c, nil
		}
	}
	i := &models.AIAgentIdentity{
		ID: int64(len(f.identities) + 1), Iss: iss, Sub: sub, Nickname: nickname,
		Status: models.AIIdentityDiscovered, FirstSeen: ts, LastSeen: ts, Seen: 1,
	}
	f.identities[i.ID] = i
	c := *i
	return &c, nil
}

func (f *fakeIdentityStore) setIdentityStatus(id int64, status, agent string) (*models.AIAgentIdentity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.identities[id]
	if i == nil {
		return nil, nil //nolint:nilnil
	}
	i.Status = status
	if agent != "" {
		i.Agent = agent
	}
	c := *i
	return &c, nil
}

func (f *fakeIdentityStore) agentExists(name string) (bool, error) { return f.agents[name], nil }

func (f *fakeIdentityStore) audit(actor, agent, action, _, result string, detail any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.audits = append(f.audits, fakeAudit{actor: actor, agent: agent, action: action, result: result, detail: detail})
}

func (f *fakeIdentityStore) adoptTestIdentity(t *testing.T) {
	t.Helper()
	i, err := f.seeIdentity(testIssuer, testSub, "", time.Now())
	require.NoError(t, err)
	_, err = adoptIdentity(f, f.audit, "admin", i.ID, "support-bot")
	require.NoError(t, err)
}

type testKey struct {
	kid string
	key *ecdsa.PrivateKey
}

func newTestKey(t *testing.T, kid string) testKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	return testKey{kid: kid, key: k}
}

func (k testKey) jwk(t *testing.T) map[string]string {
	t.Helper()
	b, err := k.key.PublicKey.Bytes()
	require.NoError(t, err)
	return map[string]string{
		"kty": "EC", "crv": "P-256", "kid": k.kid, "use": "sig", "alg": "ES256",
		"x": base64.RawURLEncoding.EncodeToString(b[1:33]),
		"y": base64.RawURLEncoding.EncodeToString(b[33:65]),
	}
}

// jwksServer serves the keys it currently holds and counts fetches.
type jwksServer struct {
	*httptest.Server

	mu      sync.Mutex
	keys    []map[string]string
	fetches atomic.Int32
}

func newJWKSServer(t *testing.T, keys ...testKey) *jwksServer {
	t.Helper()
	s := &jwksServer{}
	s.setKeys(t, keys...)
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.fetches.Add(1)
		s.mu.Lock()
		defer s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": s.keys})
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *jwksServer) setKeys(t *testing.T, keys ...testKey) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys = nil
	for _, k := range keys {
		s.keys = append(s.keys, k.jwk(t))
	}
}

var jtiSeq atomic.Int64

func grantClaims(now time.Time) jwt.MapClaims {
	return jwt.MapClaims{
		"iss":      testIssuer,
		"sub":      testSub,
		"aud":      testAudience,
		"iat":      now.Unix(),
		"exp":      now.Add(5 * time.Minute).Unix(),
		"jti":      fmt.Sprintf("jti-%d", jtiSeq.Add(1)),
		"nickname": "support-bot",
		"workload": "shop",
	}
}

// signer signs a grant with the key's kid, overriding header fields, or deleting them when nil.
type signer func(k testKey, claims jwt.MapClaims, header map[string]any) string

func signGrant(t *testing.T, k testKey, claims jwt.MapClaims, header map[string]any) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodES256, claims)
	tok.Header["typ"] = wagTyp
	tok.Header["kid"] = k.kid
	for h, v := range header {
		if v == nil {
			delete(tok.Header, h)
		} else {
			tok.Header[h] = v
		}
	}
	s, err := tok.SignedString(k.key)
	require.NoError(t, err)
	return s
}

func newTestAuthz(st *fakeIdentityStore, jwks *jwksServer, now time.Time) *authzServer {
	st.platformsL = append(st.platformsL, &models.AIAgentPlatform{
		Issuer: testIssuer, Name: "Test platform", JWKSURI: jwks.URL, RequiredClaims: map[string]any{},
	})
	return &authzServer{
		store:      st,
		audiences:  []string{testAudience, "https://pmm-server:8443" + wagTokenPath},
		resources:  []string{testGateway, "https://pmm.example/llm"},
		gatewayURL: testGateway,
		ttl:        defaultWAGTokenTTL,
		ensureKey: func(_ context.Context, agent string) (string, error) {
			return "sk-" + agent, nil
		},
		audit: st.audit,
		now:   func() time.Time { return now },
		jwks:  newJWKSCache(jwks.Client()),
		l:     logrus.WithField("test", "identity"),
	}
}

func form(assertion string) url.Values {
	return url.Values{"grant_type": {wagGrantType}, "assertion": {assertion}, "resource": {testGateway + "/"}}
}

func TestIdentityToken(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	key := newTestKey(t, "k1")
	other := newTestKey(t, "k2")
	stranger := newTestKey(t, "k3")

	for _, tc := range []struct {
		name string
		// form builds the request; nil sends a valid grant.
		form    func(sign signer) url.Values
		setup   func(a *authzServer, st *fakeIdentityStore)
		code    string
		desc    string
		fetches int32
	}{
		{
			name: "valid grant",
		},
		{
			name: "unsupported grant type",
			form: func(sign signer) url.Values {
				f := form(sign(key, grantClaims(now), nil))
				f.Set("grant_type", "client_credentials")
				return f
			},
			code: "unsupported_grant_type",
			desc: "use grant_type=" + wagGrantType,
		},
		{
			name: "missing assertion",
			form: func(signer) url.Values { return form("") },
			code: "invalid_request",
			desc: "the assertion is missing",
		},
		{
			name: "not a JWT",
			form: func(signer) url.Values { return form("not-a-jwt") },
			code: "invalid_grant",
			desc: "the assertion is not a JWT: ",
		},
		{
			name: "wrong typ",
			form: func(sign signer) url.Values { return form(sign(key, grantClaims(now), map[string]any{"typ": "JWT"})) },
			code: "invalid_grant",
			desc: "the assertion's typ must be oauth-wag+jwt",
		},
		{
			name: "missing typ",
			form: func(sign signer) url.Values { return form(sign(key, grantClaims(now), map[string]any{"typ": nil})) },
			code: "invalid_grant",
			desc: "the assertion's typ must be oauth-wag+jwt",
		},
		{
			name: "wrong alg",
			form: func(signer) url.Values {
				tok := jwt.NewWithClaims(jwt.SigningMethodHS256, grantClaims(now))
				tok.Header["typ"], tok.Header["kid"] = wagTyp, key.kid
				s, _ := tok.SignedString([]byte("public key bytes as an HMAC secret"))
				return form(s)
			},
			code: "invalid_grant",
			desc: "the assertion does not verify: token signature is invalid: signing method HS256 is invalid",
		},
		{
			name: "unknown issuer",
			form: func(sign signer) url.Values {
				c := grantClaims(now)
				c["iss"] = "https://evil.example"
				return form(sign(key, c, nil))
			},
			code: "invalid_grant",
			desc: "https://evil.example is not an agent platform this PMM trusts; a PMM admin must register it",
		},
		{
			name: "missing issuer",
			form: func(sign signer) url.Values {
				c := grantClaims(now)
				delete(c, "iss")
				return form(sign(key, c, nil))
			},
			code: "invalid_grant",
			desc: "the issuer is not an agent platform this PMM trusts; a PMM admin must register it",
		},
		{
			name: "required claim differs",
			setup: func(_ *authzServer, st *fakeIdentityStore) {
				st.platformsL[0].RequiredClaims = map[string]any{"workload": "billing"}
			},
			code: "invalid_grant",
			desc: testIssuer + " is not an agent platform this PMM trusts",
		},
		{
			name:    "unknown kid",
			form:    func(sign signer) url.Values { return form(sign(stranger, grantClaims(now), nil)) },
			code:    "invalid_grant",
			desc:    "no key of the platform matches the assertion",
			fetches: 2,
		},
		{
			name: "bad signature",
			form: func(sign signer) url.Values {
				return form(sign(testKey{kid: key.kid, key: stranger.key}, grantClaims(now), nil))
			},
			code: "invalid_grant",
			desc: "the assertion does not verify: token signature is invalid",
		},
		{
			name: "expired",
			form: func(sign signer) url.Values {
				c := grantClaims(now)
				c["iat"], c["exp"] = now.Add(-5*time.Minute).Unix(), now.Add(-31*time.Second).Unix()
				return form(sign(key, c, nil))
			},
			code: "invalid_grant",
			desc: "the assertion does not verify: token has invalid claims: token is expired",
		},
		{
			name: "expired within leeway",
			form: func(sign signer) url.Values {
				c := grantClaims(now)
				c["iat"], c["exp"] = now.Add(-5*time.Minute).Unix(), now.Add(-20*time.Second).Unix()
				return form(sign(key, c, nil))
			},
		},
		{
			name: "issued in the future",
			form: func(sign signer) url.Values {
				c := grantClaims(now)
				c["iat"], c["exp"] = now.Add(time.Minute).Unix(), now.Add(5*time.Minute).Unix()
				return form(sign(key, c, nil))
			},
			code: "invalid_grant",
			desc: "the assertion does not verify: token has invalid claims: token used before issued",
		},
		{
			name: "not yet valid",
			form: func(sign signer) url.Values {
				c := grantClaims(now)
				c["nbf"] = now.Add(time.Minute).Unix()
				return form(sign(key, c, nil))
			},
			code: "invalid_grant",
			desc: "the assertion does not verify: token has invalid claims: token is not valid yet",
		},
		{
			name: "no exp",
			form: func(sign signer) url.Values {
				c := grantClaims(now)
				delete(c, "exp")
				return form(sign(key, c, nil))
			},
			code: "invalid_grant",
			desc: "the assertion does not verify: token has invalid claims: token is missing required claim: exp claim is required",
		},
		{
			name: "no jti",
			form: func(sign signer) url.Values {
				c := grantClaims(now)
				delete(c, "jti")
				return form(sign(key, c, nil))
			},
			code: "invalid_grant",
			desc: "the assertion does not verify: token is missing the jti claim",
		},
		{
			name: "lives too long",
			form: func(sign signer) url.Values {
				c := grantClaims(now)
				c["exp"] = now.Add(601 * time.Second).Unix()
				return form(sign(key, c, nil))
			},
			code: "invalid_grant",
			desc: "the assertion lives longer than 600 s",
		},
		{
			name: "wrong audience",
			form: func(sign signer) url.Values {
				c := grantClaims(now)
				c["aud"] = "https://other.example/token"
				return form(sign(key, c, nil))
			},
			code: "invalid_grant",
			desc: "the assertion does not verify: token has invalid claims: token has invalid audience",
		},
		{
			name: "audience list with one accepted",
			form: func(sign signer) url.Values {
				c := grantClaims(now)
				c["aud"] = []string{"https://other.example/token", "https://pmm-server:8443" + wagTokenPath}
				return form(sign(key, c, nil))
			},
		},
		{
			name: "wrong resource",
			form: func(sign signer) url.Values {
				f := form(sign(key, grantClaims(now), nil))
				f.Set("resource", "http://elsewhere:4000")
				return f
			},
			code: "invalid_target",
			desc: "http://elsewhere:4000 is not a resource this PMM grants access to",
		},
		{
			name: "no resource",
			form: func(sign signer) url.Values {
				f := form(sign(key, grantClaims(now), nil))
				f.Del("resource")
				return f
			},
		},
		{
			name:  "adopted agent deleted",
			setup: func(_ *authzServer, st *fakeIdentityStore) { st.agents = map[string]bool{} },
			code:  "invalid_grant",
			desc:  testSub + " is adopted as support-bot, which no longer exists",
		},
		{
			name: "gateway down",
			setup: func(a *authzServer, _ *fakeIdentityStore) {
				a.ensureKey = func(context.Context, string) (string, error) {
					return "", &GatewayError{Msg: "LiteLLM unreachable", Unreachable: true}
				}
			},
			code: "temporarily_unavailable",
			desc: "LiteLLM unreachable",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			jwks := newJWKSServer(t, key, other)
			st := newFakeIdentityStore()
			a := newTestAuthz(st, jwks, now)
			st.adoptTestIdentity(t)
			if tc.setup != nil {
				tc.setup(a, st)
			}
			sign := func(k testKey, claims jwt.MapClaims, header map[string]any) string {
				return signGrant(t, k, claims, header)
			}
			f := form(sign(key, grantClaims(now), nil))
			if tc.form != nil {
				f = tc.form(sign)
			}

			res, gerr := a.token(context.Background(), f)
			if tc.code == "" {
				require.Nil(t, gerr)
				assert.Equal(t, &TokenResponse{
					AccessToken: "sk-support-bot", TokenType: "Bearer", ExpiresIn: 900, Agent: "support-bot", GatewayURL: testGateway,
				}, res)
				return
			}
			require.NotNil(t, gerr)
			assert.Nil(t, res)
			assert.Equal(t, tc.code, gerr.Code)
			assert.Contains(t, gerr.Description, tc.desc)
			if tc.fetches != 0 {
				assert.Equal(t, tc.fetches, jwks.fetches.Load())
			}
		})
	}
}

func TestIdentityTokenStatus(t *testing.T) {
	assert.Equal(t, http.StatusBadRequest, grantError("invalid_grant", "x").HTTPStatus())
	assert.Equal(t, http.StatusServiceUnavailable, grantError("temporarily_unavailable", "x").HTTPStatus())
	assert.Equal(t, http.StatusInternalServerError, grantError("server_error", "x").HTTPStatus())
}

func TestIdentityReplay(t *testing.T) {
	now := time.Now()
	key := newTestKey(t, "k1")
	st := newFakeIdentityStore()
	a := newTestAuthz(st, newJWKSServer(t, key), now)
	st.adoptTestIdentity(t)

	grant := signGrant(t, key, grantClaims(now), nil)
	_, gerr := a.token(context.Background(), form(grant))
	require.Nil(t, gerr)
	_, gerr = a.token(context.Background(), form(grant))
	require.NotNil(t, gerr)
	assert.Equal(t, &GrantError{Code: "invalid_grant", Description: "this assertion was already used"}, gerr)
}

func TestIdentityDiscoveredThenAdopted(t *testing.T) {
	now := time.Now()
	key := newTestKey(t, "k1")
	st := newFakeIdentityStore()
	a := newTestAuthz(st, newJWKSServer(t, key), now)

	for range 2 {
		_, gerr := a.token(context.Background(), form(signGrant(t, key, grantClaims(now), nil)))
		require.NotNil(t, gerr)
		assert.Equal(t, &GrantError{
			Code:        "invalid_grant",
			Description: testSub + " is not adopted yet: a PMM admin must adopt it in AI > Agents",
		}, gerr)
	}
	require.Len(t, st.audits, 1, "only the first sighting is audited")
	assert.Equal(t, fakeAudit{
		actor: "identity", agent: "support-bot", action: "identity.discovered", result: "pending",
		detail: map[string]string{"iss": testIssuer, "sub": testSub},
	}, st.audits[0])
	require.Len(t, st.identities, 1)
	assert.Equal(t, int64(2), st.identities[1].Seen)

	_, err := adoptIdentity(st, st.audit, "admin", 1, "no-such-agent")
	require.ErrorIs(t, err, ErrIdentityAgentNotFound)
	_, err = adoptIdentity(st, st.audit, "admin", 42, "support-bot")
	require.ErrorIs(t, err, ErrIdentityNotFound)

	ident, err := adoptIdentity(st, st.audit, "admin", 1, "support-bot")
	require.NoError(t, err)
	assert.Equal(t, models.AIIdentityAdopted, ident.Status)
	require.NotNil(t, ident.Agent)
	assert.Equal(t, "support-bot", *ident.Agent)
	assert.Equal(t, "identity.adopt", st.audits[1].action)
	assert.Equal(t, "admin", st.audits[1].actor)

	res, gerr := a.token(context.Background(), form(signGrant(t, key, grantClaims(now), nil)))
	require.Nil(t, gerr)
	assert.Equal(t, "sk-support-bot", res.AccessToken)
}

func TestIdentityRejected(t *testing.T) {
	now := time.Now()
	key := newTestKey(t, "k1")
	st := newFakeIdentityStore()
	a := newTestAuthz(st, newJWKSServer(t, key), now)
	st.adoptTestIdentity(t)

	ident, err := rejectIdentity(st, st.audit, "admin", 1)
	require.NoError(t, err)
	assert.Equal(t, models.AIIdentityRejected, ident.Status)
	last := st.audits[len(st.audits)-1]
	assert.Equal(t, "identity.reject", last.action)
	assert.Equal(t, testSub, last.agent)

	_, gerr := a.token(context.Background(), form(signGrant(t, key, grantClaims(now), nil)))
	require.NotNil(t, gerr)
	assert.Equal(t, &GrantError{Code: "invalid_grant", Description: testSub + " was rejected by a PMM admin"}, gerr)

	_, err = rejectIdentity(st, st.audit, "admin", 42)
	require.ErrorIs(t, err, ErrIdentityNotFound)
}

func TestIdentityKeyRotation(t *testing.T) {
	now := time.Now()
	oldKey, newKey := newTestKey(t, "old"), newTestKey(t, "new")
	jwks := newJWKSServer(t, oldKey)
	st := newFakeIdentityStore()
	a := newTestAuthz(st, jwks, now)
	st.adoptTestIdentity(t)

	_, gerr := a.token(context.Background(), form(signGrant(t, oldKey, grantClaims(now), nil)))
	require.Nil(t, gerr)
	_, gerr = a.token(context.Background(), form(signGrant(t, oldKey, grantClaims(now), nil)))
	require.Nil(t, gerr)
	assert.Equal(t, int32(1), jwks.fetches.Load(), "keys are cached")

	jwks.setKeys(t, newKey)
	_, gerr = a.token(context.Background(), form(signGrant(t, newKey, grantClaims(now), nil)))
	require.Nil(t, gerr)
	assert.Equal(t, int32(2), jwks.fetches.Load(), "an unknown kid refetches the keys")
}

func TestIdentityJWKSUnreachable(t *testing.T) {
	now := time.Now()
	key := newTestKey(t, "k1")
	jwks := newJWKSServer(t, key)
	st := newFakeIdentityStore()
	a := newTestAuthz(st, jwks, now)
	jwks.Close()

	_, gerr := a.token(context.Background(), form(signGrant(t, key, grantClaims(now), nil)))
	require.NotNil(t, gerr)
	assert.Equal(t, "invalid_grant", gerr.Code)
	assert.Contains(t, gerr.Description, "cannot read the platform's keys: ")
}

func TestIdentityPlatformsEnv(t *testing.T) {
	ps, err := parsePlatforms("")
	require.NoError(t, err)
	assert.Empty(t, ps)

	ps, err = parsePlatforms(`[{"issuer": "https://a", "jwks_uri": "https://a/jwks"},
		{"issuer": "https://b", "name": "B", "jwks_uri": "https://b/jwks", "required_claims": {"tenant": "t1"}}]`)
	require.NoError(t, err)
	assert.Equal(t, []*models.AIAgentPlatform{
		{Issuer: "https://a", Name: "https://a", JWKSURI: "https://a/jwks"},
		{Issuer: "https://b", Name: "B", JWKSURI: "https://b/jwks", RequiredClaims: map[string]any{"tenant": "t1"}},
	}, ps)

	_, err = parsePlatforms(`[{"issuer": "https://a"}]`)
	require.Error(t, err)
	_, err = parsePlatforms(`{`)
	require.Error(t, err)
}

func TestIdentityJSON(t *testing.T) {
	ts := time.Unix(1700000000, 500000000)
	b, err := json.Marshal(toWorkloadIdentity(&models.AIAgentIdentity{
		ID: 3, Iss: testIssuer, Sub: testSub, Status: models.AIIdentityDiscovered, FirstSeen: ts, LastSeen: ts, Seen: 1,
	}))
	require.NoError(t, err)
	assert.JSONEq(t, `{"id": 3, "iss": "`+testIssuer+`", "sub": "`+testSub+`", "nickname": null, "agent": null,
		"status": "discovered", "first_seen": 1700000000.5, "last_seen": 1700000000.5, "seen": 1}`, string(b))

	b, err = json.Marshal(grantError("invalid_grant", "nope"))
	require.NoError(t, err)
	assert.JSONEq(t, `{"error": "invalid_grant", "error_description": "nope"}`, string(b))
}
