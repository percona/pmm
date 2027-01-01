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

package grafana

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/grafana/grafana-openapi-client-go/client"
	"github.com/grafana/grafana-openapi-client-go/client/folders"
	"github.com/grafana/grafana-openapi-client-go/models"
	prom "github.com/prometheus/client_golang/prometheus"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/percona/pmm/managed/services"
	"github.com/percona/pmm/managed/utils/auth"
	"github.com/percona/pmm/managed/utils/irt"
	"github.com/percona/pmm/utils/grafana"
)

const (
	pmmServiceTokenName          = "pmm-agent-st" //nolint:gosec
	pmmServiceAccountName        = "pmm-agent-sa" //nolint:gosec
	defaultDialTimeout           = 3 * time.Second
	defaultKeepAliveTimeout      = 30 * time.Second
	defaultIdleConnTimeout       = 90 * time.Second
	defaultExpectContinueTimeout = 1 * time.Second
	// pmm-managed talks to a single Grafana host, so MaxIdleConnsPerHost is what actually
	// bounds the idle pool. Both match Grafana's max_open_conn = 100 (see
	// build/ansible/roles/grafana/files/grafana.ini): that DB pool caps how many authUser
	// lookups Grafana can process in parallel, so a larger client-side pool would never drain.
	defaultMaxIdleConns        = 100
	defaultMaxIdleConnsPerHost = 100

	// PMM supports a single Grafana organization, hard-coded to ID 1.
	pmmOrgID = "1"
)

// Client represents a client for Grafana API.
type Client struct {
	addr string
	http *http.Client
	irtm prom.Collector
}

// NewClient creates a new client for given Grafana address.
func NewClient(addr string) *Client {
	var t http.RoundTripper = &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   defaultDialTimeout,
			KeepAlive: defaultKeepAliveTimeout,
		}).DialContext,
		MaxIdleConns:          defaultMaxIdleConns,
		MaxIdleConnsPerHost:   defaultMaxIdleConnsPerHost,
		IdleConnTimeout:       defaultIdleConnTimeout,
		ExpectContinueTimeout: defaultExpectContinueTimeout,
	}

	if logrus.GetLevel() >= logrus.TraceLevel {
		t = irt.WithLogger(t, logrus.WithField("component", "grafana/client").Tracef)
	}
	t, irtm := irt.WithMetrics(t, "grafana_client")

	return &Client{
		addr: addr,
		http: &http.Client{
			Transport: t,
		},
		irtm: irtm,
	}
}

// Describe implements prometheus.Collector.
func (c *Client) Describe(ch chan<- *prom.Desc) {
	c.irtm.Describe(ch)
}

// Collect implements prometheus.Collector.
func (c *Client) Collect(ch chan<- prom.Metric) {
	c.irtm.Collect(ch)
}

// clientError contains error response details.
type clientError struct {
	Method       string `json:"-"`
	URL          string `json:"-"`
	Code         int    `json:"-"`
	Body         string `json:"-"`
	ErrorMessage string `json:"message"` // from response JSON object, if any
}

// Error implements error interface.
func (e *clientError) Error() string {
	return fmt.Sprintf("clientError: %s %s -> %d %s", e.Method, e.URL, e.Code, e.Body)
}

