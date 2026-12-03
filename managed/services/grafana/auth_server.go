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

// Package grafana contains Grafana related functionality.
package grafana

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/lib/pq"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/auth"
)

const (
	// The one operation an enrollment token authorizes.
	registerNodePath = "/v1/management/nodes"

	connectionEndpointV2 = "/agent.Agent/Connect"
	connectionEndpoint   = "/agent.v1.AgentService/Connect"
	rtaCollectEndpoint   = "/realtimeanalytics.v1.CollectorService/Collect"
)

// rules maps original URL prefix to minimal required role.
// In case of multiple matches, the longest prefix wins. The prefix is matched
// against the original URL path, not the cleaned one. The prefix must end with a slash,
// dot, or colon, so that "/v1/inventory" does not match "/v1/inventoryX".
// If several methods share the same path, they must be distinguished by methodRules.
var rules = map[string]role{
	// TODO https://jira.percona.com/browse/PMM-4420
	connectionEndpointV2: admin, // compatibility for v2 agents
	connectionEndpoint:   admin,

	"/inventory.":                           admin,
	"/management.":                          admin,
	"/actions.":                             viewer,
	"/advisors.v1.":                         editor,
	"/server.v1.ServerService/CheckUpdates": viewer,
	// Polled by pre-3.9 clients right after an update, when Grafana and PostgreSQL may still be
	// migrating and cannot authenticate anyone.
	"/server.v1.ServerService/UpdateStatus":     none,
	"/server.v1.ServerService/AWSInstanceCheck": none, // special case - used before Grafana can be accessed
	"/server.":                  admin, // TODO: do we need it for older agents?
	"/server.v1.":               admin,
	"/qan.v1.CollectorService.": viewer,
	"/qan.v1.QANService.":       viewer,
	"/om.":                      viewer,
	"/om.v1.OmService/TriggerInventoryRefresh":       admin,
	"/om.v1.OmService/DeleteInventoryHost":           admin,
	"/om.v1.OmService/DeleteInventoryService":        admin,
	"/om.v1.OmService/UpdateInventoryConfig":         admin,
	"/om.v1.OmService/DeleteInventoryConfigOverride": admin,
	"/om.v1.OmService/TriggerHostBootstrap":          admin,
	"/om.v1.OmService/CancelBootstrapRun":            admin,

	// Advisor check authoring and testing; see methodRules.
	"/advisors.v1.AdvisorService/CreateAdvisorCheck": admin,
	"/advisors.v1.AdvisorService/UpdateAdvisorCheck": admin,
	"/advisors.v1.AdvisorService/DeleteAdvisorCheck": admin,
	"/advisors.v1.AdvisorService/TestAdvisorCheck":   admin,

	"/v1/alerting":                    viewer,
	"/v1/alerting/rules":              editor,
	"/v1/alerting/thresholds":         admin,
	"/v1/advisors":                    editor,
	"/v1/advisors/checks:":            editor,
	"/v1/advisors/checks:test":        admin,
	"/v1/actions":                     viewer,
	"/v1/actions:":                    viewer,
	"/v1/backups":                     admin,
	"/v1/dumps":                       admin,
	"/v1/accesscontrol":               admin,
	"/v1/ha":                          viewer,
	"/v1/inventory":                   admin,
	"/v1/inventory/services:getTypes": viewer,
	"/v1/management":                  admin,
	"/v1/management/Jobs":             viewer,
	"/v1/server/AWSInstance":          none, // special case - used before Grafana can be accessed
	"/v1/server/updates":              viewer,
	"/v1/server/updates:getStatus":    none,
	"/v1/server/settings":             admin,
	"/v1/server/settings/readonly":    viewer,
	"/v1/platform:":                   admin,
	"/v1/platform":                    viewer,
	"/v1/users":                       viewer,

	// must be available without authentication for health checking
	"/v1/server/readyz":            none,
	"/v1/server/leaderHealthCheck": none,
	"/ping":                        none, // PMM 1.x variant

	// must not be available without authentication as it can leak data
	"/v1/server/version": viewer,

	"/v1/qan":  viewer,
	"/v1/qan:": viewer,

	"/v1/om": viewer,

	"/prometheus":      admin,
	"/victoriametrics": admin,
	"/nomad":           admin,
	"/graph":           none,
	"/swagger":         viewer,

	"/v1/server/logs.zip": admin,

	// kept for backwards compatibility with PMM v2
	"/v1/readyz":  none,   // redirects to /v1/server/readyz
	"/v1/version": viewer, // redirects to /v1/server/version
	"/logs.zip":   admin,  // redirects to /v1/server/logs.zip

	// Real-Time Analytics endpoints.
	rtaCollectEndpoint:                     admin,
	"/v1/realtimeanalytics/sessions:start": admin,
	"/v1/realtimeanalytics/sessions:stop":  admin,
	"/v1/realtimeanalytics/sessions":       viewer,
	"/v1/realtimeanalytics/services":       viewer,
	"/v1/realtimeanalytics/queries:search": viewer,

	// "/auth_request"  has auth_request disabled in nginx config

	// "/" is a special case in this code
}

// boundGrant is one operation a service token bound to a registered node may perform.
// An empty method matches any method. A path ending in "/" matches by prefix, so operations
// that carry an ID in the path are covered; any other path must match exactly.
type boundGrant struct {
	method string
	path   string
}

