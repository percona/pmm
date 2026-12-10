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
	"cmp"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/sirupsen/logrus"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// PMM is the authorization server of the Workload Authorization Grant (draft-carleton-workload-authz-grant-02).
const (
	wagGrantType       = "urn:ietf:params:oauth:grant-type:jwt-bearer"
	wagTyp             = "oauth-wag+jwt"
	wagMaxLifetime     = 600 * time.Second
	wagLeeway          = 30 * time.Second
	wagJTIGrace        = 60 * time.Second
	wagTokenPath       = "/v1/ai-agents/oauth/token" //nolint:gosec
	defaultWAGTokenTTL = 900
	jwksTTL            = 5 * time.Minute
	jwksMaxSize        = 1 << 20
	jwksFetchTimeout   = 5 * time.Second
	p256CoordSize      = 32

	envWAGAudiences = "PMM_AI_AGENTS_WAG_AUDIENCES"
	envWAGResources = "PMM_AI_AGENTS_WAG_RESOURCES"
	envWAGTokenTTL  = "PMM_AI_AGENTS_WAG_TOKEN_TTL" //nolint:gosec
	envPlatforms    = "PMM_AI_AGENTS_PLATFORMS"
)

var (
	// ErrIdentityNotFound is returned for an identity ID PMM does not know.
	ErrIdentityNotFound = errors.New("unknown identity")
	// ErrIdentityAgentNotFound is returned when an identity is adopted as an agent PMM does not govern.
	ErrIdentityAgentNotFound = errors.New("unknown agent")
)

// GrantError is an OAuth error response of the token endpoint.
type GrantError struct {
	Code        string `json:"error"`
	Description string `json:"error_description"`
}

func (e *GrantError) Error() string { return e.Code + ": " + e.Description }

// HTTPStatus is the status the token endpoint answers the error with.
func (e *GrantError) HTTPStatus() int {
	switch e.Code {
	case "temporarily_unavailable":
		return http.StatusServiceUnavailable
	case "server_error":
		return http.StatusInternalServerError
	default:
		return http.StatusBadRequest
	}
}

func grantError(code, format string, args ...any) *GrantError {
	return &GrantError{Code: code, Description: fmt.Sprintf(format, args...)}
}

// TokenResponse is the token endpoint's answer to a valid grant.
type TokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
	Agent       string `json:"agent"`
	// GatewayURL is not in the draft: PMM may govern the customer's gateway instead of its own.
	GatewayURL string `json:"gateway_url"`
}

// WorkloadIdentity is a workload identity as the API shows it; times are Unix seconds.
type WorkloadIdentity struct {
	ID        int64   `json:"id"`
	Iss       string  `json:"iss"`
	Sub       string  `json:"sub"`
	Nickname  *string `json:"nickname"`
	Agent     *string `json:"agent"`
	Status    string  `json:"status"`
	FirstSeen float64 `json:"first_seen"`
	LastSeen  float64 `json:"last_seen"`
	Seen      int64   `json:"seen"`
}

// AgentPlatform is an agent platform whose grants PMM accepts.
type AgentPlatform struct {
	Issuer         string         `json:"issuer"`
	Name           string         `json:"name"`
	JWKSURI        string         `json:"jwks_uri"`
	RequiredClaims map[string]any `json:"required_claims"`
}

// WorkloadIdentities is the list of identities and the platforms that vouch for them.
type WorkloadIdentities struct {
	Identities []*WorkloadIdentity `json:"identities"`
	Platforms  []*AgentPlatform    `json:"platforms"`
}

// AgentIdentityRef is the identity an agent acts as, in the agent list.
type AgentIdentityRef struct {
	Iss      string  `json:"iss"`
	Sub      string  `json:"sub"`
	LastSeen float64 `json:"last_seen"`
}

