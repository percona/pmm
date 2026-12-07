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

// Package realtimeanalytics runs built-in Real-Time Analytics Agent for PostgreSQL.
package realtimeanalytics

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/lib/pq"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/sirupsen/logrus"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/percona/pmm/agent/agents"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	rtav1 "github.com/percona/pmm/api/realtimeanalytics/v1"
)

// activityQuery returns the non-idle client sessions, longest-running first, and every session blocking any session.
// Its CTE is named agents.RTAQueryTag so the QAN agents skip it; the tag comes first so it survives
// pg_stat_monitor's pgsm_query_max_len.
//
//   - pg_blocking_pids() is called only for sessions waiting on a heavyweight lock: it takes the lock
//     manager's locks, so calling it for every backend every collect interval would be load of its own.
//   - The second column says whether a row is a listed session; the others are only blockers, which
//     blockingChains needs to follow a chain through idle sessions and background workers.
//   - Blockers are matched to waiters in Go: done here, the match grows with the cube of a lock queue.
//   - pg_locks is read once, and only while a session waits on a lock: each read copies the whole lock table.
//   - query_text_truncated allows for a multibyte character cut short (up to 3 bytes) below track_activity_query_size.
//   - Real-Time Analytics polling queries are left out, this agent's and those of agents of other services
//     on the same server.
//   - Parallel workers are left out; their leader is listed and carries the query and their lock waits:
//     pg_blocking_pids() of a leader covers its whole group, and a worker's wait start counts as the leader's.
//   - query_id (14+) and pg_locks.waitstart (14+) are read through to_jsonb, so one query serves 12 and 13 too.
//   - For sessions idle in transaction the duration is the transaction's, not the last query's.
//   - Without pg_read_all_stats, other users' sessions have a NULL backend_type, so they are left out;
//     Run reports that in the session status.
//   - The whole pg_stat_activity row goes to the raw data, pretty-printed as for MySQL; its columns differ
//     between versions. It is converted before blk is added, which can hold every session queued ahead.
//
//nolint:unqueryvet
const activityQuery = `WITH ` + agents.RTAQueryTag + ` AS (SELECT *, to_jsonb(a) AS j,
  CASE WHEN wait_event_type = 'Lock' OR pid IN (SELECT (to_jsonb(p)->>'leader_pid')::int FROM pg_stat_activity p
    WHERE p.wait_event_type = 'Lock') THEN pg_blocking_pids(pid) END AS blk FROM pg_stat_activity a),
listed AS (SELECT pid, row_number() OVER (ORDER BY CASE WHEN state LIKE 'idle in transaction%' THEN xact_start ELSE query_start END NULLS LAST, pid) AS n
  FROM ` + agents.RTAQueryTag + ` WHERE backend_type = 'client backend' AND state IS DISTINCT FROM 'idle' AND pid <> pg_backend_pid()
    AND query NOT LIKE 'WITH ` + agents.RTAQueryTag + ` AS %'
  ORDER BY n LIMIT 1000),
waits AS (SELECT COALESCE((g.j->>'leader_pid')::int, lk.pid) AS pid, min((to_jsonb(lk)->>'waitstart')::timestamptz) AS since
  FROM pg_locks lk LEFT JOIN ` + agents.RTAQueryTag + ` g ON g.pid = lk.pid
  WHERE NOT lk.granted AND EXISTS (SELECT FROM ` + agents.RTAQueryTag + ` WHERE blk IS NOT NULL) GROUP BY 1)
SELECT w.pid, l.pid IS NOT NULL, CASE WHEN l.pid IS NOT NULL THEN jsonb_pretty(w.j) END,
  COALESCE(w.datname, ''), COALESCE(w.usename, ''), COALESCE(w.application_name, ''),
  COALESCE(w.state, ''), COALESCE(w.backend_type, ''), COALESCE(w.wait_event_type, ''), COALESCE(w.wait_event, ''),
  COALESCE(host(w.client_addr) || ':' || w.client_port, ''), COALESCE(w.query, ''),
  COALESCE(w.j->>'query_id', ''), w.xact_start, w.query_start,
  EXTRACT(EPOCH FROM clock_timestamp() - CASE WHEN w.state LIKE 'idle in transaction%' THEN w.xact_start ELSE w.query_start END),
  EXTRACT(EPOCH FROM clock_timestamp() - w.xact_start),
  COALESCE(octet_length(w.query) >= s.size - 4, false),
  w.blk, EXTRACT(EPOCH FROM clock_timestamp() - wt.since)
FROM ` + agents.RTAQueryTag + ` w LEFT JOIN listed l ON l.pid = w.pid LEFT JOIN waits wt ON wt.pid = w.pid,
  (SELECT setting::int AS size FROM pg_settings WHERE name = 'track_activity_query_size') s
WHERE l.pid IS NOT NULL OR w.pid IN (SELECT unnest(blk) FROM ` + agents.RTAQueryTag + `)
ORDER BY l.n NULLS LAST`