// boundGrants is what a node's own token may do. It is an additional grant on top of the
// role rules, never a relaxation of them: agents still holding Admin tokens keep
// authenticating by role, and nothing here widens what a user account can reach.
//
// Everything outside this set stays denied - backups, dumps, server settings, access
// control, server logs, the platform APIs and the bulk metrics endpoints.
var boundGrants = []boundGrant{
	// The pmm-agent daemon.
	{"", connectionEndpointV2},
	{"", connectionEndpoint},
	{"", rtaCollectEndpoint},
	{http.MethodPost, "/victoriametrics/api/v1/write"},

	// The operations pmm-admin performs on behalf of its node.
	// RegisterNode (POST /v1/management/nodes) is deliberately absent: it makes pmm-managed
	// create a Grafana service account using the caller's own credentials, which a None-role
	// token cannot do. Registration still requires Grafana Org Admin.
	{http.MethodDelete, "/v1/management/nodes/"},
	{http.MethodGet, "/v1/management/nodes"},
	{http.MethodGet, "/v1/management/nodes/"},
	{http.MethodGet, "/v1/management/agents"},
	{http.MethodGet, "/v1/management/agents/"},
	{http.MethodPost, "/v1/management/services"},
	{http.MethodGet, "/v1/management/services"},
	{http.MethodPut, "/v1/management/services/"},
	{http.MethodDelete, "/v1/management/services/"},
	{http.MethodPost, "/v1/management/annotations"},
	{"", "/v1/inventory/"},
}

// methodRules maps "METHOD url-prefix" to the minimal role. Entries take precedence
// over rules, letting operations on a shared path differ by HTTP method.
var methodRules = map[string]role{
	// Template writes need editor; they share paths with the viewer-readable
	// list (POST) or sit under it (PUT/DELETE), so they're qualified by method.
	http.MethodPost + " /v1/alerting/templates":    editor,
	http.MethodPut + " /v1/alerting/templates/":    editor,
	http.MethodDelete + " /v1/alerting/templates/": editor,

	// Advisor check writes share the editor-readable list (POST) or sit under it (PUT/DELETE).
	// A check's queries run with the monitoring user's privileges, so only admins author and
	// test checks; the test endpoint and the gRPC methods are in rules.
	http.MethodPost + " /v1/advisors/checks":    admin,
	http.MethodPut + " /v1/advisors/checks/":    admin,
	http.MethodDelete + " /v1/advisors/checks/": admin,

	// OM inventory writes.
	http.MethodPost + " /v1/om/inventory/runs:trigger":        admin,
	http.MethodDelete + " /v1/om/inventory/hosts/":            admin,
	http.MethodDelete + " /v1/om/inventory/services/":         admin,
	http.MethodPut + " /v1/om/inventory/config":               admin,
	http.MethodDelete + " /v1/om/inventory/config/overrides/": admin,
	http.MethodDelete + " /v1/om/inventory/config/":           admin,
	// An install runs root commands on hosts and creates a root database user.
	http.MethodPost + " /v1/om/inventory/hosts:bootstrap": admin,
	http.MethodPost + " /v1/om/inventory/bootstrap-runs/": admin,
}

var lbacPrefixes = []string{
	"/graph/api/ds/query",
	"/prometheus/api/v1/",
	"/v1/qan/",
	// Query details sit at /v1/qan:<method>, beside the /v1/qan/ tree; see PMM-15697.
	"/v1/qan:",
	// Grafana reaches the same data source under four route shapes -- proxy/<id>/,
	// proxy/uid/<uid>/, <id>/resources/ and uid/<uid>/resources/ -- so match the whole
	// tree instead of enumerating them: every shape left out is served unfiltered, and
	// /graph requires no role, so nothing else stands between a viewer and raw data.
	"/graph/api/datasources/",
	// Alerting runs the queries of a rule being edited, previewed or backtested on the
	// caller's behalf and returns what they select. One of these routes cannot carry the
	// filters; see dropsFilters.
	"/graph/api/v1/eval",
	"/graph/api/v1/rule/",
}

const lbacHeaderName = "X-Proxy-Filter"

// adminHeaderName marks a request whose caller was authenticated here as an admin, letting
// vmproxy allow the admin-only diagnostics it otherwise refuses. The nginx config sets it
// from this response on every location that can reach vmproxy, so a client-supplied value
// never survives. It is only set where a rule requires a role: paths mapped to none, /graph
// among them, are not authenticated here and so are never marked.
const (
	adminHeaderName  = "X-Proxy-Admin"
	adminHeaderValue = "1"
)

// nginx auth_request directive supports only 401 and 403 - every other code results in 500.
// Our APIs can return codes.PermissionDenied which maps to 403 / http.StatusForbidden.
// Our APIs MUST NOT return codes.Unauthenticated which maps to 401 / http.StatusUnauthorized
// as this code is reserved for auth_request.
const authenticationErrorCode = 401

const (
	// Note: cacheInvalidationInterval is used to invalidate cache for grafana responses.
	cacheInvalidationInterval = 60 * time.Second
	authenticationTimeout     = 15 * time.Second
)

// clientError contains authentication error response details.
type authError struct {
	code    codes.Code // error code for API client; not mapped to HTTP status code
	message string
}