// do makes HTTP request with given parameters, and decodes JSON response with 200 OK status
// to respBody. It returns wrapped clientError on any other status, or other fatal errors.
// Ctx is used only for cancelation.
func (c *Client) do(ctx context.Context, method, path, rawQuery string, headers http.Header, body []byte, target any) error { //nolint:funcorder
	u := url.URL{
		Scheme:   "http",
		Host:     c.addr,
		Path:     path,
		RawQuery: rawQuery,
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("failed to create http request: %w", err)
	}
	if len(body) != 0 {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	for k := range headers {
		req.Header.Set(k, headers.Get(k))
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("failed to execute http request: %w", err)
	}
	defer resp.Body.Close() //nolint:gosec,errcheck,nolintlint

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read http response body: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 202 {
		cErr := &clientError{
			Method: req.Method,
			URL:    req.URL.String(),
			Code:   resp.StatusCode,
			Body:   string(b),
		}
		_ = json.Unmarshal(b, cErr) // add ErrorMessage
		return cErr
	}

	if len(b) != 0 && target != nil {
		err = json.Unmarshal(b, target)
		if err != nil {
			return fmt.Errorf("failed to unmarshal http response body: %w", err)
		}
	}
	return nil
}

type authUser struct {
	role   role
	userID int
}

// role defines Grafana user role within the organization
// (except grafanaAdmin that is a global flag that is more important than any other role).
// Role with more permissions has larger numerical value: viewer < editor, admin < grafanaAdmin, etc.
type role int

const (
	none role = iota
	viewer
	editor
	admin
	grafanaAdmin
)

func (r role) String() string {
	switch r {
	case none:
		return "None"
	case viewer:
		return "Viewer" // as in Grafana API
	case editor:
		return "Editor" // as in Grafana API
	case admin:
		return "Admin" // as in Grafana API
	case grafanaAdmin:
		return "GrafanaAdmin"
	default:
		return fmt.Sprintf("unexpected role %d", int(r))
	}
}

// GetUserID returns user ID from Grafana for the current user.
func (c *Client) GetUserID(ctx context.Context) (int, error) {
	authHeaders, err := auth.GetHeadersFromContext(ctx)
	if err != nil {
		return 0, err
	}

	var m map[string]any
	err = c.do(ctx, http.MethodGet, "/api/user", "", authHeaders, nil, &m)
	if err != nil {
		return 0, err
	}

	userID, ok := m["id"].(float64)
	if !ok {
		return 0, errors.New("missing user ID in Grafana response")
	}

	return int(userID), nil
}

// IsEditor reports whether the current user has the Editor role or a higher one.
func (c *Client) IsEditor(ctx context.Context) (bool, error) {
	authHeaders, err := auth.GetHeadersFromContext(ctx)
	if err != nil {
		return false, err
	}

	u, err := c.getAuthUser(ctx, authHeaders)
	if err != nil {
		return false, err
	}

	return u.role >= editor, nil
}

var emptyUser = authUser{
	role:   none,
	userID: 0,
}

// getAuthUser returns grafanaAdmin if currently authenticated user is a Grafana (super) admin.
// Otherwise, it returns a role in the default organization (with ID 1).
// Ctx is used only for cancelation.
func (c *Client) getAuthUser(ctx context.Context, authHeaders http.Header) (authUser, error) {
	// Check if API Key or Service Token is authorized.
	token := auth.GetTokenFromHeaders(authHeaders)
	if token != "" {
		role, err := c.getRoleForServiceToken(ctx, token)
		if err != nil {
			return emptyUser, err
		}

		return authUser{
			role:   role,
			userID: 0,
		}, nil
	}

	// https://grafana.com/docs/http_api/user/#actual-user - works only with Basic Auth
	var m map[string]any
	err := c.do(ctx, http.MethodGet, "/api/user", "", authHeaders, nil, &m)
	if err != nil {
		return emptyUser, err
	}

	id, _ := m["id"].(float64)
	userID := int(id)
	if a, _ := m["isGrafanaAdmin"].(bool); a {
		return authUser{
			role:   grafanaAdmin,
			userID: userID,
		}, nil
	}

	// works only with Basic auth
	var s []any
	err = c.do(ctx, http.MethodGet, "/api/user/orgs", "", authHeaders, nil, &s)
	if err != nil {
		return authUser{
			role:   none,
			userID: userID,
		}, err
	}

	for _, el := range s {
		m, _ := el.(map[string]any)
		if m == nil {
			continue
		}

		// check only default organization (with ID 1)
		if id, _ := m["orgId"].(float64); id == 1 {
			role, _ := m["role"].(string)
			return authUser{
				role:   c.convertRole(role),
				userID: userID,
			}, nil
		}
	}

	return authUser{
		role:   none,
		userID: userID,
	}, nil
}

// rotateSessionToken calls the Grafana session token rotation endpoint with the
// session cookie from authHeaders. Grafana rejects tokens older than the rotation
// interval until a client rotates them explicitly. It returns the Set-Cookie
// headers carrying the rotated token; they may be empty if a concurrent request
// has already rotated it.
func (c *Client) rotateSessionToken(ctx context.Context, authHeaders http.Header) ([]string, error) {
	u := url.URL{
		Scheme: "http",
		Host:   c.addr,
		Path:   "/api/user/auth-tokens/rotate",
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create http request: %w", err)
	}
	req.Header.Set("Cookie", authHeaders.Get("Cookie"))

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to execute http request: %w", err)
	}
	defer resp.Body.Close() //nolint:gosec,errcheck,nolintlint

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read http response body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		cErr := &clientError{
			Method: req.Method,
			URL:    req.URL.String(),
			Code:   resp.StatusCode,
			Body:   string(b),
		}
		// add ErrorMessage
		_ = json.Unmarshal(b, cErr)
		return nil, cErr
	}

	return resp.Header.Values("Set-Cookie"), nil
}

