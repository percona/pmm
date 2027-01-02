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

package otel

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/percona/pmm/managed/services/otel/oteltest"
)

// Tests named TestContract run the shipped collector against a real ClickHouse, see .github/workflows/otelcol.yml.

// record is a log record as a sender puts it into a request.
type record struct {
	body       any
	time       time.Time
	observed   time.Time
	eventName  string
	attributes map[string]any
	resource   map[string]any
}

func now(body any) record {
	return record{body: body, time: time.Now()}
}

// anyValue returns v as OTLP JSON writes it.
func anyValue(v any) map[string]any {
	switch v := v.(type) {
	case string:
		return map[string]any{"stringValue": v}
	case []byte:
		return map[string]any{"bytesValue": v}
	case bool:
		return map[string]any{"boolValue": v}
	case float64:
		return map[string]any{"intValue": strconv.FormatInt(int64(v), 10)}
	case []any:
		values := make([]any, len(v))
		for i, e := range v {
			values[i] = anyValue(e)
		}
		return map[string]any{"arrayValue": map[string]any{"values": values}}
	case map[string]any:
		return map[string]any{"kvlistValue": map[string]any{"values": keyValues(v)}}
	default:
		panic(fmt.Sprintf("unexpected type %T", v))
	}
}

func keyValues(m map[string]any) []any {
	res := make([]any, 0, len(m))
	for k, v := range m {
		res = append(res, map[string]any{"key": k, "value": anyValue(v)})
	}
	return res
}

func requestBody(t *testing.T, records ...record) []byte {
	t.Helper()

	resourceLogs := make([]any, len(records))
	for i, r := range records {
		lr := map[string]any{"body": anyValue(r.body), "attributes": keyValues(r.attributes), "eventName": r.eventName}
		if !r.time.IsZero() {
			lr["timeUnixNano"] = strconv.FormatInt(r.time.UnixNano(), 10)
		}
		if !r.observed.IsZero() {
			lr["observedTimeUnixNano"] = strconv.FormatInt(r.observed.UnixNano(), 10)
		}
		resourceLogs[i] = map[string]any{
			"resource":  map[string]any{"attributes": keyValues(r.resource)},
			"scopeLogs": []any{map[string]any{"logRecords": []any{lr}}},
		}
	}
	b, err := json.Marshal(map[string]any{"resourceLogs": resourceLogs})
	require.NoError(t, err)
	return b
}

// post sends a request to the collector and returns the status code.
func (c *collector) post(t *testing.T, body []byte, header http.Header) int {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+c.params.ReceiverEndpoint+"/v1/logs", bytes.NewReader(body))
	require.NoError(t, err)
	req.Header = header.Clone()
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	if req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	// The collector closes an idle connection after a minute. A POST that reuses it just then fails with EOF.
	req.Close = true
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	_, err = io.Copy(io.Discard, resp.Body)
	require.NoError(t, err)
	return resp.StatusCode
}

func (c *collector) postLogs(t *testing.T, records ...record) int {
	t.Helper()

	return c.post(t, requestBody(t, records...), nil)
}

type collector struct {
	params ServerConfigParams
	cmd    *exec.Cmd
	done   chan struct{}
}

// contractParams returns the params of a collector that writes into db as its writer.
func contractParams(t *testing.T, db *oteltest.ContractDB) ServerConfigParams {
	t.Helper()

	u, err := url.Parse(db.WriterDSN)
	require.NoError(t, err)
	password, _ := u.User.Password()
	return ServerConfigParams{
		ClickHouseAddr:    u.Host,
		Database:          db.Database,
		Username:          u.User.Username(),
		Password:          password,
		QueueDir:          t.TempDir(),
		QueueBytes:        1 << 30,
		LogsRetentionDays: 7,
	}
}

// startCollector runs the collector on free ports and waits until it takes requests.
func startCollector(t *testing.T, params ServerConfigParams) *collector {
	t.Helper()

	binary := os.Getenv("PMM_OTEL_CONTRACT_BINARY")
	if binary == "" {
		t.Skip("PMM_OTEL_CONTRACT_BINARY is not set")
	}

	params.ReceiverEndpoint, params.TelemetryEndpoint = freeAddr(t), freeAddr(t)
	cfg, err := ServerCollectorConfig(params)
	require.NoError(t, err)
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(configPath, cfg, 0o600))

	var output bytes.Buffer
	// Not bound to the context of the test: canceling it would kill the collector where the test asks it to stop.
	cmd := exec.Command(binary, "--config="+configPath) //nolint:noctx
	cmd.Stdout, cmd.Stderr = &output, &output
	require.NoError(t, cmd.Start())
	c := &collector{params: params, cmd: cmd, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(c.done)
	}()
	t.Cleanup(func() {
		c.stop(t)
		if t.Failed() {
			b := output.Bytes()
			t.Logf("Collector output:\n%s", b[max(0, len(b)-8000):])
		}
	})

	require.Eventually(t, func() bool {
		return dial(t, params.ReceiverEndpoint) == nil
	}, 30*time.Second, 100*time.Millisecond, "the collector doesn't listen")
	return c
}