const (
	defaultCollectInterval = 2 * time.Second
	// The LIMIT in activityQuery, as processlistRowLimit is for MySQL.
	sessionLimit = 1000
	// The blocked_by entries of one collection are bounded, as lockGraphRowLimit bounds MySQL's: a session
	// queued on a row lists every session queued ahead of it, so the entries grow with the square of the queue.
	blockerLimit = 5000
	// The pid pg_blocking_pids() gives a prepared transaction holding the lock.
	preparedTransaction = 0
)

// PostgreSQLRTA extracts Real-Time Analytics data (currently running queries) from PostgreSQL.
type PostgreSQLRTA struct {
	db                *sql.DB
	dbInstanceAddress string
	serviceID         string
	serviceName       string
	collectInterval   time.Duration
	l                 *logrus.Entry
	changes           chan agents.Change
	// sessionsTruncated is set while activityQuery hits sessionLimit, so that is logged once per episode.
	sessionsTruncated bool
	// collectFailing is set while activityQuery fails, so that is reported once per episode.
	collectFailing bool
}

// Params represent Agent parameters.
type Params struct {
	DSN             string
	ServiceID       string
	ServiceName     string
	CollectInterval time.Duration
}

// New creates new PostgreSQLRTA agent.
func New(params *Params, l *logrus.Entry) (*PostgreSQLRTA, error) {
	db, err := sql.Open("postgres", params.DSN)
	if err != nil {
		return nil, err
	}
	// a single connection makes pg_backend_pid() exclude all of our own queries
	db.SetMaxOpenConns(1)

	collectInterval := params.CollectInterval
	if collectInterval <= 0 {
		l.Warnf("No collect interval set for Real-Time Analytics, falling back to %s", defaultCollectInterval)
		collectInterval = defaultCollectInterval
	}

	return &PostgreSQLRTA{
		db:                db,
		dbInstanceAddress: instanceAddress(params.DSN),
		serviceID:         params.ServiceID,
		serviceName:       params.ServiceName,
		collectInterval:   collectInterval,
		l:                 l,
		changes:           make(chan agents.Change, 10), //nolint:mnd
	}, nil
}

// Run collects currently running queries and sends them to the channel until ctx is canceled.
func (m *PostgreSQLRTA) Run(ctx context.Context) {
	terminalStatus := inventoryv1.AgentStatus_AGENT_STATUS_DONE
	var terminalMessage string
	defer func() {
		_ = m.db.Close()
		m.changes <- agents.Change{Status: terminalStatus, StatusMessage: terminalMessage}
		close(m.changes)
	}()

	m.changes <- agents.Change{Status: inventoryv1.AgentStatus_AGENT_STATUS_STARTING}

	// Bounded as probe is, so a server that stops answering fails the start instead of leaving it STARTING.
	var canReadAllStats bool
	roleCtx, cancel := context.WithTimeout(ctx, m.collectInterval)
	err := m.db.QueryRowContext(roleCtx, "SELECT pg_has_role('pg_read_all_stats', 'USAGE')").Scan(&canReadAllStats)
	cancel()
	if err != nil {
		if ctx.Err() == nil {
			m.l.Errorf("Can't run Real-Time Analytics agent, reason: %v", err)
			terminalStatus = inventoryv1.AgentStatus_AGENT_STATUS_INITIALIZATION_ERROR
			terminalMessage = fmt.Sprintf("Cannot connect to PostgreSQL: %v", err)
		}
		return
	}

	err = m.probe(ctx)
	if err != nil {
		if ctx.Err() == nil {
			m.l.Errorf("Can't run Real-Time Analytics agent, reason: %v", err)
			terminalStatus = inventoryv1.AgentStatus_AGENT_STATUS_INITIALIZATION_ERROR
			terminalMessage = fmt.Sprintf("Cannot run the Real-Time Analytics query on this instance: %v", err)
		}
		return
	}

	var warning string
	if !canReadAllStats {
		warning = "The monitoring user is not a member of pg_read_all_stats, so other users' sessions are not " +
			"shown. Grant it pg_monitor or pg_read_all_stats."
	}
	m.changes <- agents.Change{Status: inventoryv1.AgentStatus_AGENT_STATUS_RUNNING, StatusMessage: warning}

	ticker := time.NewTicker(m.collectInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			m.changes <- agents.Change{Status: inventoryv1.AgentStatus_AGENT_STATUS_STOPPING}
			return
		case <-ticker.C:
			m.collectAndSend(ctx, warning)
		}
	}
}