func (c *Client) convertRole(role string) role {
	switch role {
	case "Viewer":
		return viewer
	case "Editor":
		return editor
	case "Admin":
		return admin
	default:
		return none
	}
}

// errServiceTokenRejected marks Grafana's answer to a service token it did not authenticate.
var errServiceTokenRejected = errors.New("service token rejected")

func (c *Client) getRoleForServiceToken(ctx context.Context, token string) (role, error) {
	header := http.Header{}
	header.Add("Authorization", "Bearer "+token)

	var k map[string]any
	err := c.do(ctx, http.MethodGet, "/api/auth/serviceaccount", "", header, nil, &k)
	if err != nil {
		// The route has no sign-in middleware, so a token Grafana rejects gets 400 rather than 401, see PMM-15692.
		cErr, ok := errors.AsType[*clientError](err)
		if ok && cErr.Code == http.StatusBadRequest {
			return none, fmt.Errorf("%w: %w", errServiceTokenRejected, err)
		}
		return none, err
	}

	if id, _ := k["orgId"].(float64); id != 1 {
		return none, nil
	}

	role, _ := k["role"].(string)
	return c.convertRole(role), nil
}

type serviceAccountSearch struct {
	TotalCount      int              `json:"totalCount"`
	ServiceAccounts []serviceAccount `json:"serviceAccounts"`
}

func (c *Client) getServiceAccountIDFromName(ctx context.Context, nodeName string, authHeaders http.Header) (int, error) {
	var res serviceAccountSearch
	serviceAccountName := grafana.SanitizeSAName(fmt.Sprintf("%s-%s", pmmServiceAccountName, nodeName))
	query := url.Values{"query": []string{serviceAccountName}}.Encode()
	err := c.do(ctx, http.MethodGet, "/api/serviceaccounts/search", query, authHeaders, nil, &res)
	if err != nil {
		return 0, err
	}
	for _, serviceAccount := range res.ServiceAccounts {
		if serviceAccount.Name != serviceAccountName {
			continue
		}
		return serviceAccount.ID, nil
	}

	return 0, fmt.Errorf("%w: %s", services.ErrServiceAccountNotFound, serviceAccountName)
}

func (c *Client) getNotPMMAgentTokenCountForServiceAccount(ctx context.Context, nodeName string) (int, error) {
	authHeaders, err := auth.GetHeadersFromContext(ctx)
	if err != nil {
		return 0, err
	}

	serviceAccountID, err := c.getServiceAccountIDFromName(ctx, nodeName, authHeaders)
	if err != nil {
		return 0, err
	}

	var tokens []serviceToken
	err = c.do(ctx, http.MethodGet, fmt.Sprintf("/api/serviceaccounts/%d/tokens", serviceAccountID), "", authHeaders, nil, &tokens)
	if err != nil {
		return 0, err
	}

	count := 0
	for _, token := range tokens {
		if !isPMMAgentToken(token) {
			count++
		}
	}

	return count, nil
}

// isPMMAgentToken reports whether the registration of a pmm-agent created the token, under the name its Node had then.
func isPMMAgentToken(token serviceToken) bool {
	return strings.HasPrefix(token.Name, pmmServiceTokenName+"-")
}