// stop stops the collector as supervisord does.
func (c *collector) stop(t *testing.T) {
	t.Helper()

	_ = c.cmd.Process.Signal(syscall.SIGINT)
	select {
	case <-c.done:
	case <-time.After(30 * time.Second):
		_ = c.cmd.Process.Kill()
		<-c.done
		t.Error("the collector doesn't stop")
	}
}

func (c *collector) kill() {
	_ = c.cmd.Process.Kill()
	<-c.done
}

func dial(t *testing.T, addr string) error {
	t.Helper()

	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		return err
	}
	return conn.Close()
}

// lastPort is the last port that freeAddr tried. Linux uses the ports from 32768 on for outgoing connections, which could
// take a free one before a collector does.
var lastPort atomic.Int32

func freeAddr(t *testing.T) string {
	t.Helper()

	for {
		port := 20000 + lastPort.Add(1)
		require.Less(t, port, int32(32768), "no free port")
		addr := fmt.Sprintf("127.0.0.1:%d", port)
		l, err := net.Listen("tcp", addr) //nolint:noctx
		if err == nil {
			require.NoError(t, l.Close())
			return addr
		}
	}
}

// proxy stands between the collector and ClickHouse, so that a test can take ClickHouse away.
type proxy struct {
	addr, target string

	m        sync.Mutex
	listener net.Listener
	conns    []net.Conn
}

// newProxy returns an open proxy for the ClickHouse at target.
func newProxy(t *testing.T, target string) *proxy {
	t.Helper()

	p := &proxy{addr: freeAddr(t), target: target}
	p.open(t)
	t.Cleanup(p.close)
	return p
}

func (p *proxy) open(t *testing.T) {
	t.Helper()

	l, err := net.Listen("tcp", p.addr) //nolint:noctx
	require.NoError(t, err)
	p.m.Lock()
	p.listener = l
	p.m.Unlock()
	go func() {
		for {
			client, err := l.Accept()
			if err != nil {
				return
			}
			server, err := net.Dial("tcp", p.target) //nolint:noctx
			if err != nil {
				_ = client.Close()
				continue
			}
			p.m.Lock()
			p.conns = append(p.conns, client, server)
			p.m.Unlock()
			forward := func(dst, src net.Conn) {
				_, _ = io.Copy(dst, src)
				_ = dst.Close()
			}
			go forward(client, server)
			go forward(server, client)
		}
	}()
}

func (p *proxy) close() {
	p.m.Lock()
	defer p.m.Unlock()
	_ = p.listener.Close()
	for _, c := range p.conns {
		_ = c.Close()
	}
	p.conns = nil
}

// strs returns the values of a query with one text column.
func strs(t *testing.T, db *oteltest.ContractDB, query string, args ...any) []string {
	t.Helper()

	rows, err := db.Admin.QueryContext(t.Context(), query, args...)
	require.NoError(t, err)
	defer rows.Close()
	var res []string
	for rows.Next() {
		var s string
		require.NoError(t, rows.Scan(&s))
		res = append(res, s)
	}
	require.NoError(t, rows.Err())
	return res
}

// storedBodies returns the distinct texts that match.
func storedBodies(t *testing.T, db *oteltest.ContractDB, like string) []string {
	t.Helper()

	return strs(t, db, "SELECT DISTINCT Body FROM "+db.Database+".logs WHERE Body LIKE ?", like)
}

// requireStored waits until all bodies are stored.
func requireStored(t *testing.T, db *oteltest.ContractDB, bodies []string, timeout time.Duration) {
	t.Helper()

	var missing []string
	deadline := time.Now().Add(timeout)
	for {
		stored := make(map[string]struct{})
		for _, b := range storedBodies(t, db, "%") {
			stored[b] = struct{}{}
		}
		missing = missing[:0]
		for _, b := range bodies {
			if _, ok := stored[b]; !ok {
				missing = append(missing, b)
			}
		}
		if len(missing) == 0 {
			return
		}
		require.True(t, time.Now().Before(deadline), "%d of %d records are not stored, such as %s", len(missing), len(bodies), missing[0])
		time.Sleep(500 * time.Millisecond)
	}
}

