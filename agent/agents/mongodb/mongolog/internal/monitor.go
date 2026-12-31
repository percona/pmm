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

package mongolog

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/percona/percona-toolkit/src/go/mongolib/proto"
	"github.com/sirupsen/logrus"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/percona/pmm/agent/utils/filereader"
)

const (
	slowQuery       = "Slow query"
	authQuery       = "Successfully authenticated"
	disconnectQuery = "Connection ended"
)

// NewMonitor creates new monitor.
func NewMonitor(logPath string, reader *filereader.ContinuousFileReader, logger *logrus.Entry) *Monitor {
	return &Monitor{
		logPath: logPath,
		reader:  reader,
		logger:  logger,
	}
}

// Monitor represents mongolog aggregator and helpers.
type Monitor struct {
	// dependencies
	logPath string
	reader  *filereader.ContinuousFileReader
	logger  *logrus.Entry

	// state
	m            sync.Mutex
	running      bool
	readerClosed bool
}

// Start starts monitor to collect and parse data.
func (m *Monitor) Start(ctx context.Context, docsChan chan proto.SystemProfile, doneChan <-chan struct{}, wg *sync.WaitGroup) {
	m.m.Lock()
	defer m.m.Unlock()

	if m.running {
		return
	}

	go func() {
		readFile(ctx, m.reader, newConnectionUsers(maxConnectionUsers), docsChan, doneChan, wg, m.logger)
		m.logger.Debugln("done reading the log file")

		m.m.Lock()
		defer m.m.Unlock()
		m.running = false
	}()

	m.running = true
}

// row is a helper structure to unmarshall Monglog row to system.Profile metrics.
type row struct {
	T struct {
		Date time.Time `json:"$date"`
	} `json:"t"`
	Msg  string `json:"msg"`
	Attr json.RawMessage
}

type systemProfile struct {
	proto.SystemProfile

	Command bson.M `json:"command"`
	Type    string `json:"type"`
	Remote  string `json:"remote"`
}

type auth struct {
	// Connect
	Client string `json:"client"`
	User   string `json:"user"`
	// Disconnect
	Remote string `json:"remote"`
}

// readFile continuously read new lines from file, until it is canceled or considered as done.
func readFile(ctx context.Context, reader *filereader.ContinuousFileReader, connections *connectionUsers,
	docsChan chan proto.SystemProfile, doneChan <-chan struct{}, wg *sync.WaitGroup, logger *logrus.Entry,
) {
	defer wg.Done()
	logger.Debugln("reader started")

	for {
		select {
		case <-ctx.Done():
			logger.Debugln("context done")
			return
		case <-doneChan:
			logger.Debugln("reader done")
			return
		default:
			logger.Debugln("reading a line")
			line, err := reader.NextLine()
			if err != nil {
				logger.Error(err)
				return
			}
			logger.Debugf("read line: %s", line)

			var l row
			if line == "" || !json.Valid([]byte(line)) {
				continue
			}
			err = json.Unmarshal([]byte(line), &l) //nolint:musttag
			if err != nil {
				logger.Error(err)
				continue
			}

			switch l.Msg {
			case slowQuery:
				if !sendQuery(ctx, l, logger, docsChan, doneChan, connections) {
					return
				}
			case authQuery:
				// There are two types of message:
				// Connection accepted: logged on connection open, with IP and port in the "remote" field.
				// Successfully authenticated: logged on successful login, with IP and port in the "client" field.
				// We are adding connection to pool only after user is successfully authenticated.
				if connection, ok := getConnection(l.Attr, logger); ok {
					connections.add(connection.Client, connection.User)
				}
				logger.WithField("connections", connections.len()).Debug("tracked connections")
			case disconnectQuery:
				if connection, ok := getConnection(l.Attr, logger); ok {
					connections.remove(connection.Remote)
				}
				logger.WithField("connections", connections.len()).Debug("tracked connections")
			}
		}
	}
}

func getConnection(attr json.RawMessage, logger *logrus.Entry) (auth, bool) {
	var connection auth
	err := json.Unmarshal(attr, &connection)
	if err != nil {
		logger.Debugln("not valid system.profile structure")
		return connection, false
	}

	return connection, true
}

// sendQuery sends the document of a slow query line, and returns false when ctx or doneChan stops the reader first.
func sendQuery(ctx context.Context, l row, logger *logrus.Entry, docsChan chan proto.SystemProfile, doneChan <-chan struct{},
	connections *connectionUsers,
) bool {
	var stats systemProfile
	err := json.Unmarshal(l.Attr, &stats)
	if err != nil {
		logger.Debugln("not valid system.profile structure")
		return true
	}

	if strings.Contains(stats.Ns, ".$cmd") {
		logger.Debugln("skipping line with Ns .$cmd")
		return true
	}

	if stats.Type != "" {
		stats.Op = stats.Type
	}

	doc := stats.SystemProfile
	if user, ok := connections.user(stats.Remote); ok {
		doc.User = user
	}
	doc.Client = strings.Split(stats.Remote, ":")[0]
	doc.Ts = l.T.Date

	var command bson.D
	for key, value := range stats.Command {
		if key == "$clusterTime" || key == "lsid" {
			continue
		}

		command = append(command, bson.E{Key: key, Value: value})
	}

	doc.Command = command
	select {
	case docsChan <- doc:
		return true
	case <-ctx.Done():
		logger.Debugln("context done")
		return false
	case <-doneChan:
		logger.Debugln("reader done")
		return false
	}
}

// Stop stops monitor.
func (m *Monitor) Stop() {
	m.m.Lock()
	defer m.m.Unlock()

	// The reading goroutine may have returned and cleared running already, so the reader is closed independently of it.
	if !m.readerClosed {
		err := m.reader.Close()
		if err != nil {
			m.logger.Error(err)
		}
		m.readerClosed = true
	}

	m.running = false
}