func (c *Client) testCreateUser(ctx context.Context, login string, role role, authHeaders http.Header) (int, error) {
	// https://grafana.com/docs/http_api/admin/#global-users
	b, err := json.Marshal(map[string]string{
		"name":     login,
		"email":    login + "@percona.invalid",
		"login":    login,
		"password": login,
	})
	if err != nil {
		return 0, fmt.Errorf("failed to marshal a new user request body: %w", err)
	}
	var m map[string]any
	err = c.do(ctx, "POST", "/api/admin/users", "", authHeaders, b, &m)
	if err != nil {
		return 0, err
	}
	userID := int(m["id"].(float64)) //nolint:forcetypeassert

	// settings in grafana.ini should make a viewer by default
	if role < editor {
		return userID, nil
	}

	// https://grafana.com/docs/http_api/org/#updates-the-given-user
	b, err = json.Marshal(map[string]string{
		"role": role.String(),
	})
	if err != nil {
		return 0, fmt.Errorf("failed to marshal a new user role: %w", err)
	}
	err = c.do(ctx, "PATCH", "/api/org/users/"+strconv.Itoa(userID), "", authHeaders, b, nil)
	if err != nil {
		return 0, err
	}
	return userID, nil
}

func (c *Client) testDeleteUser(ctx context.Context, userID int, authHeaders http.Header) error {
	// https://grafana.com/docs/http_api/admin/#delete-global-user
	return c.do(ctx, "DELETE", "/api/admin/users/"+strconv.Itoa(userID), "", authHeaders, nil, nil)
}

// CreateServiceAccount creates service account and token with Admin role.
func (c *Client) CreateServiceAccount(ctx context.Context, nodeName string, reregister bool) (int, string, error) {
	authHeaders, err := auth.GetHeadersFromContext(ctx)
	if err != nil {
		return 0, "", err
	}

	serviceAccountID, err := c.createServiceAccount(ctx, admin, nodeName, reregister, authHeaders)
	if err != nil {
		return 0, "", err
	}

	_, serviceToken, err := c.createServiceToken(ctx, serviceAccountID, nodeName, authHeaders)
	if err != nil {
		return 0, "", err
	}

	return serviceAccountID, serviceToken, nil
}

// DeleteServiceAccount deletes service account by current service token.
func (c *Client) DeleteServiceAccount(ctx context.Context, nodeName string, force bool) (string, error) {
	authHeaders, err := auth.GetHeadersFromContext(ctx)
	if err != nil {
		return "", err
	}

	warning := ""
	serviceAccountID, err := c.getServiceAccountIDFromName(ctx, nodeName, authHeaders)
	if err != nil {
		return warning, err
	}

	customsTokensCount, err := c.getNotPMMAgentTokenCountForServiceAccount(ctx, nodeName)
	if err != nil {
		return warning, err
	}

	if !force && customsTokensCount > 0 {
		warning = "The service account was not deleted, because it holds service tokens pmm-agent did not create."
		err = c.deletePMMAgentServiceToken(ctx, serviceAccountID, authHeaders)
	} else {
		err = c.deleteServiceAccount(ctx, serviceAccountID, authHeaders)
	}
	if err != nil {
		return warning, err
	}

	return warning, err
}

// RenameServiceAccount renames the service account of a Node after the Node.
func (c *Client) RenameServiceAccount(ctx context.Context, nodeName, newNodeName string) error {
	authHeaders, err := auth.GetHeadersFromContext(ctx)
	if err != nil {
		return err
	}

	serviceAccountID, err := c.getServiceAccountIDFromName(ctx, nodeName, authHeaders)
	if err != nil {
		return err
	}

	// Grafana allows two accounts under one name, and removing the Node would then delete either of them.
	newName := grafana.SanitizeSAName(fmt.Sprintf("%s-%s", pmmServiceAccountName, newNodeName))
	_, err = c.getServiceAccountIDFromName(ctx, newNodeName, authHeaders)
	switch {
	case err == nil:
		return fmt.Errorf("%w: %s", services.ErrServiceAccountNameTaken, newName)
	case !errors.Is(err, services.ErrServiceAccountNotFound):
		return err
	}

	return c.setServiceAccountName(ctx, serviceAccountID, newName, authHeaders)
}

// setServiceAccountName changes the name of the service account, but not its login.
func (c *Client) setServiceAccountName(ctx context.Context, serviceAccountID int, name string, authHeaders http.Header) error {
	b, err := json.Marshal(map[string]string{"name": name})
	if err != nil {
		return fmt.Errorf("failed to marshal service account: %w", err)
	}

	return c.do(ctx, http.MethodPatch, fmt.Sprintf("/api/serviceaccounts/%d", serviceAccountID), "", authHeaders, b, nil)
}

