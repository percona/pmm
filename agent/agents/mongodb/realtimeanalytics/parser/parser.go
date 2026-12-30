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

// Package parser provides functionality for parsing raw bson documents
// returned by MongoDB's currentOp command into structured QueryData format used by RTA.
package parser

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.mongodb.org/mongo-driver/bson"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	rtav1 "github.com/percona/pmm/api/realtimeanalytics/v1"
)

const (
	// Longest text of a command to send, the same as for MySQL. MongoDB reports commands of up to 16 MB,
	// too much to resend every interval.
	maxCommandLength = 64 * 1024

	truncatedMarker = "... [truncated by PMM]"
)

// ParseCurrentOp parses raw bson document returned by currentOp command into *QueryData.
func ParseCurrentOp(raw bson.Raw) (qData *rtav1.QueryData) { //nolint:nonamedreturns
	qData = &rtav1.QueryData{
		Payload: &rtav1.QueryData_MongoDbPayload{
			MongoDbPayload: &rtav1.QueryMongoDBData{},
		},
	}

	// MongoDB driver parser may panic.
	// We need to recover from panic and return empty QueryData in this case
	// to avoid crashing the whole agent.
	defer func() {
		if r := recover(); r != nil {
			qData = nil
		}
	}()

	parseGenericFields(raw, qData)
	parseMongoFields(raw, qData)

	return qData
}

// parseGenericFields parses common fields from raw bson document returned by currentOp command into *QueryData.
func parseGenericFields(raw bson.Raw, q *rtav1.QueryData) {
	if opid, ok := raw.Lookup("opid").Int32OK(); ok {
		q.QueryId = strconv.Itoa(int(opid))
	}

	if usRunning, ok := raw.Lookup("microsecs_running").Int64OK(); ok {
		d := time.Duration(usRunning) * time.Microsecond
		// Round duration to 0.01s to avoid too much precision,
		// because it doesn't make sense to have microsecond precision in query execution time.
		q.QueryExecutionDuration = durationpb.New(d.Round(10 * time.Millisecond)) //nolint:mnd
	}

	q.ClientAddress, _ = raw.Lookup("client").StringValueOK()

	var m map[string]any

	err := bson.Unmarshal(raw, &m)
	if err == nil {
		// Compact JSON takes less than 16 times the size of its BSON, so most operations need no check.
		if len(raw) > maxCommandLength/16 {
			shortenFields(m)
		}

		jsonValue, err := json.MarshalIndent(m, "", "    ")
		if err == nil {
			q.QueryRawJson = string(jsonValue)
		}
	}
}

// shortenFields shortens the long fields of a currentOp document and leaves the others, such as locks, as they are.
func shortenFields(currentOp map[string]any) {
	for key, value := range currentOp {
		// The command of a getmore is inside its cursor. Shorten only that, to keep the other fields of the cursor.
		if cursor, ok := value.(map[string]any); ok && key == "cursor" {
			shortenField(cursor, "originatingCommand")
			continue
		}

		shortenField(currentOp, key)
	}
}

// shortenField replaces a field whose compact JSON is longer than maxCommandLength by the beginning of that JSON as text.
func shortenField(m map[string]any, key string) {
	value, ok := m[key]
	if !ok {
		return
	}

	// The text is escaped again as part of the document, so HTML escapes would stay visible in it.
	var compact bytes.Buffer

	encoder := json.NewEncoder(&compact)
	encoder.SetEscapeHTML(false)

	err := encoder.Encode(value)
	if err != nil {
		return
	}

	// Encode ends the JSON with a newline.
	text := strings.TrimSuffix(compact.String(), "\n")
	if len(text) > maxCommandLength {
		m[key] = truncateText(text)
	}
}

// truncateText cuts text to maxCommandLength and marks the cut.
func truncateText(text string) string {
	if len(text) <= maxCommandLength {
		return text
	}

	return cutText(text, maxCommandLength) + truncatedMarker
}