// collectAndSend sends the collected sessions, and reports WAITING with the reason while collecting fails.
func (m *PostgreSQLRTA) collectAndSend(ctx context.Context, warning string) {
	queries, err := m.collect(ctx)
	if err != nil {
		if m.collectFailing || ctx.Err() != nil {
			return
		}

		m.collectFailing = true
		m.l.Warnf("pg_stat_activity collection failed: %v", err)
		select {
		case <-ctx.Done():
		case m.changes <- agents.Change{
			Status:        inventoryv1.AgentStatus_AGENT_STATUS_WAITING,
			StatusMessage: fmt.Sprintf("Cannot collect sessions from PostgreSQL: %v", err),
		}:
		}
		return
	}

	if m.collectFailing {
		m.collectFailing = false
		m.l.Info("pg_stat_activity collection works again")
		select {
		case <-ctx.Done():
		case m.changes <- agents.Change{Status: inventoryv1.AgentStatus_AGENT_STATUS_RUNNING, StatusMessage: warning}:
		}
	}

	if len(queries) == 0 {
		return
	}

	select {
	case <-ctx.Done():
	case m.changes <- agents.Change{RTAQueriesBucket: queries}:
	}
}

// probe plans and starts activityQuery without fetching a row, so a server that cannot run it fails at startup.
func (m *PostgreSQLRTA) probe(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, m.collectInterval)
	defer cancel()

	rows, err := m.db.QueryContext(ctx, activityQuery+"\nLIMIT 0")
	if err != nil {
		return err
	}
	defer rows.Close() //nolint:errcheck

	return rows.Err()
}

func (m *PostgreSQLRTA) collect(ctx context.Context) ([]*rtav1.QueryData, error) {
	ctx, cancel := context.WithTimeout(ctx, m.collectInterval)
	defer cancel()

	rows, err := m.db.QueryContext(ctx, activityQuery)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("pg_stat_activity did not answer within the collect interval, %s", m.collectInterval)
		}

		return nil, fmt.Errorf("pg_stat_activity not available or permission denied: %w", err)
	}
	defer rows.Close() //nolint:errcheck

	now := timestamppb.Now()
	var res []*rtav1.QueryData
	// blk and blockers hold every row, listed or not, so chains can be followed through all of them.
	blk := make(map[int64][]int64)
	blockers := make(map[int64]*rtav1.BlockingTransaction)
	waited := make(map[int64]*durationpb.Duration)

	for rows.Next() {
		var (
			p                          rtav1.QueryPostgreSQLData
			q                          rtav1.QueryData
			listed                     bool
			rawJSON                    sql.NullString
			backendType                string
			xactStart, qStart          sql.NullTime
			duration, xactAge, waitAge *float64
			blockedBy                  pq.Int64Array
		)

		err = rows.Scan(&p.Pid, &listed, &rawJSON, &p.DatabaseName, &p.Username, &p.ApplicationName,
			&p.State, &backendType, &p.WaitEventType, &p.WaitEvent, &q.ClientAddress, &q.QueryText, &p.QueryId,
			&xactStart, &qStart, &duration, &xactAge, &p.QueryTextTruncated, &blockedBy, &waitAge)
		if err != nil {
			return nil, err
		}

		// Before blockers copies the query, so the query of a blocker is redacted too.
		if redacted := redactPasswords(q.QueryText); redacted != q.QueryText {
			q.QueryText = redacted
			rawJSON.String = rawWithQuery(rawJSON.String, redacted)
		}

		pid := int64(p.Pid)
		blk[pid] = blockedBy
		blockers[pid] = &rtav1.BlockingTransaction{
			BlockingConnId:             pid,
			BlockingQuery:              q.QueryText,
			BlockingCommand:            cmp.Or(p.State, backendType),
			BlockingUsername:           p.Username,
			BlockerTransactionDuration: seconds(xactAge),
			Root:                       len(blockedBy) == 0,
			BlockingQueryTruncated:     p.QueryTextTruncated,
		}
		if !listed {
			continue
		}

		waited[pid] = seconds(waitAge)
		p.BlockedStatus = rtav1.BlockedStatus_BLOCKED_STATUS_NOT_BLOCKED
		if xactStart.Valid {
			p.TransactionStartTime = timestamppb.New(xactStart.Time)
		}
		if qStart.Valid {
			p.QueryStartTime = timestamppb.New(qStart.Time)
		}

		q.QueryRawJson = rawJSON.String
		q.QueryExecutionDuration = seconds(duration)
		q.ServiceId = m.serviceID
		q.ServiceName = m.serviceName
		q.QueryId = strconv.Itoa(int(p.Pid))
		q.QueryCollectTime = now
		p.DbInstanceAddress = m.dbInstanceAddress
		q.Payload = &rtav1.QueryData_PostgresqlPayload{PostgresqlPayload: &p}
		res = append(res, &q)
	}

	err = rows.Err()
	if err != nil {
		return nil, err
	}

	switch truncated := len(res) >= sessionLimit; {
	case truncated && !m.sessionsTruncated:
		m.sessionsTruncated = true
		m.l.Warnf("More than %d sessions are active, so only the %d longest-running are collected", sessionLimit, sessionLimit)
	case !truncated && m.sessionsTruncated:
		m.sessionsTruncated = false
		m.l.Infof("Fewer than %d sessions are active again, so all of them are collected", sessionLimit)
	}

	m.setBlockers(res, blk, blockers, waited)

	return res, nil
}