// CreateAlertRule creates Grafana alert rule.
func (c *Client) CreateAlertRule(ctx context.Context, folderUID, groupName, interval string, rule *services.Rule) error {
	authHeaders, err := auth.GetHeadersFromContext(ctx)
	if err != nil {
		return err
	}

	type AlertRuleGroup struct {
		Name     string            `json:"name"`
		Interval string            `json:"interval"`
		Rules    []json.RawMessage `json:"rules"`
	}

	var group AlertRuleGroup
	err = c.do(ctx, http.MethodGet, fmt.Sprintf("/api/ruler/grafana/api/v1/rules/%s/%s", folderUID, groupName), "", authHeaders, nil, &group)
	clientErr := &clientError{}

	switch {
	// Initialize rule group if not present
	case errors.As(err, &clientErr) && clientErr.Code == http.StatusNotFound:
		group.Name = groupName
		group.Rules = []json.RawMessage{}
	case err != nil:
		return err
	}

	b, err := json.Marshal(rule)
	if err != nil {
		return err
	}

	group.Rules = append(group.Rules, b)

	if group.Interval == "" {
		group.Interval = interval
	}

	err = validateDurations(group.Interval, rule.For)
	if err != nil {
		return err
	}

	body, err := json.Marshal(group)
	if err != nil {
		return err
	}

	err = c.do(ctx, "POST", "/api/ruler/grafana/api/v1/rules/"+folderUID, "", authHeaders, body, nil)
	if err != nil {
		cErr, ok := errors.AsType[*clientError](err)
		if ok {
			return status.Error(codes.InvalidArgument, cErr.ErrorMessage)
		}
		return err
	}

	return nil
}

// ListPMMRuleIDs returns the identity label of every Grafana alert rule that carries one,
// which is how PMM-created rules identify themselves.
//
// The label is read rather than the rule's UID because a copied rule gets a new UID while
// keeping the label, so this reports which rules still exist in terms of the identity PMM
// keys its threshold overrides on.
func (c *Client) ListPMMRuleIDs(ctx context.Context) (map[string]struct{}, error) {
	authHeaders, err := auth.GetHeadersFromContext(ctx)
	if err != nil {
		return nil, err
	}

	// The ruler returns every folder's groups keyed by folder title. Only the rule
	// labels matter here, so the rest of the payload is left unmodelled.
	type rulerRule struct {
		Labels map[string]string `json:"labels"`
	}

	type rulerGroup struct {
		Rules []rulerRule `json:"rules"`
	}

	// Pinned to PMM's org: the ruler otherwise answers for the caller's current org, and
	// the sweep would reap every row whose rule lives in the org it did not see.
	headers := authHeaders.Clone()
	headers.Set("X-Grafana-Org-Id", pmmOrgID)

	var folders map[string][]rulerGroup

	err = c.do(ctx, http.MethodGet, "/api/ruler/grafana/api/v1/rules", "", headers, nil, &folders)
	if err != nil {
		return nil, err
	}

	// do skips decoding an empty body, which must not read as "no rules": the sweep
	// deletes whatever this omits.
	if folders == nil {
		return nil, errors.New("empty ruler response")
	}

	ids := make(map[string]struct{})
	for _, groups := range folders {
		for _, group := range groups {
			for _, rule := range group.Rules {
				id := rule.Labels[services.PMMRuleIDLabel]
				if id != "" {
					ids[id] = struct{}{}
				}
			}
		}
	}

	return ids, nil
}

func validateDurations(intervalD, forD string) error {
	i, err := time.ParseDuration(intervalD)
	if err != nil {
		return err
	}

	f, err := time.ParseDuration(forD)
	if err != nil {
		return err
	}

	if f < i {
		return status.Errorf(codes.InvalidArgument, "Duration (%s) can't be shorter than evaluation interval for the given group (%s).", forD, intervalD)
	}

	return nil
}