// postEach sends n records one by one, each of which the collector must accept, and returns their texts.
func postEach(t *testing.T, c *collector, prefix string, n int) []string {
	t.Helper()

	bodies := make([]string, n)
	for i := range bodies {
		bodies[i] = fmt.Sprintf("%s-%d", prefix, i)
		require.Equal(t, http.StatusOK, c.postLogs(t, now(bodies[i])))
	}
	return bodies
}

type parsedRecord struct {
	Name           string            `json:"name"`
	Attributes     map[string]any    `json:"attributes"`
	Resource       map[string]any    `json:"resource"`
	Stored         map[string]string `json:"stored"`
	StoredResource map[string]string `json:"stored_resource"`
}

func maskedFields(t *testing.T) []parsedRecord {
	t.Helper()

	b, err := os.ReadFile(filepath.Join("testdata", "masked-fields.json"))
	require.NoError(t, err)
	var res []parsedRecord
	require.NoError(t, json.Unmarshal(b, &res))
	return res
}

// maskLines returns the lines of a list that the masking package is tested with.
func maskLines(t *testing.T, name string) []string {
	t.Helper()

	b, err := os.ReadFile(filepath.Join("..", "..", "utils", "mask", "testdata", name+".txt"))
	require.NoError(t, err)
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

func TestContractMaskAndSchema(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	c := startCollector(t, contractParams(t, db))

	id := "contract-" + uuid.NewString()
	first := now(id + " Authorization: Bearer secret-token-123 password=hunter2 glsa_abc_123 ^anchor$")
	first.eventName = "contract.event"
	first.resource = map[string]any{"pmm.node_id": "n1", "pmm.service_id": "s1"}
	records := []record{
		first,
		// A map and a list as the text.
		{body: map[string]any{"user": "bob", "password": "hunter2"}, time: time.Now()},
		{body: []any{"Authorization: Bearer hunter2", "ok"}, time: time.Now()},
	}
	want := []string{ //nolint:prealloc
		id + " Authorization: [REDACTED]",
		`{"password":"[REDACTED]","user":"bob"}`,
		`["Authorization: [REDACTED]","ok"]`,
	}

	section := func(name string) []string {
		lines := maskLines(t, name)
		for _, line := range lines {
			attributes := map[string]any{"line": line, "section": name}
			records = append(records, record{body: line, time: time.Now(), attributes: attributes, resource: attributes})
		}
		return lines
	}
	mustMask := append(section("must-mask"), section("tokens")...)
	mustKeep := append(section("must-keep"), section("known-gaps")...)
	want = append(want, mustKeep...)

	parsed := maskedFields(t)
	for _, p := range parsed {
		records = append(records, record{body: p.Name, time: time.Now(), attributes: p.Attributes, resource: p.Resource})
		want = append(want, p.Name)
	}

	require.Equal(t, http.StatusOK, c.postLogs(t, records...))
	requireStored(t, db, want, 30*time.Second)
	table := db.Database + ".logs"

	var nodeID, eventName string
	var patternHash, eventID uint64
	require.NoError(t, db.Admin.QueryRowContext(t.Context(),
		"SELECT PmmNodeId, EventName, PatternHash, EventId FROM "+table+" WHERE Body = ?", want[0]).
		Scan(&nodeID, &eventName, &patternHash, &eventID))
	assert.Equal(t, "n1", nodeID)
	assert.Equal(t, "contract.event", eventName)
	assert.NotZero(t, patternHash)
	assert.NotZero(t, eventID)

	var masked int
	var leaks []string
	for _, column := range []string{"Body", "LogAttributes['line']", "ResourceAttributes['line']"} {
		lines := strs(t, db, "SELECT "+column+" FROM "+table+" WHERE LogAttributes['section'] IN ('must-mask', 'tokens')")
		masked += len(lines)
		for _, line := range lines {
			if strings.Contains(line, "hunter2") || !strings.Contains(line, "[REDACTED]") {
				leaks = append(leaks, column+": "+line)
			}
		}
		kept := strs(t, db, "SELECT "+column+" FROM "+table+" WHERE LogAttributes['section'] IN ('must-keep', 'known-gaps')")
		assert.ElementsMatch(t, mustKeep, kept, column)
	}
	assert.Equal(t, 3*len(mustMask), masked)
	assert.Empty(t, leaks)

	for _, p := range parsed {
		for column, stored := range map[string]map[string]string{"LogAttributes": p.Stored, "ResourceAttributes": p.StoredResource} {
			var actual map[string]string
			require.NoError(t, db.Admin.QueryRowContext(t.Context(), "SELECT "+column+" FROM "+table+" WHERE Body = ?", p.Name).Scan(&actual))
			maps.DeleteFunc(actual, func(k, _ string) bool { return strings.HasPrefix(k, "pmm.") })
			if stored == nil {
				stored = map[string]string{}
			}
			assert.Equal(t, stored, actual, "%s of %s", column, p.Name)
		}
	}

	require.ErrorIs(t, dial(t, "127.0.0.1:4317"), syscall.ECONNREFUSED)
}

func TestContractMaskRulesOfTheAdmin(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	params := contractParams(t, db)
	params.MaskNames = []string{"Badge_No"}
	params.MaskPatterns = []string{`EMP-\d{6}$`, "\nCARD-[0-9]+", " a\nb"}
	c := startCollector(t, params)

	id := "contract-" + uuid.NewString()
	require.Equal(t, http.StatusOK, c.postLogs(t,
		record{body: id + " badge_no=4711", time: time.Now()},
		record{body: id + " seen EMP-123456", time: time.Now()},
		record{body: id + " seen EMP-123456 again", time: time.Now()},
		record{body: id + " password=hunter2", time: time.Now()},
		record{body: map[string]any{"badge_no": "4711", "id": id}, time: time.Now()},
		record{body: id + " paid\nCARD-4711 at gate 4", time: time.Now()},
	))
	requireStored(t, db, []string{
		id + " badge_no=[REDACTED]",
		id + " seen [REDACTED]",
		id + " seen EMP-123456 again",
		id + " password=[REDACTED]",
		`{"badge_no":"[REDACTED]","id":"` + id + `"}`,
		id + " paid[REDACTED] at gate 4",
	}, 30*time.Second)
}

// TestContractAttributesOfPMM checks that a rule of an admin doesn't change what the logs are found by.
func TestContractAttributesOfPMM(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	params := contractParams(t, db)
	params.MaskPatterns = []string{`[0-9]{7}`}
	c := startCollector(t, params)

	const node, service = "4f3c1d20-8b1e-4c1a-9d3b-123456789012", "12345678-8b1e-4c1a-9d3b-0123456789ab"
	r := now("a log of a service")
	r.resource = map[string]any{"pmm.node_id": node, "pmm.service_id": service, "pmm.log_source_id": service, "host.id": node}
	r.attributes = map[string]any{"log.file.record_number": "1234567", "n": "1234567"}
	require.Equal(t, http.StatusOK, c.postLogs(t, r))
	requireStored(t, db, []string{"a log of a service"}, 30*time.Second)
	assert.Equal(t, []string{node + " " + service + " " + service + " 1234567 [REDACTED] 4f3c1d20-8b1e-4c1a-9d3b-[REDACTED]89012"}, strs(t, db,
		"SELECT concat(PmmNodeId, ' ', PmmServiceId, ' ', PmmLogSourceId, ' ', toString(RecordNumber), ' ', LogAttributes['n'], ' ', "+
			"ResourceAttributes['host.id']) FROM "+db.Database+".logs"))
}

// TestContractMaskEveryField sends a secret in every field of a request and looks for it in every column.
func TestContractMaskEveryField(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	c := startCollector(t, contractParams(t, db))

	id := "contract-" + uuid.NewString()
	attributes := `{"key":"db.password","value":{"stringValue":"hunter2"}},
		{"key":"map","value":{"kvlistValue":{"values":[{"key":"password","value":{"stringValue":"hunter2"}},{"key":"user","value":{"stringValue":"bob"}}]}}},
		{"key":"list","value":{"arrayValue":{"values":[{"stringValue":"token=hunter2"},{"stringValue":"kept"}]}}},
		{"key":"binary","value":{"bytesValue":"` + base64.StdEncoding.EncodeToString([]byte("token=hunter2")) + `"}},
		{"key":"plain","value":{"stringValue":"kept"}},
		{"key":"text","value":{"stringValue":"Authorization: Bearer hunter2"}}`
	body := fmt.Sprintf(`{"resourceLogs":[{
		"resource":{"attributes":[%[3]s]},"schemaUrl":"https://x/?token=hunter2",
		"scopeLogs":[{
			"scope":{"name":"app password=hunter2","version":"1 password=hunter2","attributes":[%[3]s]},"schemaUrl":"https://y/?token=hunter2",
			"logRecords":[
				{"timeUnixNano":"%[1]d","severityText":"INFO password=hunter2","eventName":"event password=hunter2",
				 "body":{"stringValue":"%[2]s token=hunter2"},"attributes":[%[3]s]}]}]}]}`, time.Now().UnixNano(), id, attributes)
	require.Equal(t, http.StatusOK, c.post(t, []byte(body), nil))
	requireStored(t, db, []string{id + " token=[REDACTED]"}, 30*time.Second)
	table := db.Database + ".logs"

	var scopeName, scopeVersion, severityText, eventName, resourceSchema, scopeSchema string
	var resource, scope, record map[string]string
	require.NoError(t, db.Admin.QueryRowContext(t.Context(), "SELECT ScopeName, ScopeVersion, SeverityText, EventName, ResourceSchemaUrl, "+
		"ScopeSchemaUrl, ResourceAttributes, ScopeAttributes, LogAttributes FROM "+table).
		Scan(&scopeName, &scopeVersion, &severityText, &eventName, &resourceSchema, &scopeSchema, &resource, &scope, &record))
	assert.Equal(t, "app password=[REDACTED]", scopeName)
	assert.Equal(t, "1 password=[REDACTED]", scopeVersion)
	assert.Equal(t, "INFO password=[REDACTED]", severityText)
	assert.Equal(t, "event password=[REDACTED]", eventName)
	assert.Equal(t, "https://x/?token=[REDACTED]", resourceSchema)
	assert.Equal(t, "https://y/?token=[REDACTED]", scopeSchema)
	delete(resource, "pmm.identity_verified")
	for _, actual := range []map[string]string{resource, scope, record} {
		assert.Equal(t, map[string]string{
			"db.password": "[REDACTED]",
			"map":         `{"password":"[REDACTED]","user":"bob"}`,
			"list":        `["token=[REDACTED]","kept"]`,
			"binary":      "token=[REDACTED]",
			"plain":       "kept",
			"text":        "Authorization: [REDACTED]",
		}, actual)
	}

	columns := strs(t, db, "SELECT name FROM system.columns WHERE database = ? AND table = 'logs'", db.Database)
	require.NotEmpty(t, columns)
	for _, column := range columns {
		assert.Equal(t, []string{"0"}, strs(t, db, "SELECT toString(countIf(toString(`"+column+"`) LIKE '%hunter2%')) FROM "+table), column)
	}
}

func TestContractNodeIdentity(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	c := startCollector(t, contractParams(t, db))

	for name, tc := range map[string]struct {
		header string
		sent   map[string]any
		stored map[string]string
	}{
		"same node": {
			"n1",
			map[string]any{"pmm.node_id": "n1"},
			map[string]string{"pmm.node_id": "n1", "pmm.identity_verified": "true"},
		},
		"another node": {
			"n1",
			map[string]any{"pmm.node_id": "n2"},
			map[string]string{"pmm.node_id": "n1", "pmm.sent_node_id": "n2", "pmm.identity_verified": "false"},
		},
		"no node in the record": {
			"n1",
			map[string]any{},
			map[string]string{"pmm.node_id": "n1", "pmm.identity_verified": "true"},
		},
		"no header": {
			"",
			map[string]any{"pmm.node_id": "n1"},
			map[string]string{"pmm.node_id": "n1", "pmm.identity_verified": "false"},
		},
		"sender sets our attributes": {
			"",
			map[string]any{"pmm.node_id": "n1", "pmm.identity_verified": "true", "pmm.token_node_id": "n1", "pmm.sent_node_id": "x"},
			map[string]string{"pmm.node_id": "n1", "pmm.identity_verified": "false"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := now(name)
			r.resource = tc.sent
			header := make(http.Header)
			if tc.header != "" {
				header.Set("X-Pmm-Node-Id", tc.header)
			}
			require.Equal(t, http.StatusOK, c.post(t, requestBody(t, r), header))
			requireStored(t, db, []string{name}, 30*time.Second)

			var stored map[string]string
			require.NoError(t, db.Admin.QueryRowContext(t.Context(),
				"SELECT ResourceAttributes FROM "+db.Database+".logs WHERE Body = ?", name).Scan(&stored))
			assert.Equal(t, tc.stored, stored)
		})
	}
}

func TestContractQueueSurvivesRestart(t *testing.T) {
	t.Parallel()

	testQueueSurvives(t, func(c *collector) { c.stop(t) })
}

func TestContractQueueSurvivesKill(t *testing.T) {
	t.Parallel()

	testQueueSurvives(t, func(c *collector) { c.kill() })
}

// TestContractRemovesFilesOfAKilledCompaction checks that the temporary file of the queue, which can be as large, doesn't stay.
func TestContractRemovesFilesOfAKilledCompaction(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	params := contractParams(t, db)
	left := filepath.Join(params.QueueDir, "tempdb123456")
	require.NoError(t, os.WriteFile(left, make([]byte, 1<<20), 0o600))
	startCollector(t, params)
	assert.NoFileExists(t, left)
	files, err := filepath.Glob(filepath.Join(params.QueueDir, "*"))
	require.NoError(t, err)
	assert.Len(t, files, 1)
}

// testQueueSurvives ends the collector while ClickHouse is away and checks that the next one stores what it accepted.
func testQueueSurvives(t *testing.T, end func(c *collector)) {
	t.Helper()

	db := oteltest.NewContractDB(t)
	params := contractParams(t, db)
	p := newProxy(t, params.ClickHouseAddr)
	params.ClickHouseAddr = p.addr

	c := startCollector(t, params)
	p.close()
	bodies := postEach(t, c, "queue-"+uuid.NewString(), 100)
	end(c)

	startCollector(t, params)
	p.open(t)
	requireStored(t, db, bodies, time.Minute)
}

func TestContractLongOutage(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	params := contractParams(t, db)
	p := newProxy(t, params.ClickHouseAddr)
	params.ClickHouseAddr = p.addr
	c := startCollector(t, params)

	p.close()
	bodies := postEach(t, c, "outage-"+uuid.NewString(), 100)
	for i := range 11 {
		time.Sleep(time.Minute)
		bodies = append(bodies, postEach(t, c, fmt.Sprintf("minute-%d", i), 10)...)
	}
	p.open(t)
	requireStored(t, db, bodies, 2*time.Minute)
}

func TestContractRequestSizeLimit(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	c := startCollector(t, contractParams(t, db))

	post := func(prefix string, size int) int {
		body := requestBody(t, now(prefix+strings.Repeat("a", size)))
		var compressed bytes.Buffer
		w := gzip.NewWriter(&compressed)
		_, err := w.Write(body)
		require.NoError(t, err)
		require.NoError(t, w.Close())
		require.Less(t, compressed.Len(), 1<<20)
		return c.post(t, compressed.Bytes(), http.Header{"Content-Encoding": {"gzip"}})
	}
	assert.Equal(t, http.StatusBadRequest, post("big-", 5<<20))
	assert.Equal(t, http.StatusOK, post("small-", 3<<20))
	require.Eventually(t, func() bool { return len(storedBodies(t, db, "small-%")) == 1 }, 30*time.Second, 500*time.Millisecond)
	assert.Empty(t, storedBodies(t, db, "big-%"))
}

// The collector answers 200 and then drops a record that is larger than a batch can be.
func TestContractLargeRecordIsStored(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	c := startCollector(t, contractParams(t, db))

	// A body that isn't text becomes JSON, which writes each of these characters with 6.
	text := strings.Repeat("\x1b", 1_500_000)
	field := func(num protowire.Number, b []byte) []byte {
		return protowire.AppendBytes(protowire.AppendTag(nil, num, protowire.BytesType), b)
	}
	// KeyValue, KeyValueList and AnyValue of OTLP.
	body := field(6, field(1, append(field(1, []byte("text")), field(2, field(1, []byte(text)))...)))
	logRecord := protowire.AppendFixed64(protowire.AppendTag(nil, 1, protowire.Fixed64Type), uint64(time.Now().UnixNano()))
	logRecord = append(logRecord, field(5, body)...)
	// LogRecord, ScopeLogs and ResourceLogs.
	req := field(1, field(2, field(2, logRecord)))
	require.LessOrEqual(t, len(req), maxRequestBodySize)
	require.Equal(t, http.StatusOK, c.post(t, req, http.Header{"Content-Type": {"application/x-protobuf"}}))
	require.Eventually(t, func() bool {
		return slices.Equal([]string{strconv.Itoa(len(`{"text":""}`) + 6*len(text))}, strs(t, db, "SELECT toString(length(Body)) FROM "+db.Database+".logs"))
	}, 30*time.Second, 500*time.Millisecond)
}

// An SDK sends many records with one resource, so its attributes must be masked once.
func TestContractResourceOfManyRecords(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	c := startCollector(t, contractParams(t, db))

	records := make([]any, 100)
	for i := range records {
		records[i] = map[string]any{"timeUnixNano": strconv.FormatInt(time.Now().UnixNano(), 10), "body": anyValue("line")}
	}
	resource := map[string]any{
		"process.command_line": "curl -H 'Authorization: Bearer hunter2' http://app",
		"app.config":           map[string]any{"password": "hunter2"},
	}
	body, err := json.Marshal(map[string]any{"resourceLogs": []any{map[string]any{
		"resource":  map[string]any{"attributes": keyValues(resource)},
		"scopeLogs": []any{map[string]any{"logRecords": records}},
	}}})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, c.post(t, body, nil))
	require.Eventually(t, func() bool {
		return slices.Equal([]string{"100"}, strs(t, db, "SELECT toString(count()) FROM "+db.Database+".logs"))
	}, 30*time.Second, 500*time.Millisecond)
	assert.Equal(t, []string{"curl -H 'Authorization: [REDACTED]"},
		strs(t, db, "SELECT DISTINCT ResourceAttributes['process.command_line'] FROM "+db.Database+".logs"))
	assert.Equal(t, []string{`{"password":"[REDACTED]"}`},
		strs(t, db, "SELECT DISTINCT ResourceAttributes['app.config'] FROM "+db.Database+".logs"))
}