func unixSeconds(t time.Time) float64 {
	return float64(t.UnixNano()) / float64(time.Second)
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func toWorkloadIdentity(i *models.AIAgentIdentity) *WorkloadIdentity {
	return &WorkloadIdentity{
		ID:        i.ID,
		Iss:       i.Iss,
		Sub:       i.Sub,
		Nickname:  nullable(i.Nickname),
		Agent:     nullable(i.Agent),
		Status:    i.Status,
		FirstSeen: unixSeconds(i.FirstSeen),
		LastSeen:  unixSeconds(i.LastSeen),
		Seen:      i.Seen,
	}
}

// identityStore is the data the authorization server keeps; tests replace the database with a fake.
type identityStore interface {
	platforms() ([]*models.AIAgentPlatform, error)
	purgeJTIs(before time.Time) error
	useJTI(iss, jti string, exp time.Time) (bool, error)
	seeIdentity(iss, sub, nickname string, ts time.Time) (*models.AIAgentIdentity, error)
	setIdentityStatus(id int64, status, agent string) (*models.AIAgentIdentity, error)
	agentExists(name string) (bool, error)
}

type dbIdentityStore struct{ q reform.DBTX }

func (d dbIdentityStore) platforms() ([]*models.AIAgentPlatform, error) {
	return models.ListAIAgentPlatforms(d.q)
}

func (d dbIdentityStore) purgeJTIs(before time.Time) error {
	return models.PurgeAIAgentJTIs(d.q, before)
}

func (d dbIdentityStore) useJTI(iss, jti string, exp time.Time) (bool, error) {
	return models.UseAIAgentJTI(d.q, iss, jti, exp)
}

func (d dbIdentityStore) seeIdentity(iss, sub, nickname string, ts time.Time) (*models.AIAgentIdentity, error) {
	return models.SeeAIAgentIdentity(d.q, iss, sub, nickname, ts)
}

func (d dbIdentityStore) setIdentityStatus(id int64, status, agent string) (*models.AIAgentIdentity, error) {
	return models.SetAIAgentIdentityStatus(d.q, id, status, agent)
}

func (d dbIdentityStore) agentExists(name string) (bool, error) {
	a, err := models.FindAIAgent(d.q, name)
	return a != nil, err
}

type auditFunc func(actor, agent, action, tool, result string, detail any)

// jwk is the part of a JSON Web Key an ES256 signature needs.
type jwk struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
	Kid string `json:"kid"`
}

func (k jwk) publicKey() (*ecdsa.PublicKey, error) {
	if k.Kty != "EC" || k.Crv != "P-256" {
		return nil, fmt.Errorf("key %s is not an EC P-256 key", k.Kid)
	}
	x, err := base64.RawURLEncoding.DecodeString(k.X)
	if err != nil {
		return nil, fmt.Errorf("key %s: bad x: %w", k.Kid, err)
	}
	y, err := base64.RawURLEncoding.DecodeString(k.Y)
	if err != nil {
		return nil, fmt.Errorf("key %s: bad y: %w", k.Kid, err)
	}
	if len(x) != p256CoordSize || len(y) != p256CoordSize {
		return nil, fmt.Errorf("key %s: x and y must be %d bytes", k.Kid, p256CoordSize)
	}
	point := append(append([]byte{4}, x...), y...)
	return ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
}

type jwksEntry struct {
	uri     string
	fetched time.Time
	keys    map[string]jwk
}

// jwksCache keeps each platform's keys by issuer.
type jwksCache struct {
	client  *http.Client
	mu      sync.Mutex
	entries map[string]jwksEntry
}

func newJWKSCache(client *http.Client) *jwksCache {
	return &jwksCache{client: client, entries: make(map[string]jwksEntry)}
}

var platformKeys = newJWKSCache(&http.Client{Timeout: jwksFetchTimeout})