// GetDatasourceUIDByName returns grafana datasource UID.
func (c *Client) GetDatasourceUIDByName(ctx context.Context, name string) (string, error) {
	grafanaClient, err := c.createGrafanaClient(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to create grafana client: %w", err)
	}

	resp, err := grafanaClient.Datasources.GetDataSourceByName(name)
	if err != nil {
		return "", fmt.Errorf("failed to get datasource %s: %w", name, err)
	}
	return resp.Payload.UID, nil
}

// CreateFolder creates grafana folder.
func (c *Client) CreateFolder(ctx context.Context, title string) (*models.Folder, error) {
	grafanaClient, err := c.createGrafanaClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to create grafana client: %w", err)
	}

	resp, err := grafanaClient.Folders.CreateFolder(&models.CreateFolderCommand{Title: title})
	if err != nil {
		return nil, fmt.Errorf("failed to create folder: %w", err)
	}

	return resp.Payload, nil
}

// DeleteFolder deletes grafana folder.
func (c *Client) DeleteFolder(ctx context.Context, id string, force bool) error {
	grafanaClient, err := c.createGrafanaClient(ctx)
	if err != nil {
		return fmt.Errorf("failed to create grafana client: %w", err)
	}

	params := folders.NewDeleteFolderParams().WithFolderUID(id).WithForceDeleteRules(&force)

	_, err = grafanaClient.Folders.DeleteFolder(params)
	if err != nil {
		return fmt.Errorf("failed to delete folder: %w", err)
	}

	return nil
}

// GetFolderByUID returns folder with given UID.
func (c *Client) GetFolderByUID(ctx context.Context, uid string) (*models.Folder, error) {
	grafanaClient, err := c.createGrafanaClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to create grafana client: %w", err)
	}

	resp, err := grafanaClient.Folders.GetFolderByUID(uid)
	if err != nil {
		return nil, fmt.Errorf("failed to find folder: %w", err)
	}

	return resp.Payload, nil
}

func (c *Client) createGrafanaClient(ctx context.Context) (*client.GrafanaHTTPAPI, error) {
	authHeaders, err := auth.GetHeadersFromContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get auth headers from incoming context: %w", err)
	}

	headers := make(map[string]string, len(authHeaders))
	for k := range authHeaders {
		headers[k] = authHeaders.Get(k)
	}

	cfg := client.DefaultTransportConfig()
	cfg.Host = c.addr
	cfg.Schemes = []string{"http"}
	cfg.HTTPHeaders = headers

	return client.NewHTTPClientWithConfig(nil, cfg), nil
}

type serviceAccount struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Role  string `json:"role"`
	Force bool   `json:"force"`
}
type serviceToken struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

func (c *Client) createServiceAccount(ctx context.Context, role role, nodeName string, reregister bool, authHeaders http.Header) (int, error) {
	if role == none {
		return 0, errors.New("you cannot create service account with empty role")
	}

	// A Node registered again keeps its account, and a Node whose failed registration left one behind takes it over.
	serviceAccountID, err := c.getServiceAccountIDFromName(ctx, nodeName, authHeaders)
	if errors.Is(err, services.ErrServiceAccountNotFound) {
		serviceAccountID, err = c.newServiceAccount(ctx, role, nodeName, reregister, authHeaders)
	}
	if err != nil {
		return 0, err
	}

	// orgId is ignored during creating service account and default is -1, so it is set to 1. An account
	// kept gets its role and is enabled again, as a registration with force did before.
	b, err := json.Marshal(map[string]any{"orgId": 1, "role": role.String(), "isDisabled": false})
	if err != nil {
		return 0, fmt.Errorf("failed to marshal service account: %w", err)
	}

	var m map[string]any
	err = c.do(ctx, "PATCH", fmt.Sprintf("/api/serviceaccounts/%d", serviceAccountID), "", authHeaders, b, &m)
	if err != nil {
		return 0, err
	}

	return serviceAccountID, nil
}