// ErrInvalidUserID is returned when user ID is not valid.
var ErrInvalidUserID = errors.New("InvalidUserID")

// ErrCannotGetUserID is returned when we cannot retrieve user ID.
var ErrCannotGetUserID = errors.New("CannotGetUserID")

// errDotDotSegment is returned for a path that has a ".." segment once unescaped.
var errDotDotSegment = errors.New("dot-dot segment in path")

// errFiltersDropped is returned for a filtered user on a route that cannot carry the filters.
var errFiltersDropped = errors.New("route drops LBAC filters")

// errNotAuthenticated is returned when Grafana does not authenticate the caller of a filtered route.
var errNotAuthenticated = errors.New("caller not authenticated")

// cacheItem holds a cached authentication outcome: either the resolved user
// or, for definitive rejections, the authentication error.
type cacheItem struct {
	u       authUser
	authErr *authError // non-nil for a cached authentication failure
	created time.Time
}

// clientInterface exist only to make fuzzing simpler.
type clientInterface interface {
	getAuthUser(ctx context.Context, authHeaders http.Header) (authUser, error)
	rotateSessionToken(ctx context.Context, authHeaders http.Header) ([]string, error)
}

// AuthServer authenticates incoming requests via Grafana API.
type AuthServer struct {
	c  clientInterface
	db *reform.DB
	l  *logrus.Entry

	cache map[string]cacheItem
	rw    sync.RWMutex

	accessControl *accessControl

	// TODO server metrics should be provided by middleware https://jira.percona.com/browse/PMM-4326
}

// NewAuthServer creates new AuthServer.
func NewAuthServer(c clientInterface, db *reform.DB) *AuthServer {
	return &AuthServer{
		c:     c,
		db:    db,
		l:     logrus.WithField("component", "grafana/auth"),
		cache: make(map[string]cacheItem),
		accessControl: &accessControl{
			db: db,
		},
	}
}

// Run runs cache invalidator which removes expired cache items.
func (s *AuthServer) Run(ctx context.Context) {
	t := time.NewTicker(cacheInvalidationInterval)
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			return

		case <-t.C:
			now := time.Now()
			s.rw.Lock()
			for key, item := range s.cache {
				if now.Add(-cacheInvalidationInterval).After(item.created) {
					delete(s.cache, key)
				}
			}
			s.rw.Unlock()
		}
	}
}

// ServeHTTP serves internal location /auth_request for both authentication subrequests
// and subsequent normal requests.
func (s *AuthServer) ServeHTTP(rw http.ResponseWriter, req *http.Request) {
	if s.l.Logger.GetLevel() >= logrus.DebugLevel {
		b, err := httputil.DumpRequest(req, true)
		if err != nil {
			s.l.Errorf("Failed to dump request: %v.", err)
		}
		s.l.Debugf("Request:\n%s", b)
	}

	err := extractOriginalRequest(req)
	if err != nil {
		s.l.Warnf("Failed to parse request: %s.", err)
		rw.WriteHeader(http.StatusBadRequest)
		return
	}

	l := s.l.WithField("req", fmt.Sprintf("%s %s", req.Method, req.URL.Path))
	// TODO l := logger.Get(ctx) once we have it after https://jira.percona.com/browse/PMM-4326

	// Unescape and clean the URI once, and decide everything below on that one value. The
	// original URI arrives raw, so matching it here and the cleaned path there lets a
	// single %2F authorize a request as one path and filter it as another.
	cleanedPath, err := cleanPath(req.URL.Path)
	if err != nil {
		l.Warnf("Refusing to authenticate path %s: %s", req.URL.Path, err)

		// A ".." segment is a deliberate act rather than a malformed URI, so it is denied
		// outright; everything else keeps reporting as an internal error.
		authErr := &authError{code: codes.Internal, message: "Internal server error."}
		if errors.Is(err, errDotDotSegment) {
			authErr = &authError{code: codes.PermissionDenied, message: "Access denied"}
		}

		s.returnAuthError(rw, authErr, l)
		return
	}

	ctx, cancel := context.WithTimeout(req.Context(), authenticationTimeout)
	defer cancel()

	authUser, newCookies, authErr := s.authenticate(ctx, req, cleanedPath, l)
	// Propagate a rotated Grafana session cookie regardless of the outcome:
	// rotation invalidates the old token, so the client must receive the new
	// one even on a response nginx turns into an error.
	for _, c := range newCookies {
		rw.Header().Add("Set-Cookie", c)
	}
	if authErr != nil {
		s.returnAuthError(rw, authErr, l)
		return
	}

	var userID int
	if authUser != nil {
		userID = authUser.userID
	}

	if authUser != nil && authUser.role >= admin {
		rw.Header().Set(adminHeaderName, adminHeaderValue)
	}

	errF := s.maybeAddLBACFilters(ctx, rw, req, cleanedPath, userID, l)
	if errors.Is(errF, errFiltersDropped) {
		l.Warn("Refusing a filtered user a route that would serve them unfiltered.")
		s.returnAuthError(rw, &authError{code: codes.PermissionDenied, message: "Access denied"}, l)
		return
	}
	// A 401, not a 403: an expired session lands here too, and clients refresh a session on 401.
	if errors.Is(errF, errNotAuthenticated) {
		s.returnAuthError(rw, &authError{code: codes.Unauthenticated, message: "Unauthorized"}, l)
		return
	}
	if errors.Is(errF, ErrInvalidUserID) {
		l.Warn("Refusing a filtered route to a caller without a user ID, such as a service account token.")
		s.returnAuthError(rw, &authError{code: codes.PermissionDenied, message: "Access denied"}, l)
		return
	}
	if errF != nil {
		l.Errorf("Failed to add VMProxy filters: %s", errF)
		s.returnAuthError(rw, &authError{code: codes.Internal, message: "Internal server error."}, l)
		return
	}
}