func (c *jwksCache) get(ctx context.Context, issuer, uri string, refresh bool, now time.Time) (map[string]jwk, error) {
	c.mu.Lock()
	e, ok := c.entries[issuer]
	c.mu.Unlock()
	if ok && !refresh && e.uri == uri && now.Sub(e.fetched) < jwksTTL {
		return e.keys, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, uri, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("%s answered %s", uri, resp.Status)
	}
	var doc struct {
		Keys []json.RawMessage `json:"keys"`
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, jwksMaxSize)).Decode(&doc)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", uri, err)
	}
	keys := make(map[string]jwk, len(doc.Keys))
	for _, raw := range doc.Keys {
		var k jwk
		if json.Unmarshal(raw, &k) == nil {
			keys[k.Kid] = k
		}
	}
	c.mu.Lock()
	c.entries[issuer] = jwksEntry{uri: uri, fetched: now, keys: keys}
	c.mu.Unlock()
	return keys, nil
}

type wagClaims struct {
	jwt.RegisteredClaims

	Nickname string `json:"nickname,omitempty"`
}

// authzServer checks grants and hands out gateway keys.
type authzServer struct {
	store      identityStore
	audiences  []string
	resources  []string
	gatewayURL string
	ttl        int
	ensureKey  func(ctx context.Context, agent string) (string, error)
	audit      auditFunc
	event      func(name, body string, attrs map[string]string)
	now        func() time.Time
	jwks       *jwksCache
	l          *logrus.Entry
}

func splitEnv(name string, trim string) []string {
	var res []string
	for v := range strings.SplitSeq(os.Getenv(name), ",") {
		if v = strings.TrimRight(strings.TrimSpace(v), trim); v != "" {
			res = append(res, v)
		}
	}
	return res
}

// wagAudiences lists the token endpoint URLs a grant may be addressed to; the first one is the issuer.
func wagAudiences(pmmURL string) []string {
	return append([]string{
		pmmURL + wagTokenPath,
		"https://pmm-server:8443" + wagTokenPath,
		"http://pmm-server:8080" + wagTokenPath,
	}, splitEnv(envWAGAudiences, "")...)
}

func wagResources(agentURLs ...string) []string {
	res := make([]string, 0, len(agentURLs))
	for _, u := range agentURLs {
		res = append(res, strings.TrimRight(u, "/"))
	}
	return append(res, splitEnv(envWAGResources, "/")...)
}

func wagTokenTTL() int {
	ttl, err := strconv.Atoi(os.Getenv(envWAGTokenTTL))
	if err == nil && ttl > 0 {
		return ttl
	}
	return defaultWAGTokenTTL
}

func (s *Service) authz() *authzServer {
	internal, public := s.AgentURLs()
	return &authzServer{
		store:      dbIdentityStore{q: s.db.Querier},
		audiences:  wagAudiences(s.pmmURL()),
		resources:  wagResources(internal, public),
		gatewayURL: internal,
		ttl:        wagTokenTTL(),
		ensureKey:  s.ensureKey,
		audit:      s.audit,
		event:      s.event,
		now:        time.Now,
		jwks:       platformKeys,
		l:          s.l,
	}
}

// Token exchanges a Workload Authorization Grant (RFC 7523 JWT bearer grant) for the adopted agent's gateway key.
func (s *Service) Token(ctx context.Context, form url.Values) (*TokenResponse, *GrantError) {
	res, gerr := s.authz().token(ctx, form)
	if gerr != nil {
		s.l.Infof("Token request refused: %s %s.", gerr.Code, gerr.Description)
	}
	return res, gerr
}