// newServiceAccount creates the service account of a Node which has none.
func (c *Client) newServiceAccount(ctx context.Context, role role, nodeName string, reregister bool, authHeaders http.Header) (int, error) {
	serviceAccountName := fmt.Sprintf("%s-%s", pmmServiceAccountName, nodeName)
	serviceAccountID, err := c.postServiceAccount(ctx, serviceAccount{Name: serviceAccountName, Role: role.String(), Force: reregister}, authHeaders)
	if !refusedByGrafana(err) {
		return serviceAccountID, err
	}

	// An account renamed with its Node keeps the login Grafana derived from its old name, so this account is
	// created under a name of its own, for a login of its own, and then takes the name of this Node.
	serviceAccountID, retryErr := c.postServiceAccount(ctx, serviceAccount{Name: serviceAccountName + "-" + uuid.NewString(), Role: role.String()}, authHeaders)
	if retryErr != nil {
		return 0, errors.Join(err, retryErr)
	}

	err = c.setServiceAccountName(ctx, serviceAccountID, grafana.SanitizeSAName(serviceAccountName), authHeaders)
	if err != nil {
		// An account that kept the name it was created under would be found by no Node.
		deleteErr := c.deleteServiceAccount(ctx, serviceAccountID, authHeaders)
		return 0, errors.Join(err, deleteErr)
	}

	return serviceAccountID, nil
}

// postServiceAccount creates a service account and returns its ID.
func (c *Client) postServiceAccount(ctx context.Context, sa serviceAccount, authHeaders http.Header) (int, error) {
	b, err := json.Marshal(sa)
	if err != nil {
		return 0, fmt.Errorf("failed to marshal service account: %w", err)
	}

	var m map[string]any
	err = c.do(ctx, "POST", "/api/serviceaccounts", "", authHeaders, b, &m)
	if err != nil {
		return 0, err
	}

	return int(m["id"].(float64)), nil //nolint:forcetypeassert
}

func (c *Client) createServiceToken(ctx context.Context, serviceAccountID int, nodeName string, authHeaders http.Header) (int, string, error) {
	serviceTokenName := fmt.Sprintf("%s-%s", pmmServiceTokenName, nodeName)
	exists, err := c.serviceTokenExists(ctx, serviceAccountID, authHeaders)
	if err != nil {
		return 0, "", err
	}
	// The token this replaces belongs to a registration being replaced, of a Node registered again or of
	// an account taken over, so it is revoked rather than left valid next to the new one.
	if exists {
		err = c.deletePMMAgentServiceToken(ctx, serviceAccountID, authHeaders)
		if err != nil {
			return 0, "", err
		}
	}

	serviceTokenID, serviceTokenKey, err := c.postServiceToken(ctx, serviceAccountID, serviceTokenName, authHeaders)
	if !refusedByGrafana(err) {
		return serviceTokenID, serviceTokenKey, err
	}

	// Grafana keeps token names unique in the organization, and the token of a Node renamed since it
	// registered keeps the name it got then. A name of its own keeps the prefix of pmm-agent tokens.
	serviceTokenID, serviceTokenKey, retryErr := c.postServiceToken(ctx, serviceAccountID, serviceTokenName+"-"+uuid.NewString(), authHeaders)
	if retryErr != nil {
		return 0, "", err
	}

	return serviceTokenID, serviceTokenKey, nil
}

// postServiceToken creates a service token of the account and returns its ID and key.
func (c *Client) postServiceToken(ctx context.Context, serviceAccountID int, name string, authHeaders http.Header) (int, string, error) {
	b, err := json.Marshal(serviceToken{Name: name, Role: admin.String()})
	if err != nil {
		return 0, "", fmt.Errorf("failed to marshal service token: %w", err)
	}

	var m map[string]any
	err = c.do(ctx, "POST", fmt.Sprintf("/api/serviceaccounts/%d/tokens", serviceAccountID), "", authHeaders, b, &m)
	if err != nil {
		return 0, "", err
	}

	return int(m["id"].(float64)), m["key"].(string), nil //nolint:forcetypeassert
}

// refusedByGrafana reports whether Grafana answered the request with a client error, such as a name another account or token has.
func refusedByGrafana(err error) bool {
	var cErr *clientError
	return errors.As(err, &cErr) && cErr.Code < http.StatusInternalServerError
}

func (c *Client) serviceTokenExists(ctx context.Context, serviceAccountID int, authHeaders http.Header) (bool, error) {
	var tokens []serviceToken
	err := c.do(ctx, "GET", fmt.Sprintf("/api/serviceaccounts/%d/tokens", serviceAccountID), "", authHeaders, nil, &tokens)
	if err != nil {
		return false, err
	}

	return slices.ContainsFunc(tokens, isPMMAgentToken), nil
}