// An external ClickHouse can know PMM's user before the collector's one.
func TestContractEventNameWhenTheWriterComesLater(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	params := contractParams(t, db)
	db.Exec(t, "ALTER USER "+params.Username+" IDENTIFIED BY 'not-yet'")

	ts := newTestService(t)
	ts.storage = contractStorage(t, db, nil)
	ts.expectSettings(enabledRow)
	ts.expectState("", true)
	ts.supervisord.On("UpdateOtelCollector").Return(nil).Twice()
	var c *collector
	ts.supervisord.On("RestartSupervisedService", mock.Anything, "otel-collector").Return(nil).Once().
		Run(func(mock.Arguments) { c = startCollector(t, params) })
	ts.expectStatus("STOPPED")
	require.ErrorContains(t, ts.UpdateConfiguration(t.Context()), "Authentication failed")
	require.Nil(t, c)

	db.Exec(t, "ALTER USER "+params.Username+" IDENTIFIED BY '"+strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(params.Password)+"'")
	ts.expectSettings(enabledRow)
	ts.expectState("", true)
	require.NoError(t, ts.UpdateConfiguration(t.Context()))
	r := now("writer-" + uuid.NewString())
	r.eventName = "checkout.failed"
	require.Equal(t, http.StatusOK, c.postLogs(t, r))
	require.Eventually(t, func() bool {
		return slices.Equal([]string{"checkout.failed"}, strs(t, db, "SELECT EventName FROM "+db.Database+".logs"))
	}, 30*time.Second, 500*time.Millisecond)
}