// returnAuthError renders an authError the way grpc-gateway does: the right code, and both
// "error" and "message" set.
func (s *AuthServer) returnAuthError(rw http.ResponseWriter, authErr *authError, l *logrus.Entry) {
	m := map[string]any{
		"code":    int(authErr.code),
		"error":   authErr.message,
		"message": authErr.message,
	}

	s.returnError(rw, httpStatusForAuthError(authErr.code), m, l)
}

// httpStatusForAuthError maps an authError code to the HTTP status nginx receives.
// PermissionDenied uses 403 so nginx denies outright; the 401 re-run is a GET and would
// wrongly pass method-specific rules. Authentication and internal errors stay 401.
func httpStatusForAuthError(code codes.Code) int {
	if code == codes.PermissionDenied {
		return http.StatusForbidden
	}
	return authenticationErrorCode
}

func (s *AuthServer) returnError(rw http.ResponseWriter, status int, msg map[string]any, l *logrus.Entry) {
	// nginx ignores the auth_request subrequest body: on 401 it re-runs the request to
	// /auth_request to fetch this body; on 403 it serves a static body via error_page 403.
	rw.Header().Set("Content-Type", "application/json")

	rw.WriteHeader(status)
	err := json.NewEncoder(rw).Encode(msg)
	if err != nil {
		l.Warnf("%s", err)
	}
}

// maybeAddLBACFilters adds extra filters to requests proxied through VMProxy.
// In case the request is not proxied through VMProxy, this is a no-op.
// Matching happens on cleanedPath, the unescaped path the caller authenticated.
func (s *AuthServer) maybeAddLBACFilters(ctx context.Context, rw http.ResponseWriter, req *http.Request, cleanedPath string, userID int, l *logrus.Entry) error {
	if !s.shallAddLBACFilters(cleanedPath) {
		l.Debugf("Skipping LBAC filters for non-proxied request.")
		return nil
	}

	if userID == 0 {
		l.Debugf("Getting authenticated user info")
		authUser, _, err := s.getAuthUser(ctx, req, l)
		if err != nil {
			if err.code == codes.Unauthenticated {
				return errNotAuthenticated
			}
			return ErrCannotGetUserID
		}

		if authUser == nil {
			return fmt.Errorf("%w: user is empty", ErrCannotGetUserID)
		}

		userID = authUser.userID
	}

	if userID <= 0 {
		return ErrInvalidUserID
	}

	filters, err := s.getLBACFilters(ctx, userID)
	if err != nil {
		return err
	}

	if len(filters) == 0 {
		return nil
	}

	if dropsFilters(cleanedPath) {
		return errFiltersDropped
	}

	jsonFilters, err := json.Marshal(filters)
	if err != nil {
		return fmt.Errorf("failed to marshal LBAC filters: %w", err)
	}

	rw.Header().Set(lbacHeaderName, base64.StdEncoding.EncodeToString(jsonFilters))

	return nil
}

// shallAddLBACFilters decides if LBAC filters must be added to the outgoing request.
func (s *AuthServer) shallAddLBACFilters(cleanedPath string) bool {
	if !s.accessControl.isEnabled() {
		return false
	}

	for _, p := range lbacPrefixes {
		// Cleaning drops the trailing slash, so the directory itself is matched
		// separately: a request for exactly the prefix must be filtered too.
		if strings.HasPrefix(cleanedPath, p) || cleanedPath == strings.TrimSuffix(p, "/") {
			return true
		}
	}

	return false
}

// dropsFilters reports whether Grafana serves the path through a request of its own to the
// data source, which leaves the filter header behind: the rule test of a data source-managed
// rule. The Grafana-managed one evaluates in-process and forwards the header like a query.
func dropsFilters(cleanedPath string) bool {
	dsUID, ok := strings.CutPrefix(cleanedPath, "/graph/api/v1/rule/test/")
	return ok && strings.TrimSuffix(dsUID, "/") != "grafana"
}

// getLBACFilters retrieves LBAC filters for the user.
func (s *AuthServer) getLBACFilters(ctx context.Context, userID int) ([]string, error) {
	roles, err := models.GetUserRoles(s.db.Querier, userID)
	if err != nil {
		return nil, err
	}

	// We may see this user for the first time.
	// If the role is not defined, we automatically assign a default role.
	if len(roles) == 0 {
		err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
			s.l.Infof("Assigning default role to user ID %d", userID)
			return models.AssignDefaultRole(tx, userID)
		})
		if err != nil {
			// Handle race condition: if another concurrent request already assigned the default role,
			// we'll get a duplicate key error. In this case, just go fetch the roles.
			var pgErr *pq.Error
			if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.Constraint == "user_roles_pkey" {
				s.l.Debugf("Default role already assigned to user ID %d by another request", userID)
			} else {
				return nil, err
			}
		}

		// Reload roles
		roles, err = models.GetUserRoles(s.db.Querier, userID)
		if err != nil {
			return nil, err
		}
	}

	if len(roles) == 0 {
		logrus.Panicf("User %d has no roles", userID)
	}

	filters := make([]string, 0, len(roles))
	for _, r := range roles {
		if r.Filter == "" {
			// Special case when a user has assigned a role with no filters.
			// In this case it's irrelevant what other roles are assigned to the user.
			// The user shall have full access.
			return []string{}, nil
		}

		filters = append(filters, r.Filter)
	}
	return filters, nil
}