// truncateQueryText is truncateText for the text of a query, which is JavaScript. It closes a string that the cut leaves
// open: without the closing quote, the syntax highlighter of PMM UI needs about a minute for a long value.
func truncateQueryText(text string) string {
	if len(text) <= maxCommandLength {
		return text
	}

	// One byte is left for the closing quote.
	text = cutText(text, maxCommandLength-1)

	var inString, escaped bool

	for i := range len(text) {
		switch {
		case escaped:
			escaped = false
		case text[i] == '"':
			inString = !inString
		case text[i] == '\\':
			escaped = inString
		case text[i] == '\n':
			// No string spans lines, so this was a quote in the name of a collection.
			inString = false
		}
	}

	if escaped {
		// The backslash would escape the closing quote.
		text = text[:len(text)-1]
	}

	if inString {
		text += `"`
	}

	return text + truncatedMarker
}

// cutText returns at most the first length bytes of a longer text, without a partial character at the end.
func cutText(text string, length int) string {
	for length > 0 && !utf8.RuneStart(text[length]) {
		length--
	}

	return text[:length]
}

// parseMongoFields parses MongoDB-specific fields from raw bson document returned by currentOp command into *QueryData.
func parseMongoFields(raw bson.Raw, q *rtav1.QueryData) {
	var (
		p  *rtav1.QueryData_MongoDbPayload
		ok bool
	)

	if q.Payload == nil {
		p = &rtav1.QueryData_MongoDbPayload{
			MongoDbPayload: &rtav1.QueryMongoDBData{},
		}
		q.Payload = p
	} else if p, ok = q.Payload.(*rtav1.QueryData_MongoDbPayload); !ok {
		// If Payload is already set but not of type MongoDbPayload, we should not overwrite it.
		return
	}

	// MongoDB specific fields
	p.MongoDbPayload.DbInstanceAddress, _ = raw.Lookup("host").StringValueOK()
	p.MongoDbPayload.ClientAppName, _ = raw.Lookup("appName").StringValueOK()
	p.MongoDbPayload.PlanSummary, _ = raw.Lookup("planSummary").StringValueOK()

	p.MongoDbPayload.Operation, _ = raw.Lookup("op").StringValueOK()
	if opTimeStr, ok := raw.Lookup("currentOpTime").StringValueOK(); ok {
		opTime, err := time.Parse(time.RFC3339, opTimeStr)
		if err == nil {
			p.MongoDbPayload.OperationStartTime = timestamppb.New(opTime)
		}
	}
	// parse username from effectiveUsers array
	if effectiveUsers, ok := raw.Lookup("effectiveUsers").ArrayOK(); ok {
		euv, err := effectiveUsers.Index(0).ValueErr()
		if err == nil {
			if eud, ok := euv.DocumentOK(); ok {
				p.MongoDbPayload.Username, _ = eud.Lookup("user").StringValueOK()
			}
		}
	}

	// parse database name and collection name from ns field
	var ns string
	if ns, ok = raw.Lookup("ns").StringValueOK(); ok {
		// ns has in format "database.collection", we need to split it to get database name
		parts := strings.Split(ns, ".")

		p.MongoDbPayload.DatabaseName = parts[0]
		if len(parts) > 1 {
			col := parts[1]
			if len(parts) == 2 && col == "$cmd" {
				// reset collection name because $cmd is not a real collection, it's just a namespace for commands
				col = ""
			}

			p.MongoDbPayload.Collection = col
		}
	}

	// parse command field to get query text
	commandRaw, _ := raw.Lookup("command").DocumentOK()

	switch p.MongoDbPayload.Operation {
	case "query":
		q.QueryText = parseCommandFind(commandRaw)
	case "insert":
		q.QueryText = parseCommandInsert(commandRaw)
	case "update":
		q.QueryText = parseCommandUpdate(commandRaw, p.MongoDbPayload.Collection)
	case "remove", "delete":
		q.QueryText = parseCommandDelete(commandRaw, p.MongoDbPayload.Collection)
	default:
		q.QueryText = parseCommand(raw)
	}

	q.QueryText = truncateQueryText(q.QueryText)
}