func (a *authzServer) token(ctx context.Context, form url.Values) (*TokenResponse, *GrantError) {
	if form.Get("grant_type") != wagGrantType {
		return nil, grantError("unsupported_grant_type", "use grant_type=%s", wagGrantType)
	}
	assertion := form.Get("assertion")
	if assertion == "" {
		return nil, grantError("invalid_request", "the assertion is missing")
	}
	if r := form.Get("resource"); r != "" && !slices.Contains(a.resources, strings.TrimRight(r, "/")) {
		return nil, grantError("invalid_target", "%s is not a resource this PMM grants access to", r)
	}
	claims, gerr := a.validate(ctx, assertion)
	if gerr != nil {
		return nil, gerr
	}
	ident, gerr := a.resolve(claims)
	if gerr != nil {
		return nil, gerr
	}
	ok, err := a.store.agentExists(ident.Agent)
	if err != nil {
		return nil, grantError("server_error", "%v", err)
	}
	if !ok {
		return nil, grantError("invalid_grant", "%s is adopted as %s, which no longer exists", claims.Subject, ident.Agent)
	}
	key, err := a.ensureKey(ctx, ident.Agent)
	if err != nil {
		return nil, grantError("temporarily_unavailable", "%v", err)
	}
	a.l.WithFields(logrus.Fields{"iss": claims.Issuer, "sub": claims.Subject, "jti": claims.ID}).
		Infof("Gateway access for %s as %s.", ident.Agent, claims.Subject)
	if a.event != nil {
		a.event("identity.token", fmt.Sprintf("access for %s as %s", ident.Agent, claims.Subject), map[string]string{
			"agent": ident.Agent, "iss": claims.Issuer, "sub": claims.Subject, "jti": claims.ID,
		})
	}
	return &TokenResponse{
		AccessToken: key,
		TokenType:   "Bearer",
		ExpiresIn:   a.ttl,
		Agent:       ident.Agent,
		GatewayURL:  a.gatewayURL,
	}, nil
}

func claimsMatch(claims jwt.MapClaims, required map[string]any) bool {
	for k, v := range required {
		if !reflect.DeepEqual(claims[k], v) {
			return false
		}
	}
	return true
}

// validate follows section 6 of the draft: the issuer must be one registered platform, the signature must verify
// with that platform's keys only, and audience, lifetime and replay are checked.
func (a *authzServer) validate(ctx context.Context, assertion string) (*wagClaims, *GrantError) {
	unverified := jwt.MapClaims{}
	tok, _, err := jwt.NewParser().ParseUnverified(assertion, unverified)
	if err != nil {
		return nil, grantError("invalid_grant", "the assertion is not a JWT: %v", err)
	}
	if typ, _ := tok.Header["typ"].(string); typ != wagTyp {
		return nil, grantError("invalid_grant", "the assertion's typ must be %s", wagTyp)
	}
	iss, _ := unverified["iss"].(string)
	platforms, err := a.store.platforms()
	if err != nil {
		return nil, grantError("server_error", "%v", err)
	}
	var matches []*models.AIAgentPlatform
	for _, p := range platforms {
		if p.Issuer == iss && claimsMatch(unverified, p.RequiredClaims) {
			matches = append(matches, p)
		}
	}
	if len(matches) != 1 {
		name := iss
		if name == "" {
			name = "the issuer"
		}
		return nil, grantError("invalid_grant", "%s is not an agent platform this PMM trusts; a PMM admin must register it", name)
	}
	platform := matches[0]

	kid, _ := tok.Header["kid"].(string)
	keys, err := a.jwks.get(ctx, iss, platform.JWKSURI, false, a.now())
	if _, ok := keys[kid]; err == nil && !ok {
		keys, err = a.jwks.get(ctx, iss, platform.JWKSURI, true, a.now())
	}
	if err != nil {
		return nil, grantError("invalid_grant", "cannot read the platform's keys: %v", err)
	}
	key, ok := keys[kid]
	if !ok && len(keys) == 1 {
		for _, k := range keys {
			key, ok = k, true
		}
	}
	if !ok {
		return nil, grantError("invalid_grant", "no key of the platform matches the assertion")
	}

	var claims wagClaims
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{jwt.SigningMethodES256.Alg()}),
		jwt.WithAudience(a.audiences...),
		jwt.WithIssuer(iss),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithLeeway(wagLeeway),
		jwt.WithTimeFunc(a.now),
	)
	_, err = parser.ParseWithClaims(assertion, &claims, func(*jwt.Token) (any, error) { return key.publicKey() })
	if err != nil {
		return nil, grantError("invalid_grant", "the assertion does not verify: %v", err)
	}
	for _, c := range []struct {
		name    string
		missing bool
	}{{"sub", claims.Subject == ""}, {"iat", claims.IssuedAt == nil}, {"jti", claims.ID == ""}} {
		if c.missing {
			return nil, grantError("invalid_grant", "the assertion does not verify: token is missing the %s claim", c.name)
		}
	}
	if claims.ExpiresAt.Sub(claims.IssuedAt.Time) > wagMaxLifetime {
		return nil, grantError("invalid_grant", "the assertion lives longer than %d s", int(wagMaxLifetime.Seconds()))
	}

	err = a.store.purgeJTIs(a.now().Add(-wagJTIGrace))
	if err != nil {
		return nil, grantError("server_error", "%v", err)
	}
	fresh, err := a.store.useJTI(iss, claims.ID, claims.ExpiresAt.Time)
	if err != nil {
		return nil, grantError("server_error", "%v", err)
	}
	if !fresh {
		return nil, grantError("invalid_grant", "this assertion was already used")
	}
	return &claims, nil
}