// extractOriginalRequest replaces req.Method and req.URL.Path with values from original request.
// Error is returned if original request information is missing or invalid.
func extractOriginalRequest(req *http.Request) error {
	origMethod, origURI := req.Header.Get("X-Original-Method"), req.Header.Get("X-Original-Uri")

	if origMethod == "" {
		return errors.New("empty X-Original-Method")
	}

	if origURI == "" {
		return errors.New("empty X-Original-Uri")
	}
	if origURI[0] != '/' {
		return fmt.Errorf("unexpected X-Original-Uri: %s", origURI)
	}
	if !utf8.ValidString(origURI) {
		return fmt.Errorf("invalid X-Original-Uri: %s", origURI)
	}

	req.Method = origMethod
	req.URL.Path = origURI
	return nil
}

// nextPrefix returns path's prefix, stopping on slashes, dots, and colons, e.g.:
// /inventory.Nodes/ListNodes -> /inventory.Nodes/ -> /inventory.Nodes -> /inventory. -> /inventory -> /
// /v1/inventory/Nodes/List -> /v1/inventory/Nodes/ -> /v1/inventory/Nodes -> /v1/inventory/ -> /v1/inventory -> /v1/ -> /v1 -> /
// That works for both gRPC and JSON URLs.
// The chain ends with "/" no matter what.
func nextPrefix(path string) string {
	if len(path) == 0 || path[0] != '/' || path == "/" {
		return "/"
	}

	if t := strings.TrimRight(path, "."); t != path {
		return t
	}

	if t := strings.TrimRight(path, "/"); t != path {
		return t
	}

	if t := strings.TrimRight(path, ":"); t != path {
		return t
	}

	i := strings.LastIndexAny(path, "/.:")
	return path[:i+1]
}

// resolveRule returns the minimal role for the given method and path, plus the matched
// prefix. It walks prefixes longest-to-shortest; a method-specific rule ("METHOD prefix")
// beats a path-only rule at the same prefix, so read and write on a shared path can differ.
// With no match it logs a warning and falls back to grafanaAdmin.
func resolveRule(method, cleanedPath string, l *logrus.Entry) (role, string) {
	prefix := cleanedPath
	for {
		if r, ok := methodRules[method+" "+prefix]; ok {
			return r, prefix
		}
		if r, ok := rules[prefix]; ok {
			return r, prefix
		}
		if prefix == "/" {
			l.Warn("No explicit rule, falling back to Grafana admin.")
			return grafanaAdmin, prefix
		}
		prefix = nextPrefix(prefix)
	}
}

// isLocalAgentConnection reports whether this is PMM Server's own built-in pmm-agent
// connecting over loopback. That agent holds no credentials at all, so it is the one caller
// on these paths that cannot authenticate.
//
// The address must come from X-Real-IP, which nginx sets from the original client. Every
// auth_request subrequest reaches pmm-managed from nginx on loopback, so req.RemoteAddr is
// always 127.0.0.1 and testing it admitted every caller on the network.
//
// This only opens the door. Registry.authenticate then confines an uncredentialed
// connection to an agent running on the PMM Server node.
func isLocalAgentConnection(req *http.Request) bool {
	path := req.Header.Get("X-Original-Uri")
	if path != connectionEndpoint && path != rtaCollectEndpoint {
		return false
	}

	return isLoopback(req.Header.Get("X-Real-IP"))
}

func isLoopback(addr string) bool {
	if addr == "" {
		return false
	}

	// Tolerate a port and IPv6 brackets, since what nginx sets is not guaranteed to be bare.
	host, _, err := net.SplitHostPort(addr)
	if err == nil {
		addr = host
	}
	addr = strings.Trim(addr, "[]")

	ip := net.ParseIP(addr)

	return ip != nil && ip.IsLoopback()
}

