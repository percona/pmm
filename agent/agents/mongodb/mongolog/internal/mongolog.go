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

// Package mongolog runs built-in QAN Agent for MongoDB Mongolog.
package mongolog

import (
	"context"
	"errors"
	"fmt"
	"path"
	"runtime/pprof"
	"sync"
	"time"

	"github.com/percona/percona-toolkit/src/go/mongolib/proto"
	"github.com/sirupsen/logrus"
	driverbson "go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/readpref"
	"gopkg.in/mgo.v2/bson"

	"github.com/percona/pmm/agent/agents/mongodb/shared/aggregator"
	"github.com/percona/pmm/agent/agents/mongodb/shared/sender"
	"github.com/percona/pmm/agent/utils/filereader"
	"github.com/percona/pmm/agent/utils/mongofix"
)

const (
	mgoTimeoutDialInfo      = 5 * time.Second
	mgoTimeoutSessionSocket = 5 * time.Second
	collectorChanCapacity   = 100
)

// New creates new mongolog.
func New(mongoDSN string, logger *logrus.Entry, w sender.Writer, agentID string, logFilePrefix string, maxQueryLength int32) *Mongolog {
	return &Mongolog{
		mongoDSN:       mongoDSN,
		logFilePrefix:  logFilePrefix,
		maxQueryLength: maxQueryLength,
		logger:         logger,
		w:              w,
		agentID:        agentID,
	}
}

// Mongolog represents mongolog agent helpers and properties.
type Mongolog struct {
	// dependencies
	mongoDSN string
	w        sender.Writer
	logger   *logrus.Entry
	agentID  string

	// internal deps
	monitor    *Monitor
	aggregator *aggregator.Aggregator
	sender     *sender.Sender

	// state
	m        sync.Mutex      // Lock() to protect internal consistency of the service
	running  bool            // Is this service running?
	doneChan chan struct{}   // close(doneChan) to notify goroutines that they should shutdown
	wg       *sync.WaitGroup // Wait() for goroutines to stop after being notified they should shutdown

	// others
	logFilePrefix  string
	maxQueryLength int32
}

// Start starts analyzer but doesn't wait until it exits.
func (l *Mongolog) Start(ctx context.Context) error {
	l.m.Lock()
	defer l.m.Unlock()
	if l.running {
		return nil
	}

	// create new session
	client, err := createSession(ctx, l.mongoDSN, l.agentID)
	if err != nil {
		return err
	}
	logsPath, err := getLogFilePath(ctx, client)
	if err != nil {
		return err
	}
	quiet, err := quietLogging(ctx, client)
	if err != nil {
		l.logger.Warnln(err)
	}
	err = client.Disconnect(ctx)
	if err != nil {
		l.logger.Warningln(err)
	}

	logsPathWithPrefix := path.Join(l.logFilePrefix, logsPath)
	reader, err := filereader.NewContinuousFileReader(logsPathWithPrefix, l.logger)
	if err != nil {
		return err
	}
	if quiet {
		l.logger.Warn("mongod runs with systemLog.quiet and doesn't log closed connections: " +
			"Query Analytics may show no user for queries from connections that rarely run slow queries.")
	}

	// create aggregator which collects documents and aggregates them into qan report
	l.aggregator = aggregator.New(time.Now(), l.agentID, l.logger, l.maxQueryLength)
	reportChan := l.aggregator.Start() //nolint:contextcheck // PMM-13947

	// create sender which sends qan reports and start it
	l.sender = sender.New(reportChan, l.w, l.logger)
	l.sender.Start() //nolint:contextcheck // PMM-13947

	// create new channel over which
	// we will tell goroutine it should close
	l.doneChan = make(chan struct{})

	// start a goroutine and Add() it to WaitGroup
	// so we could later Wait() for it to finish
	l.wg = &sync.WaitGroup{}
	l.wg.Add(2) //nolint:mnd

	// create ready sync.Cond so we could know when goroutine actually started getting data from db
	ready := sync.NewCond(&sync.Mutex{})
	ready.L.Lock()
	defer ready.L.Unlock()

	// create monitors service which we use to periodically scan server for new/removed databases
	l.monitor = NewMonitor(logsPathWithPrefix, reader, l.logger)

	labels := pprof.Labels("component", "mongodb.mongolog")
	go pprof.Do(ctx, labels, func(ctx context.Context) {
		start(ctx, l.monitor, l.aggregator, l.wg, l.doneChan, ready, l.logger)
	})

	// wait until we actually fetch data from db
	ready.Wait()

	l.running = true
	return nil
}

