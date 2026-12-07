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

// Package collector provides functionality to tail the MongoDB system.profile collection.
// It manages a tailable cursor to extract raw profiling documents and stream them
// through a channel for parsing and aggregation.
package collector

import (
	"context"
	"runtime/pprof"
	"sync"
	"time"

	"github.com/percona/percona-toolkit/src/go/mongolib/proto"
	"github.com/sirupsen/logrus"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const (
	collectorChanCapacity = 100
	minRetryWait          = time.Second
	maxRetryWait          = 30 * time.Second
	retryWaitGrowth       = 2
)

var cursorTimeout = 3 * time.Second

// New creates new Collector.
func New(client *mongo.Client, dbName string, logger *logrus.Entry) *Collector {
	return &Collector{
		client: client,
		dbName: dbName,
		logger: logger.WithField("db", dbName),
	}
}

// Collector is used by Profiler agent.
type Collector struct {
	// dependencies
	client *mongo.Client
	dbName string
	logger *logrus.Entry

	// provides
	docsChan chan proto.SystemProfile

	// state
	m        sync.Mutex      // Lock() to protect internal consistency of the service
	running  bool            // Is this service running?
	doneChan chan struct{}   // close(doneChan) to notify goroutines that they should shutdown
	wg       *sync.WaitGroup // Wait() for goroutines to stop after being notified they should shutdown
}

// Start starts but doesn't wait until it exits.
func (c *Collector) Start(ctx context.Context) (<-chan proto.SystemProfile, error) {
	c.m.Lock()
	defer c.m.Unlock()
	if c.running {
		return nil, nil
	}

	// create new channels over which we will communicate to...
	// ... outside world by sending collected docs
	c.docsChan = make(chan proto.SystemProfile, collectorChanCapacity)
	// ... inside goroutine to close it
	c.doneChan = make(chan struct{})

	// start a goroutine and Add() it to WaitGroup
	// so we could later Wait() for it to finish
	c.wg = &sync.WaitGroup{}
	c.wg.Add(1)

	// create ready sync.Cond so we could know when goroutine actually started getting data from db
	ready := sync.NewCond(&sync.Mutex{})
	ready.L.Lock()
	defer ready.L.Unlock()

	labels := pprof.Labels("component", "mongodb.aggregator")
	go pprof.Do(ctx, labels, func(ctx context.Context) {
		start(
			ctx,
			c.wg,
			c.client,
			c.dbName,
			c.docsChan,
			c.doneChan,
			ready,
			c.logger,
		)
	})

	// wait until we actually fetch data from db
	ready.Wait()

	c.running = true

	return c.docsChan, nil
}

// Stop stops running collector.
func (c *Collector) Stop() {
	c.m.Lock()
	defer c.m.Unlock()

	if !c.running {
		return
	}

	c.running = false
	close(c.doneChan) // notify goroutine to close
	c.wg.Wait()       // wait for goroutines to exit
	close(c.docsChan) // we can now safely close channels goroutines write to as goroutine is stopped
}

// Name returns collector name.
func (c *Collector) Name() string {
	return "collector"
}

func start(ctx context.Context, wg *sync.WaitGroup, client *mongo.Client, dbName string,
	docsChan chan<- proto.SystemProfile, doneChan <-chan struct{}, ready *sync.Cond, logger *logrus.Entry,
) {
	// signal WaitGroup when goroutine finished
	defer wg.Done()
	collection := client.Database(dbName).Collection("system.profile")

	startTime := time.Now()
	nextRetryWait := minRetryWait
	firstTry := true
	for {
		// make a connection and collect data
		nextStartTime := connectAndCollect(
			ctx,
			collection,
			dbName,
			docsChan,
			doneChan,
			ready,
			logger,
			startTime,
		)
		retryWait := minRetryWait
		// Only a cursor closed with nothing collected keeps startTime: back off while system.profile stays missing or empty.
		if nextStartTime.Equal(startTime) {
			retryWait = nextRetryWait
			nextRetryWait = min(retryWaitGrowth*nextRetryWait, maxRetryWait)
		} else {
			nextRetryWait = minRetryWait
		}
		startTime = nextStartTime

		// After first failure in connection we signal that we are ready anyway
		// this way service starts, and will automatically connect when db is available.
		// It has to be done before the shutdown check below, otherwise Start() would
		// block on ready.Wait() forever if we exit on the very first iteration.
		if firstTry {
			signalReady(ready)
			firstTry = false
		}

		select {
		// check if we should shutdown
		case <-ctx.Done():
			return
		case <-doneChan:
			return
		// wait some time before reconnecting
		case <-time.After(retryWait):
		}
	}
}

// connectAndCollect sends system.profile entries newer than startTime to docsChan until the cursor is closed or fails,
// and returns the start time for the next attempt.
func connectAndCollect(ctx context.Context, collection *mongo.Collection, dbName string, docsChan chan<- proto.SystemProfile, doneChan <-chan struct{}, ready *sync.Cond, logger *logrus.Entry, startTime time.Time) time.Time { //nolint: lll
	logger.Traceln("connect and collect is called")
	query := createQuery(dbName, startTime)

	timeoutCtx, cancel := context.WithTimeout(ctx, cursorTimeout)
	defer cancel()
	cursor, err := createIterator(timeoutCtx, collection, query)
	if err != nil {
		logger.Errorf("couldn't create system.profile iterator, reason: %v", err)
		return time.Now()
	}
	// Ensure cursor is closed even if parent context is canceled to prevent resource leaks.
	defer cursor.Close(context.Background()) //nolint:errcheck,contextcheck

	// we got iterator, we are ready
	signalReady(ready)

	// check if we should shutdown
	select {
	case <-ctx.Done():
		return time.Now()
	case <-doneChan:
		return time.Now()
	default:
		// just continue if not
	}
	count := 0

	defer func() {
		logger.Tracef(`%d documents was collected from %s to %s`, count, startTime.String(), time.Now())
	}()

	for {
		for cursor.TryNext(ctx) {
			doc := proto.SystemProfile{}
			e := cursor.Decode(&doc)
			if e != nil {
				logger.Error(e)
				continue
			}
			count++

			// check if we should shutdown
			select {
			case <-ctx.Done():
				return time.Now()
			case <-doneChan:
				return time.Now()
			default:
				// just continue if not
			}

			// try to push doc
			select {
			case docsChan <- doc:
			// or exit if we can't push the doc and we should shutdown
			// note that if we can push the doc then exiting is not guaranteed
			// that's why we have separate `select <-doneChan` above
			case <-doneChan:
				return time.Now()
			case <-ctx.Done():
				return time.Now()
			}
		}
		err := cursor.Err()
		if err != nil {
			logger.Warnln("couldn't retrieve data from cursor", err)
			return time.Now()
		}

		// The server closes a tailable cursor on a missing or empty collection; nothing was sent, so keep startTime.
		if cursor.ID() == 0 {
			if count == 0 {
				return startTime
			}
			return time.Now()
		}

		select {
		// check if we should shutdown
		case <-ctx.Done():
			return time.Now()
		case <-doneChan:
			return time.Now()
		// wait some time before reconnecting
		case <-time.After(1 * time.Second):
		}
	}
}

func createQuery(dbName string, startTime time.Time) bson.M {
	return bson.M{
		"ns": bson.M{"$ne": dbName + ".system.profile"},
		"ts": bson.M{"$gt": startTime},
	}
}

func createIterator(ctx context.Context, collection *mongo.Collection, query bson.M) (*mongo.Cursor, error) {
	opts := options.Find().SetSort(bson.M{"$natural": 1}).SetCursorType(options.TailableAwait)
	return collection.Find(ctx, query, opts)
}

func signalReady(ready *sync.Cond) {
	ready.L.Lock()
	defer ready.L.Unlock()
	ready.Broadcast()
}