// resolve maps the verified issuer and subject to an agent; an identity seen for the first time waits for an admin.
func (a *authzServer) resolve(claims *wagClaims) (*models.AIAgentIdentity, *GrantError) {
	ident, err := a.store.seeIdentity(claims.Issuer, claims.Subject, claims.Nickname, a.now())
	if err != nil {
		return nil, grantError("server_error", "%v", err)
	}
	if ident.Seen == 1 {
		a.audit("identity", cmp.Or(claims.Nickname, claims.Subject), "identity.discovered", "", "pending",
			map[string]string{"iss": claims.Issuer, "sub": claims.Subject})
	}
	switch {
	case ident.Status == models.AIIdentityRejected:
		return nil, grantError("invalid_grant", "%s was rejected by a PMM admin", claims.Subject)
	case ident.Status != models.AIIdentityAdopted || ident.Agent == "":
		return nil, grantError("invalid_grant", "%s is not adopted yet: a PMM admin must adopt it in AI > Agents", claims.Subject)
	}
	return ident, nil
}

// OAuthMetadata is the authorization server metadata (RFC 8414).
func (s *Service) OAuthMetadata() map[string]any {
	base := s.pmmURL()
	return map[string]any{
		"issuer":                                 wagAudiences(base)[0],
		"token_endpoint":                         base + wagTokenPath,
		"grant_types_supported":                  []string{wagGrantType},
		"authorization_grant_profiles_supported": []string{"urn:ietf:params:oauth:grant-profile:wag"},
	}
}

// ListIdentities returns the identities, those waiting for a decision first, and the platforms PMM trusts.
func (s *Service) ListIdentities() (*WorkloadIdentities, error) {
	ids, err := models.ListAIAgentIdentities(s.db.Querier)
	if err != nil {
		return nil, err
	}
	ps, err := models.ListAIAgentPlatforms(s.db.Querier)
	if err != nil {
		return nil, err
	}
	res := &WorkloadIdentities{Identities: make([]*WorkloadIdentity, 0, len(ids)), Platforms: make([]*AgentPlatform, 0, len(ps))}
	for _, i := range ids {
		res.Identities = append(res.Identities, toWorkloadIdentity(i))
	}
	for _, p := range ps {
		claims := p.RequiredClaims
		if claims == nil {
			claims = map[string]any{}
		}
		res.Platforms = append(res.Platforms, &AgentPlatform{Issuer: p.Issuer, Name: p.Name, JWKSURI: p.JWKSURI, RequiredClaims: claims})
	}
	return res, nil
}