func (c *Client) deletePMMAgentServiceToken(ctx context.Context, serviceAccountID int, authHeaders http.Header) error {
	var tokens []serviceToken
	err := c.do(ctx, "GET", fmt.Sprintf("/api/serviceaccounts/%d/tokens", serviceAccountID), "", authHeaders, nil, &tokens)
	if err != nil {
		return err
	}

	for _, token := range tokens {
		if isPMMAgentToken(token) {
			err := c.do(ctx, "DELETE", fmt.Sprintf("/api/serviceaccounts/%d/tokens/%d", serviceAccountID, token.ID), "", authHeaders, nil, nil)
			if err != nil {
				return err
			}

			return nil
		}
	}

	return nil
}

func (c *Client) deleteServiceAccount(ctx context.Context, serviceAccountID int, authHeaders http.Header) error {
	return c.do(ctx, "DELETE", fmt.Sprintf("/api/serviceaccounts/%d", serviceAccountID), "", authHeaders, nil, nil)
}

// Annotation contains grafana annotation response.
type annotation struct {
	Time time.Time `json:"-"`
	Tags []string  `json:"tags,omitempty"`
	Text string    `json:"text,omitempty"`

	TimeInt int64 `json:"time,omitempty"`
}

// encode annotation before sending request.
func (a *annotation) encode() {
	var t int64
	if !a.Time.IsZero() {
		t = a.Time.UnixNano() / int64(time.Millisecond)
	}
	a.TimeInt = t
}

// decode annotation after receiving response.
func (a *annotation) decode() {
	var t time.Time
	if a.TimeInt != 0 {
		t = time.Unix(0, a.TimeInt*int64(time.Millisecond))
	}
	a.Time = t
}

// CreateAnnotation creates annotation with given text and tags ("pmm_annotation" is added automatically)
// and returns Grafana's response text which is typically "Annotation added" or "Failed to save annotation".
func (c *Client) CreateAnnotation(ctx context.Context, tags []string, from time.Time, text, authorization string) (string, error) {
	// http://docs.grafana.org/http_api/annotations/#create-annotation
	request := &annotation{
		Tags: tags,
		Text: text,
		Time: from,
	}
	request.encode()

	b, err := json.Marshal(request)
	if err != nil {
		return "", fmt.Errorf("failed to marshal request: %w", err)
	}

	headers := make(http.Header)
	headers.Add("Authorization", authorization)

	var response struct {
		Message string `json:"message"`
	}

	err = c.do(ctx, "POST", "/api/annotations", "", headers, b, &response)
	if err != nil {
		return "", fmt.Errorf("failed to create annotation: %w", err)
	}

	return response.Message, nil
}

func (c *Client) findAnnotations(ctx context.Context, from, to time.Time, authorization string) ([]annotation, error) {
	// http://docs.grafana.org/http_api/annotations/#find-annotations

	headers := make(http.Header)
	headers.Add("Authorization", authorization)

	params := url.Values{
		"from": []string{strconv.FormatInt(from.UnixNano()/int64(time.Millisecond), 10)},
		"to":   []string{strconv.FormatInt(to.UnixNano()/int64(time.Millisecond), 10)},
	}.Encode()

	var response []annotation
	err := c.do(ctx, http.MethodGet, "/api/annotations", params, headers, nil, &response)
	if err != nil {
		return nil, err
	}

	for i, r := range response {
		r.decode()
		response[i] = r
	}
	return response, nil
}

type grafanaHealthResponse struct {
	Commit   string `json:"commit"`
	Database string `json:"database"`
	Version  string `json:"version"`
}

// IsReady calls Grafana API to check its status.
func (c *Client) IsReady(ctx context.Context) error {
	var status grafanaHealthResponse
	err := c.do(ctx, http.MethodGet, "/api/health", "", nil, nil, &status)
	if err != nil {
		return fmt.Errorf("grafana health check failed: %w", err)
	}

	if strings.ToLower(status.Database) != "ok" {
		return fmt.Errorf("grafana health check failure: database status is %s", status.Database)
	}

	return nil
}

// check interfaces.
var (
	_ prom.Collector = (*Client)(nil)
	_ error          = (*clientError)(nil)
	_ fmt.Stringer   = role(0)
)