func TestContractFullQueueRefuses(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	params := contractParams(t, db)
	params.QueueBytes = 2 << 20
	p := newProxy(t, params.ClickHouseAddr)
	params.ClickHouseAddr = p.addr
	c := startCollector(t, params)
	p.close()

	var accepted []string
	status := http.StatusOK
	for i := 0; i < 2000 && status == http.StatusOK; i++ {
		body := fmt.Sprintf("full-%d-%s", i, strings.Repeat("a", 10<<10))
		status = c.postLogs(t, now(body))
		if status == http.StatusOK {
			accepted = append(accepted, body)
		}
	}
	assert.Contains(t, []int{http.StatusTooManyRequests, http.StatusServiceUnavailable}, status)
	assert.NotEmpty(t, accepted)

	p.open(t)
	requireStored(t, db, accepted, time.Minute)
}

// TestContractOutageFillsTheQueue checks that new logs fit into the queue on disk, and not only into the memory of the
// collector, while ClickHouse is away.
func TestContractOutageFillsTheQueue(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	params := contractParams(t, db)
	// More than the collector may use of the memory.
	params.QueueBytes = 256 << 20
	p := newProxy(t, params.ClickHouseAddr)
	params.ClickHouseAddr = p.addr
	c := startCollector(t, params)
	p.close()

	const perRequest = 300
	// The collector doesn't mask binary data, which makes this test much faster.
	data := bytes.Repeat([]byte("a"), 3000)
	records := make([]record, perRequest)
	var accepted int64
	for i := 0; ; i++ {
		for j := range records {
			records[j] = now(fmt.Appendf(nil, "fill-%d-%d-%s", i, j, data))
		}
		body := requestBody(t, records...)
		status := c.post(t, body, nil)
		for start := time.Now(); status != http.StatusOK && time.Since(start) < 10*time.Second; status = c.post(t, body, nil) {
			// A short peak of the memory is no full queue.
			time.Sleep(500 * time.Millisecond)
		}
		if status != http.StatusOK {
			break
		}
		accepted += perRequest
	}
	assert.Greater(t, accepted*int64(len(data)), params.QueueBytes*9/10)

	p.open(t)
	require.Eventually(t, func() bool {
		return strs(t, db, "SELECT toString(uniqExact(Body)) FROM "+db.Database+".logs")[0] == strconv.FormatInt(accepted, 10)
	}, 2*time.Minute, time.Second)
}