// AdoptIdentity lets the identity act as the agent; actor is the admin, for the audit log.
func (s *Service) AdoptIdentity(actor string, id int64, agent string) (*WorkloadIdentity, error) {
	return adoptIdentity(dbIdentityStore{q: s.db.Querier}, s.audit, actor, id, agent)
}

// RejectIdentity refuses the identity any gateway access; actor is the admin, for the audit log.
func (s *Service) RejectIdentity(actor string, id int64) (*WorkloadIdentity, error) {
	return rejectIdentity(dbIdentityStore{q: s.db.Querier}, s.audit, actor, id)
}

func adoptIdentity(st identityStore, audit auditFunc, actor string, id int64, agent string) (*WorkloadIdentity, error) {
	ok, err := st.agentExists(agent)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w %s", ErrIdentityAgentNotFound, agent)
	}
	ident, err := st.setIdentityStatus(id, models.AIIdentityAdopted, agent)
	if err != nil {
		return nil, err
	}
	if ident == nil {
		return nil, fmt.Errorf("%w %d", ErrIdentityNotFound, id)
	}
	audit(actor, agent, "identity.adopt", "", "ok", map[string]string{"iss": ident.Iss, "sub": ident.Sub})
	return toWorkloadIdentity(ident), nil
}

func rejectIdentity(st identityStore, audit auditFunc, actor string, id int64) (*WorkloadIdentity, error) {
	ident, err := st.setIdentityStatus(id, models.AIIdentityRejected, "")
	if err != nil {
		return nil, err
	}
	if ident == nil {
		return nil, fmt.Errorf("%w %d", ErrIdentityNotFound, id)
	}
	audit(actor, cmp.Or(ident.Nickname, ident.Sub), "identity.reject", "", "ok", map[string]string{"iss": ident.Iss, "sub": ident.Sub})
	return toWorkloadIdentity(ident), nil
}

// IdentityOf returns the identity adopted as the agent that was seen last, or nil when there is none.
func (s *Service) IdentityOf(agent string) (*AgentIdentityRef, error) {
	i, err := models.FindAdoptedAIAgentIdentity(s.db.Querier, agent)
	if err != nil || i == nil {
		return nil, err
	}
	return &AgentIdentityRef{Iss: i.Iss, Sub: i.Sub, LastSeen: unixSeconds(i.LastSeen)}, nil
}

func parsePlatforms(raw string) ([]*models.AIAgentPlatform, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var list []struct {
		Issuer         string         `json:"issuer"`
		Name           string         `json:"name"`
		JWKSURI        string         `json:"jwks_uri"`
		RequiredClaims map[string]any `json:"required_claims"`
	}
	err := json.Unmarshal([]byte(raw), &list)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", envPlatforms, err)
	}
	res := make([]*models.AIAgentPlatform, 0, len(list))
	for _, p := range list {
		if p.Issuer == "" || p.JWKSURI == "" {
			return nil, fmt.Errorf("%s: every platform needs an issuer and a jwks_uri", envPlatforms)
		}
		res = append(res, &models.AIAgentPlatform{
			Issuer:         p.Issuer,
			Name:           cmp.Or(p.Name, p.Issuer),
			JWKSURI:        p.JWKSURI,
			RequiredClaims: p.RequiredClaims,
		})
	}
	return res, nil
}

// LoadPlatforms registers the agent platforms listed in PMM_AI_AGENTS_PLATFORMS, a JSON list of
// {issuer, name, jwks_uri, required_claims}.
func (s *Service) LoadPlatforms(_ context.Context) error {
	ps, err := parsePlatforms(os.Getenv(envPlatforms))
	if err != nil {
		return err
	}
	return s.db.InTransaction(func(tx *reform.TX) error {
		for _, p := range ps {
			err := models.UpsertAIAgentPlatform(tx.Querier, p)
			if err != nil {
				return err
			}
		}
		return nil
	})
}