// setBlockers sets the blocked status and blockers of the listed sessions in res; the maps cover every row of activityQuery.
func (m *PostgreSQLRTA) setBlockers(
	res []*rtav1.QueryData,
	blk map[int64][]int64,
	blockers map[int64]*rtav1.BlockingTransaction,
	waited map[int64]*durationpb.Duration,
) {
	var waiters []int64
	for _, q := range res {
		pid := int64(q.GetPostgresqlPayload().Pid)
		if len(blk[pid]) != 0 {
			waiters = append(waiters, pid)
		}
	}

	chains, complete := blockingChains(blk, waiters, blockerLimit)
	if !complete {
		m.l.Warnf("The lock waits need more than %d blocker entries, so some blocked sessions are shown "+
			"with only the sessions at the head of their chain, or only one of them", blockerLimit)
	}

	for _, q := range res {
		p := q.GetPostgresqlPayload()
		pid := int64(p.Pid)
		if len(blk[pid]) == 0 {
			continue
		}

		// Blocked, but not described within blockerLimit, which only a deadlock cycle without a root can be:
		// as for MySQL, unknown rather than a guess.
		if len(chains[pid]) == 0 {
			p.BlockedStatus = rtav1.BlockedStatus_BLOCKED_STATUS_UNSPECIFIED
			continue
		}

		p.BlockedStatus = rtav1.BlockedStatus_BLOCKED_STATUS_BLOCKED
		for _, b := range chains[pid] {
			blocker, ok := blockers[b]
			if !ok {
				blocker = &rtav1.BlockingTransaction{BlockingConnId: b, Root: true}
				if b == preparedTransaction {
					blocker.BlockingCommand = "prepared transaction"
				}
			}

			blocker = proto.CloneOf(blocker)
			blocker.WaitDuration = waited[pid]
			p.BlockedBy = append(p.BlockedBy, blocker)
		}
	}
}

// instanceAddress returns the host:port, or the socket directory, that a pmm-managed PostgreSQL DSN connects to.
func instanceAddress(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil {
		return ""
	}
	if u.Host != "" {
		return u.Host
	}
	return u.Query().Get("host")
}