// filterMetric is the number of records that the retention filter dropped.
var filterMetric = regexp.MustCompile(`(?m)^otelcol_processor_filter_logs[._]filtered\S*\{[^}]*filter="?filter/retention"?[^}]*\} (\d+)$`)

func TestContractTimestampWindow(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	c := startCollector(t, contractParams(t, db))

	start := time.Now()
	future, recent, observed := start.AddDate(0, 0, 3), start.AddDate(0, 0, -2), start.Add(-2*time.Hour)
	require.Equal(t, http.StatusOK, c.postLogs(t,
		record{body: "old", time: start.AddDate(0, 0, -400)},
		record{body: "future", time: future},
		record{body: "recent", time: recent, attributes: map[string]any{"pmm.original_timestamp": "1"}},
		record{body: "none", observed: observed},
	))
	requireStored(t, db, []string{"future", "recent", "none"}, 30*time.Second)
	assert.Empty(t, storedBodies(t, db, "old"))

	stored := func(body string) (time.Time, string) {
		var ts time.Time
		var original string
		require.NoError(t, db.Admin.QueryRowContext(t.Context(),
			"SELECT Timestamp, LogAttributes['pmm.original_timestamp'] FROM "+db.Database+".logs WHERE Body = ?", body).Scan(&ts, &original))
		return ts, original
	}
	ts, original := stored("future")
	assert.WithinDuration(t, time.Now(), ts, 5*time.Minute)
	assert.Equal(t, strconv.FormatInt(future.UnixNano(), 10), original)
	ts, original = stored("recent")
	assert.Equal(t, recent.UnixNano(), ts.UnixNano())
	assert.Empty(t, original)
	ts, original = stored("none")
	assert.Equal(t, observed.UnixNano(), ts.UnixNano())
	assert.Empty(t, original)

	resp, err := http.Get("http://" + c.params.TelemetryEndpoint + "/metrics") //nolint:noctx
	require.NoError(t, err)
	defer resp.Body.Close()
	metrics, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	m := filterMetric.FindSubmatch(metrics)
	require.NotNil(t, m, "no metric of the retention filter in:\n%s", metrics)
	assert.Equal(t, "1", string(m[1]))
}