// Stop stops running mongolog, waits until it stops.
func (l *Mongolog) Stop() {
	l.m.Lock()
	defer l.m.Unlock()
	if !l.running {
		return
	}

	// notify goroutine to close
	close(l.doneChan)
	l.monitor.Stop()

	// wait for goroutine to exit
	l.wg.Wait()

	l.aggregator.Stop()
	l.sender.Stop()

	// set state to "not running"
	l.running = false
}

func start(ctx context.Context, monitor *Monitor, aggregator *aggregator.Aggregator, wg *sync.WaitGroup,
	doneChan <-chan struct{}, ready *sync.Cond, logger *logrus.Entry,
) {
	// signal WaitGroup when goroutine finished
	defer wg.Done()
	defer monitor.Stop()

	// docsChan stays open, as the monitor may still be sending to it when this function returns.
	docsChan := make(chan proto.SystemProfile, collectorChanCapacity)

	// monitor log file
	monitor.Start(ctx, docsChan, doneChan, wg)

	// signal we started monitoring
	signalReady(ready)

	for {
		select {
		case <-ctx.Done():
			return
		case <-doneChan:
			return
		default:
		}

		select {
		case doc := <-docsChan:
			logger.Debugf("added to aggregator %v", doc.Query)
			err := aggregator.Add(ctx, doc)
			if err != nil {
				logger.Warnf("couldn't add document to aggregator: %s", err)
			}
		case <-ctx.Done():
			return
		case <-doneChan:
			return
		}
	}
}

func signalReady(ready *sync.Cond) {
	ready.L.Lock()
	defer ready.L.Unlock()
	ready.Broadcast()
}

func createSession(ctx context.Context, dsn string, agentID string) (*mongo.Client, error) {
	ctxWithTimeout, cancel := context.WithTimeout(ctx, mgoTimeoutDialInfo)
	defer cancel()

	opts, err := mongofix.ClientOptionsForDSN(dsn)
	if err != nil {
		return nil, err
	}

	opts = opts.
		SetDirect(true).
		SetReadPreference(readpref.Nearest()).
		SetSocketTimeout(mgoTimeoutSessionSocket).
		SetAppName("QAN-mongodb-mongolog-" + agentID)

	client, err := mongo.Connect(ctxWithTimeout, opts)
	if err != nil {
		return nil, err
	}

	return client, nil
}

func getLogFilePath(ctx context.Context, client *mongo.Client) (string, error) {
	var result bson.M
	err := client.Database("admin").RunCommand(ctx, bson.M{"getCmdLineOpts": 1}).Decode(&result)
	if err != nil {
		return "", fmt.Errorf("failed to run command getCmdLineOpts %w", err)
	}

	if parsed, ok := result["parsed"].(bson.M); ok {
		if systemLog, ok := parsed["systemLog"].(bson.M); ok {
			if logPath, ok := systemLog["path"].(string); ok {
				return logPath, nil
			}
		}
	}

	if argv, ok := result["argv"].([]any); ok {
		for i := range argv {
			if arg, ok := argv[i].(string); ok && arg == "--logpath" && i+1 < len(argv) {
				if value, ok := argv[i+1].(string); ok {
					return value, nil
				}
			}
		}
	}

	return "", errors.New("no log path found, logs may go to stdout")
}

// quietLogging reports whether mongod runs with quiet, set by systemLog.quiet, --quiet or setParameter.
func quietLogging(ctx context.Context, client *mongo.Client) (bool, error) {
	var result struct {
		Quiet bool `bson:"quiet"`
	}
	err := client.Database("admin").RunCommand(ctx, driverbson.D{{Key: "getParameter", Value: 1}, {Key: "quiet", Value: 1}}).Decode(&result)
	if err != nil {
		return false, fmt.Errorf("failed to run command getParameter: %w", err)
	}
	return result.Quiet, nil
}