// authenticate checks if user has access to a specific path, given as the unescaped
// cleanedPath the caller also uses for LBAC.
// It returns user information retrieved during authentication, and the Set-Cookie
// headers of a Grafana session token rotation, if one happened; they must reach
// the client even when access is denied, since rotation invalidates the old token.
// Paths which require no Grafana role return zero value for
// some user fields such as authUser.userID.
func (s *AuthServer) authenticate(ctx context.Context, req *http.Request, cleanedPath string, l *logrus.Entry) (*authUser, []string, *authError) {
	minRole, prefix := resolveRule(req.Method, cleanedPath, l)
	l = l.WithField("prefix", prefix)

	if minRole == none {
		l.Debugf("Minimal required role is %s, granting access without checking Grafana.", minRole)
		return nil, nil, nil
	}

	// An enrollment token authorizes creating a node and nothing else. It is what lets an
	// operator add hosts without holding Grafana Org Admin.
	if s.authenticateEnrollmentToken(req, l) {
		if req.Method == http.MethodPost && cleanedPath == registerNodePath {
			l.Debugf("Enrollment token, granting node registration.")
			return &authUser{role: none}, nil, nil
		}

		l.Warnf("Enrollment token may only register a node, denying access.")
		return nil, nil, &authError{code: codes.PermissionDenied, message: "Access denied"}
	}

	// A token pmm-managed issued itself is resolved against PMM's own database. Grafana is
	// never consulted, so an agent keeps working when Grafana is down, and enrolling a node
	// needs no Grafana credentials at all.
	if user, ok := s.authenticateAgentToken(req, l); ok {
		if isGrantedByBinding(req.Method, cleanedPath) {
			l.WithField("node_id", user.nodeID).Debugf("Agent token, granting access.")
			return user, nil, nil
		}

		l.Warnf("Agent token may not call this path, denying access.")
		return nil, nil, &authError{code: codes.PermissionDenied, message: "Access denied"}
	}

	var user *authUser
	if isLocalAgentConnection(req) {
		if req.Header.Get("X-Original-Uri") == connectionEndpoint {
			user = &authUser{
				role:   rules[connectionEndpoint],
				userID: 0,
			}
		} else {
			user = &authUser{
				role:   rules[rtaCollectEndpoint],
				userID: 0,
			}
		}
	}

	var newCookies []string
	if user == nil {
		var authErr *authError
		// Get authenticated user from Grafana
		user, newCookies, authErr = s.getAuthUser(ctx, req, l)
		if authErr != nil {
			return nil, nil, authErr
		}
	}
	l = l.WithField("role", user.role.String())

	if user.role == grafanaAdmin {
		l.Debugf("Grafana admin, granting access.")
		return user, newCookies, nil
	}

	if minRole <= user.role {
		l.Debugf("Minimal required role is %s, granting access.", minRole)
		return user, newCookies, nil
	}

	if user.nodeID != "" && isGrantedByBinding(req.Method, cleanedPath) {
		l.WithField("node_id", user.nodeID).Debugf("Service token is bound to a node, granting access.")
		return user, newCookies, nil
	}

	l.Warnf("Minimal required role is %s, denying access.", minRole)
	return nil, newCookies, &authError{code: codes.PermissionDenied, message: "Access denied"}
}

// authenticateAgentToken resolves a PMM-issued agent token to the node it belongs to.
// The second result is false when the request carries no such token, in which case the
// caller falls through to Grafana. An unrecognised PMM token also returns false and is
// then refused by the Grafana path, so a revoked token cannot be replayed.
func (s *AuthServer) authenticateAgentToken(req *http.Request, l *logrus.Entry) (*authUser, bool) {
	if s.db == nil {
		return nil, false
	}

	token := auth.GetTokenFromHeaders(s.authHeaders(req))
	if !models.IsAgentToken(token) {
		return nil, false
	}

	nodeID, err := models.FindNodeIDByAgentToken(s.db.Querier, token)
	if err != nil {
		if !errors.Is(err, models.ErrInvalidAgentToken) {
			l.Warnf("Failed to look up agent token: %s", err)
		}
		return nil, false
	}

	return &authUser{role: none, nodeID: nodeID}, true
}

// authenticateEnrollmentToken reports whether the request carries an enrollment token that
// is still usable. An expired, exhausted or unknown one returns false and is then refused by
// the paths below, so a revoked token cannot be replayed.
//
// The use is not counted here. Registration counts it, inside the transaction that creates
// the node, so a registration that fails does not burn a use.
func (s *AuthServer) authenticateEnrollmentToken(req *http.Request, l *logrus.Entry) bool {
	if s.db == nil {
		return false
	}

	token := auth.GetTokenFromHeaders(s.authHeaders(req))
	if !models.IsEnrollmentToken(token) {
		return false
	}

	row, err := models.FindEnrollmentToken(s.db.Querier, token)
	if err != nil {
		if !errors.Is(err, models.ErrInvalidEnrollmentToken) {
			l.Warnf("Failed to look up enrollment token: %s", err)
		}
		return false
	}

	if !row.Usable() {
		l.Warnf("Enrollment token is expired or exhausted.")
		return false
	}

	return true
}

// isGrantedByBinding reports whether a service token bound to a node may perform this
// operation regardless of its Grafana role.
func isGrantedByBinding(method, cleanedPath string) bool {
	for _, g := range boundGrants {
		if g.method != "" && g.method != method {
			continue
		}
		if strings.HasSuffix(g.path, "/") {
			if strings.HasPrefix(cleanedPath, g.path) {
				return true
			}
			continue
		}
		if cleanedPath == g.path {
			return true
		}
	}

	return false
}