// backfill returns one record for each of the last 150 days.
func backfill() ([]record, []string) {
	records, bodies := make([]record, 150), make([]string, 150)
	for i := range records {
		bodies[i] = fmt.Sprintf("day-%d", i)
		records[i] = record{body: bodies[i], time: time.Now().AddDate(0, 0, -i)}
	}
	return records, bodies
}

func TestContractBackfillAcrossManyDays(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	params := contractParams(t, db)
	params.LogsRetentionDays = 365
	c := startCollector(t, params)

	records, bodies := backfill()
	require.Equal(t, http.StatusOK, c.postLogs(t, records...))
	requireStored(t, db, bodies, 30*time.Second)
	days := strs(t, db, "SELECT DISTINCT toString(toDate(Timestamp)) FROM "+db.Database+".logs")
	assert.Len(t, days, 150)
}

func TestContractRejectedBatchDoesNotBlock(t *testing.T) {
	t.Parallel()

	db := oteltest.NewContractDB(t)
	params := contractParams(t, db)
	params.LogsRetentionDays = 365
	db.Exec(t, "ALTER USER "+params.Username+" SETTINGS PROFILE 'default'")
	c := startCollector(t, params)

	records, bodies := backfill()
	require.Equal(t, http.StatusOK, c.postLogs(t, records...))
	time.Sleep(10 * time.Second)
	requireStored(t, db, postEach(t, c, "today", 10), time.Minute)
	assert.Empty(t, storedBodies(t, db, "day-%"))

	db.Exec(t, "SYSTEM FLUSH LOGS query_log")
	refused := strs(t, db, "SELECT exception FROM system.query_log WHERE user = ? AND query_kind = 'Insert' AND exception != ''", params.Username)
	require.NotEmpty(t, refused)
	assert.Contains(t, refused[0], "TOO_MANY_PARTS")

	db.Exec(t, "ALTER USER "+params.Username+" SETTINGS PROFILE 'otel_writer'")
	requireStored(t, db, bodies, time.Minute)
}