// blockingChains returns the sessions each waiter waits for, directly or not, ordered by pid, in at most limit
// entries in all. Every waiter gets its roots first, the sessions holding up the whole chain, or only the first of
// them once all no longer fit, so that it still shows as blocked; then whole chains are filled in the order of
// waiters until one no longer fits. The second result reports whether all of them did.
func blockingChains(blk map[int64][]int64, waiters []int64, limit int) (map[int64][]int64, bool) {
	waitingFor := make(map[int64][]int64)
	for pid, blockers := range blk {
		for _, b := range blockers {
			waitingFor[b] = append(waitingFor[b], pid)
		}
	}

	// Walking back from each root once finds every session's roots without walking every chain.
	roots := make(map[int64][]int64)
	for root := range waitingFor {
		if len(blk[root]) != 0 {
			continue
		}

		seen := map[int64]bool{root: true}
		for queue := []int64{root}; len(queue) != 0; queue = queue[1:] {
			for _, pid := range waitingFor[queue[0]] {
				if !seen[pid] {
					seen[pid] = true
					roots[pid] = append(roots[pid], root)
					queue = append(queue, pid)
				}
			}
		}
	}

	chains := make(map[int64][]int64, len(waiters))
	entries := 0
	complete := true
	for i, w := range waiters {
		slices.Sort(roots[w])
		chain := roots[w]
		// Every later waiter is kept an entry for its first root.
		kept := len(waiters) - i - 1
		if entries+len(chain)+kept > limit {
			complete = false
			chain = chain[:min(len(chain), 1)]
			if entries+len(chain)+kept > limit {
				break
			}
		}

		chains[w] = chain
		entries += len(chain)
	}

	for _, w := range waiters {
		have, ok := chains[w]
		if !ok {
			break
		}

		chain, ok := waitsFor(blk, w, limit-entries+len(have))
		if !ok {
			complete = false
			break
		}

		chains[w] = chain
		entries += len(chain) - len(have)
	}

	return chains, complete
}

// waitsFor returns the sessions pid waits for, directly or not, ordered by pid, or false if there are more than limit.
func waitsFor(blk map[int64][]int64, pid int64, limit int) ([]int64, bool) {
	seen := map[int64]bool{pid: true}
	var res []int64
	for queue := []int64{pid}; len(queue) != 0; queue = queue[1:] {
		for _, b := range blk[queue[0]] {
			if seen[b] {
				continue
			}
			if len(res) == limit {
				return nil, false
			}

			seen[b] = true
			res = append(res, b)
			queue = append(queue, b)
		}
	}

	slices.Sort(res)

	return res, true
}

func seconds(s *float64) *durationpb.Duration {
	if s == nil {
		return nil
	}

	return durationpb.New(time.Duration(*s * float64(time.Second)))
}

// Changes returns channel that should be read until it is closed.
func (m *PostgreSQLRTA) Changes() <-chan agents.Change {
	return m.changes
}

// Describe implements prometheus.Collector.
func (m *PostgreSQLRTA) Describe(_ chan<- *prometheus.Desc) {}

// Collect implements prometheus.Collector.
func (m *PostgreSQLRTA) Collect(_ chan<- prometheus.Metric) {}

// check interfaces.
var _ prometheus.Collector = (*PostgreSQLRTA)(nil)

// connPasswordRE matches the password key of a libpq connection string, such as dblink and CREATE SUBSCRIPTION take.
var connPasswordRE = regexp.MustCompile(`(?i)\bpassword\s*=\s*`)

// connURIPasswordRE matches the password of a libpq connection URI.
var connURIPasswordRE = regexp.MustCompile(`(?i)(\bpostgres(?:ql)?://[^:/@\s']*:)[^@\s']*@`)

// dollarTagRE matches the opening tag of a dollar-quoted string constant.
var dollarTagRE = regexp.MustCompile(`^\$([A-Za-z_][A-Za-z_0-9]*)?\$`)

// redactPasswords hides the passwords in a statement, which pg_stat_activity shows as it was sent: the string constant
// after PASSWORD, and the password of a connection string inside a string constant.
func redactPasswords(query string) string {
	lower := strings.ToLower(query)
	if !strings.Contains(lower, "password") && !strings.Contains(lower, "://") {
		return query
	}

	var res strings.Builder
	// afterPassword is set after the word PASSWORD, which a comment, white space or = can follow before the password.
	var afterPassword bool
	for i := 0; i < len(query); {
		rest := query[i:]
		n := commentLength(rest)
		switch {
		case n > 0:
			res.WriteString(rest[:n])
		case isSpace(rest[0]), afterPassword && rest[0] == '=':
			n = 1
			res.WriteByte(rest[0])
		default:
			n = literalLength(rest)
			if n > 0 {
				if afterPassword {
					res.WriteString("'***'")
				} else {
					res.WriteString(redactConnString(rest[:n]))
				}
				afterPassword = false
				break
			}

			n = wordLength(rest)
			word := strings.Trim(rest[:n], `"`)
			res.WriteString(rest[:n])
			afterPassword = strings.EqualFold(word, "password")
		}

		i += n
	}

	return res.String()
}