// cleanPath returns the unescaped, normalized path of the original URI, without its query
// string.
func cleanPath(uri string) (string, error) {
	// Cut the query string off before anything else. Cleaning it together with the path
	// lets a "../" inside it walk the path segments, so
	// /prometheus/api/v1/query?x=/../../../../ping authenticates as /ping -- no role, no
	// filters, and nginx forwards the original URI to VictoriaMetrics regardless. The
	// fragment goes the same way; neither is part of what nginx matched a location on.
	if i := strings.IndexAny(uri, "?#"); i >= 0 {
		uri = uri[:i]
	}

	unescaped, err := url.PathUnescape(uri)
	if err != nil {
		return "", err
	}

	// Refuse a ".." segment rather than resolve it: nginx resolves it, but Grafana routes on
	// the path as sent and leaves it to the data source, so
	// /graph/api/datasources/proxy/1/api/v1/query/../../../../../../api/v1/query cleans to
	// /graph/api/api/v1/query here, outside every filtered prefix, while vmproxy lands back
	// on /api/v1/query. Browsers and curl resolve ".." before sending. An encoded '?' or '#'
	// stays an ordinary character, as it does downstream; Grafana sends one for an alert
	// rule group named with it.
	if slices.Contains(strings.Split(unescaped, "/"), "..") {
		return "", errDotDotSegment
	}

	cleanedPath := path.Clean(unescaped)
	// Clean drops a trailing slash, which separates a collection from a member for the
	// method rules, so put it back.
	if cleanedPath != "/" && strings.HasSuffix(unescaped, "/") {
		cleanedPath += "/"
	}

	return strings.ReplaceAll(cleanedPath, "\n", " "), nil
}

func (s *AuthServer) getAuthUser(ctx context.Context, req *http.Request, l *logrus.Entry) (*authUser, []string, *authError) {
	// check Grafana with some headers from request
	return s.authUserForHeaders(ctx, s.authHeaders(req), l)
}

// BoundNodeID returns the node whose service token the caller presented, or an empty string
// for every other caller: users, unbound tokens and requests without credentials. Handlers
// use it to confine a node's own token to that node. It shares AuthServer's cache, so it
// costs no extra Grafana round-trip on the nginx-authenticated path.
func (s *AuthServer) BoundNodeID(ctx context.Context) string {
	authHeaders, err := auth.GetHeadersFromContext(ctx)
	if err != nil {
		return ""
	}

	// Only tokens are ever bound; skip the lookup for user credentials.
	token := auth.GetTokenFromHeaders(authHeaders)
	if token == "" {
		return ""
	}

	// A PMM-issued token resolves locally. This must stay in step with authenticate: if the
	// scope were resolved only through Grafana, a PMM token would pass the endpoint check
	// and then reach the handlers unconfined.
	if models.IsAgentToken(token) {
		if s.db == nil {
			return ""
		}
		nodeID, err := models.FindNodeIDByAgentToken(s.db.Querier, token)
		if err != nil {
			return ""
		}
		return nodeID
	}

	user, _, authErr := s.authUserForHeaders(ctx, authHeaders, s.l)
	if authErr != nil || user == nil {
		return ""
	}

	return user.nodeID
}

func (s *AuthServer) authUserForHeaders(ctx context.Context, authHeaders http.Header, l *logrus.Entry) (*authUser, []string, *authError) {
	j, err := json.Marshal(authHeaders)
	if err != nil {
		l.Warnf("%s", err)
		return nil, nil, &authError{code: codes.Internal, message: "Internal server error."}
	}
	hash := base64.StdEncoding.EncodeToString(j)
	s.rw.RLock()
	item, ok := s.cache[hash]
	s.rw.RUnlock()
	// Check the item's age on read: the background invalidator runs only once per
	// cacheInvalidationInterval, so without this an entry could be served for almost
	// twice that long. Re-fetch once an entry is older than the interval.
	if ok && time.Since(item.created) < cacheInvalidationInterval {
		if item.authErr != nil {
			return nil, nil, item.authErr
		}
		return &item.u, nil, nil
	}

	return s.retrieveRole(ctx, hash, authHeaders, l)
}

func (s *AuthServer) authHeaders(req *http.Request) http.Header {
	authHeaders := make(http.Header)
	for _, k := range []string{
		"Authorization",
		"Cookie",
	} {
		if v := req.Header.Get(k); v != "" {
			authHeaders.Set(k, v)
		}
	}
	return authHeaders
}

func (s *AuthServer) retrieveRole(ctx context.Context, hash string, authHeaders http.Header, l *logrus.Entry) (*authUser, []string, *authError) {
	authUser, err := s.c.getAuthUser(ctx, authHeaders)
	if err == nil {
		authUser.nodeID = s.resolveBoundNode(authUser.serviceAccountID, l)
		s.cacheAuthUser(hash, authUser)
		return &authUser, nil, nil
	}

	if canRetryWithRotatedSession(err, authHeaders) {
		newCookies, retryUser, retryErr := s.retryWithRotatedSession(ctx, authHeaders)
		if retryErr == nil {
			// Cache under the hash of the original headers even after a rotation: requests
			// still carrying the old cookie (sent before the browser stores the new one)
			// keep working for the cache lifetime.
			s.cacheAuthUser(hash, retryUser)
			return &retryUser, newCookies, nil
		}
		l.Debugf("Failed to rotate Grafana session token: %s.", retryErr)
	}

	l.Warnf("%s", err)
	cErr, ok := errors.AsType[*clientError](err)
	if !ok {
		return nil, nil, &authError{code: codes.Internal, message: "Internal server error."}
	}
	code := codes.Internal
	definitive := cErr.Code == http.StatusUnauthorized || cErr.Code == http.StatusForbidden
	if definitive || errors.Is(err, errServiceTokenRejected) {
		code = codes.Unauthenticated
	}
	authErr := &authError{code: code, message: cErr.ErrorMessage}
	if definitive {
		// Cache definitive rejections: clients polling with a dead session would
		// otherwise cost Grafana two failed lookups (user + rotation) per request.
		// Internal errors and rejected service tokens (a Grafana DB hiccup also
		// answers 400) are not cached so a hiccup does not lock clients out for
		// the cache lifetime.
		s.rw.Lock()
		s.cache[hash] = cacheItem{
			authErr: authErr,
			created: time.Now(),
		}
		s.rw.Unlock()
	}

	return nil, nil, authErr
}

func (s *AuthServer) cacheAuthUser(hash string, u authUser) {
	s.rw.Lock()
	s.cache[hash] = cacheItem{
		u:       u,
		created: time.Now(),
	}
	s.rw.Unlock()
}

// canRetryWithRotatedSession reports whether the Grafana auth failure may be caused
// by a session token past its rotation interval: Grafana rejects such tokens with
// 401 and expects the client to rotate them explicitly. Only cookie-based sessions
// rotate; Basic auth and API tokens do not.
func canRetryWithRotatedSession(err error, authHeaders http.Header) bool {
	cErr, ok := errors.AsType[*clientError](err)
	if !ok || cErr.Code != http.StatusUnauthorized {
		return false
	}

	return authHeaders.Get("Authorization") == "" && authHeaders.Get("Cookie") != ""
}

// retryWithRotatedSession rotates the Grafana session token from the request cookie
// and retries the user lookup with the rotated one. It returns the Set-Cookie headers
// that must reach the client: API-only clients such as the PMM UI never load Grafana
// pages, so this is their only way to receive the rotated token before the old one
// becomes invalid.
func (s *AuthServer) retryWithRotatedSession(ctx context.Context, authHeaders http.Header) ([]string, authUser, error) {
	setCookies, err := s.c.rotateSessionToken(ctx, authHeaders)
	if err != nil {
		return nil, emptyUser, err
	}

	headers := authHeaders
	if len(setCookies) != 0 {
		headers = headersWithRotatedCookies(authHeaders, setCookies)
	}
	u, err := s.c.getAuthUser(ctx, headers)
	if err != nil {
		return nil, emptyUser, err
	}

	return sessionCookieForClient(setCookies), u, nil
}

// sessionCookieName is the name of the Grafana session cookie
// (login_cookie_name in grafana.ini).
const sessionCookieName = "pmm_session"

// sessionCookieForClient extracts the rotated session cookie from setCookies and
// rewrites its path for the top level: Grafana scopes its cookies to the /graph
// sub-path, but API clients need the session cookie on /v1 paths too (nginx does
// the same rewrite for proxied Grafana responses via proxy_cookie_path). A single
// Set-Cookie header is returned because nginx propagates only one from the auth
// subrequest; the companion grafana_session_expiry cookie is dropped - it merely
// schedules the Grafana frontend's own rotation and self-heals on the next
// Grafana page load.
func sessionCookieForClient(setCookies []string) []string {
	for _, c := range (&http.Response{Header: http.Header{"Set-Cookie": setCookies}}).Cookies() {
		if c.Name != sessionCookieName {
			continue
		}
		c.Path = "/"
		return []string{c.String()}
	}

	return nil
}

// headersWithRotatedCookies returns a copy of authHeaders whose Cookie header has
// the cookies from setCookies applied on top of the original ones.
func headersWithRotatedCookies(authHeaders http.Header, setCookies []string) http.Header {
	rotated := (&http.Response{Header: http.Header{"Set-Cookie": setCookies}}).Cookies()
	byName := make(map[string]string, len(rotated))
	for _, c := range rotated {
		byName[c.Name] = c.Value
	}

	pairs := make([]string, 0, len(rotated))
	seen := make(map[string]struct{})
	for _, c := range (&http.Request{Header: authHeaders}).Cookies() {
		v := c.Value
		if nv, ok := byName[c.Name]; ok {
			v = nv
		}
		pairs = append(pairs, c.Name+"="+v)
		seen[c.Name] = struct{}{}
	}
	for _, c := range rotated {
		if _, ok := seen[c.Name]; !ok {
			pairs = append(pairs, c.Name+"="+c.Value)
		}
	}

	headers := authHeaders.Clone()
	headers.Set("Cookie", strings.Join(pairs, "; "))
	return headers
}

// resolveBoundNode returns the node a Grafana service account was issued for, or an empty
// string when the token is not bound to one. A lookup failure is not an authentication
// failure: the caller falls back to role-based authorization.
func (s *AuthServer) resolveBoundNode(serviceAccountID int, l *logrus.Entry) string {
	// NewAuthServer accepts a nil db, in which case no token can be bound to anything.
	if serviceAccountID == 0 || s.db == nil {
		return ""
	}

	node, err := models.FindNodeByServiceAccountID(s.db.Querier, serviceAccountID)
	if err != nil {
		if status.Code(err) != codes.NotFound {
			l.Warnf("Failed to resolve service account %d to a node: %s", serviceAccountID, err)
		}
		return ""
	}

	return node.NodeID
}