// redactConnString hides the password of a connection string in a string constant.
func redactConnString(literal string) string {
	literal = connURIPasswordRE.ReplaceAllString(literal, "${1}***@")

	var res strings.Builder
	for {
		loc := connPasswordRE.FindStringIndex(literal)
		if loc == nil {
			res.WriteString(literal)
			return res.String()
		}

		res.WriteString(literal[:loc[1]])
		literal = literal[loc[1]:]

		// A quoted value has its quotes doubled inside the string constant.
		if strings.HasPrefix(literal, "''") {
			end := strings.Index(literal[len("''"):], "''")
			if end < 0 {
				res.WriteString("''***")
				return res.String()
			}

			res.WriteString("''***''")
			literal = literal[len("''")+end+len("''"):]
			continue
		}

		n := strings.IndexFunc(literal, func(r rune) bool { return unicode.IsSpace(r) || r == '\'' })
		if n < 0 {
			n = len(literal)
		}
		if n > 0 {
			res.WriteString("***")
			literal = literal[n:]
		}
	}
}

// rawWithQuery returns the raw data with its query replaced in place, or "" if it cannot be replaced.
func rawWithQuery(raw, query string) string {
	var row map[string]json.RawMessage
	err := json.Unmarshal([]byte(raw), &row)
	if err != nil {
		return ""
	}

	var value strings.Builder
	e := json.NewEncoder(&value)
	e.SetEscapeHTML(false)
	err = e.Encode(query)
	if err != nil {
		return ""
	}

	// The raw bytes of the old value find it in the row, whose formatting and field order stay as the server gave them.
	field := `"query": ` + string(row["query"])
	if row["query"] == nil || strings.Count(raw, field) != 1 {
		return ""
	}

	return strings.Replace(raw, field, `"query": `+strings.TrimSuffix(value.String(), "\n"), 1)
}

// commentLength returns the length of the comment that s starts with, or 0.
func commentLength(s string) int {
	switch {
	case strings.HasPrefix(s, "--"):
		end := strings.IndexByte(s, '\n')
		if end < 0 {
			return len(s)
		}
		return end + 1
	case strings.HasPrefix(s, "/*"):
		end := strings.Index(s[len("/*"):], "*/")
		if end < 0 {
			return len(s)
		}
		return len("/*") + end + len("*/")
	default:
		return 0
	}
}

// literalLength returns the length of the string constant that s starts with, or 0; one that
// track_activity_query_size cut short runs to the end of s.
func literalLength(s string) int {
	switch {
	case strings.HasPrefix(s, "'"):
		return quotedLength(s, len("'"), '\'', false)
	case strings.HasPrefix(s, "E'"), strings.HasPrefix(s, "e'"):
		return quotedLength(s, len("E'"), '\'', true)
	case strings.HasPrefix(s, "U&'"), strings.HasPrefix(s, "u&'"):
		return quotedLength(s, len("U&'"), '\'', false)
	}

	tag := dollarTagRE.FindString(s)
	if tag == "" {
		return 0
	}

	end := strings.Index(s[len(tag):], tag)
	if end < 0 {
		return len(s)
	}

	return len(tag) + end + len(tag)
}

// wordLength returns the length of the identifier, keyword or quoted identifier that s starts with, or 1 for any other
// character.
func wordLength(s string) int {
	if s[0] == '"' {
		return quotedLength(s, len(`"`), '"', false)
	}

	n := strings.IndexFunc(s, func(r rune) bool { return r != '_' && r != '$' && !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	switch {
	case n < 0:
		return len(s)
	case n == 0:
		_, size := utf8.DecodeRuneInString(s)
		return size
	default:
		return n
	}
}

// quotedLength returns the length of the quoted text in s whose content starts at start; a doubled quote is part of it.
func quotedLength(s string, start int, quote byte, backslashEscapes bool) int {
	for i := start; i < len(s); i++ {
		switch {
		case backslashEscapes && s[i] == '\\':
			i++
		case s[i] != quote:
		case i+1 < len(s) && s[i+1] == quote:
			i++
		default:
			return i + 1
		}
	}

	return len(s)
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}
