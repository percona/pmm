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

package collector

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/percona/percona-toolkit/src/go/mongolib/proto"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/event"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"go.mongodb.org/mongo-driver/mongo/readpref"

	"github.com/percona/pmm/agent/utils/mongofix"
	"github.com/percona/pmm/agent/utils/tests"
)

const (
	mgoTimeoutDialInfo      = 5 * time.Second
	mgoTimeoutSessionSync   = 5 * time.Second
	mgoTimeoutSessionSocket = 5 * time.Second
)

type ProfilerStatus struct {
	Was      int64 `bson:"was"`
	SlowMs   int64 `bson:"slowms"`
	GleStats struct {
		ElectionID string `bson:"electionId"`
		LastOpTime int64  `bson:"lastOpTime"`
	} `bson:"$gleStats"`
}

func BenchmarkCollector(b *testing.B) {
	maxLoops := 3
	maxDocs := 100

	timeout := time.Millisecond*time.Duration(maxDocs*maxLoops) + cursorTimeout*time.Duration(maxLoops*2) + time.Second

	ctx, cancel := context.WithTimeout(b.Context(), timeout)
	defer cancel()

	url := "mongodb://root:root-password@127.0.0.1:27017"
	// time.Millisecond*time.Duration(maxDocs*maxLoops): time it takes to write all docs for all iterations
	// cursorTimeout*time.Duration(maxLoops*2): Wait time between loops to produce iter.TryNext to return a false

	client, err := createSession(url, "pmm-agent")
	require.NoError(b, err)
	disconnectOnCleanup(b, client)

	// Just in case there are old dbs with matching names
	require.NoError(b, cleanUpDBs(b.Context(), b, client))
	b.Cleanup(func() {
		cleanupCtx, cancelCtx := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelCtx()
		assert.NoError(b, cleanUpDBs(cleanupCtx, b, client))
	})

	var ps ProfilerStatus
	err = client.Database("admin").RunCommand(ctx, primitive.M{"profile": -1}).Decode(&ps)
	require.NoError(b, err)
	b.Cleanup(func() { // restore profiler status
		cmdCtx, cancelCtx := context.WithTimeout(context.Background(), 1*time.Second)
		defer cancelCtx()
		client.Database("admin").RunCommand(cmdCtx, primitive.D{{Key: "profile", Value: ps.Was}, {Key: "slowms", Value: ps.SlowMs}})
	})

	// Enable profilling all queries (2, slowms = 0)
	res := client.Database("admin").RunCommand(ctx, primitive.D{{Key: "profile", Value: 2}, {Key: "slowms", Value: 0}})
	require.NoError(b, res.Err())

	for b.Loop() {
		ctr := New(client, "test", logrus.WithField("component", "profiler-test"))
		wg := &sync.WaitGroup{}
		wg.Add(1)
		go genData(ctx, client, maxLoops, maxDocs)

		var profiles []proto.SystemProfile
		docsChan, err := ctr.Start(ctx)
		if err != nil {
			return
		}

		go func() {
			i := 0
			for profile := range docsChan {
				profiles = append(profiles, profile)
				i++
				if i >= 300 {
					wg.Done()
				}
			}
		}()
		wg.Wait()
		ctr.Stop()
	}

	cancel()
}

func TestCollector(t *testing.T) {
	maxLoops := 3
	maxDocs := 100

	url := "mongodb://root:root-password@127.0.0.1:27017"
	// time.Millisecond*time.Duration(maxDocs*maxLoops): time it takes to write all docs for all iterations
	// cursorTimeout*time.Duration(maxLoops*2): Wait time between loops to produce iter.TryNext to return a false
	timeout := time.Millisecond*time.Duration(maxDocs*maxLoops) + cursorTimeout*time.Duration(maxLoops*2) + 5*time.Second

	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()

	client, err := createSession(url, "pmm-agent")
	require.NoError(t, err)
	disconnectOnCleanup(t, client)

	require.NoError(t, cleanUpDBs(t.Context(), t, client)) // Just in case there are old dbs with matching names
	t.Cleanup(func() {
		cleanupCtx, cancelCtx := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelCtx()
		assert.NoError(t, cleanUpDBs(cleanupCtx, t, client))
	})

	// It's done create DB before the test.
	doc := bson.M{}
	_, err = client.Database("test_collector").Collection("test").InsertOne(t.Context(), doc)
	require.NoError(t, err)
	<-time.After(time.Second)

	ctr := New(client, "test_collector", logrus.WithField("component", "collector-test"))

	// Start the collector
	var profiles []proto.SystemProfile
	docsChan, err := ctr.Start(ctx)
	require.NoError(t, err)

	wg := &sync.WaitGroup{}
	wg.Add(1)
	<-time.After(time.Second)

	go genData(ctx, client, maxLoops, maxDocs)

	go func() {
		defer wg.Done()
		i := 0
		for profile := range docsChan {
			select {
			case <-ctx.Done():
				return
			default:
			}
			profiles = append(profiles, profile)
			i++
			if i >= 300 {
				return
			}
		}
	}()

	wg.Wait()
	ctr.Stop()

	assert.Len(t, profiles, maxDocs*maxLoops)
}

func TestCollectorContextCancel(t *testing.T) {
	url := "mongodb://root:root-password@127.0.0.1:27017"
	client, err := createSession(url, "pmm-agent-test")
	require.NoError(t, err)
	disconnectOnCleanup(t, client)

	// Create a sub-context specifically for this test to trigger cancellation.
	ctx, cancel := context.WithCancel(t.Context())

	ctr := New(client, "test_context_cancel", logrus.WithField("component", "collector-test"))

	docsChan, err := ctr.Start(ctx)
	require.NoError(t, err)

	// Verify the collector is running.
	assert.Equal(t, "collector", ctr.Name())

	// Cancel the context to signal the internal goroutine to exit.
	// Don't call Stop() before the check: it closes doneChan, which would shut the collector
	// down on its own and hide a missing ctx.Done() case.
	cancel()

	exited := make(chan struct{})
	go func() {
		ctr.wg.Wait()
		close(exited)
	}()

	select {
	case <-exited:
		// Success: Internal goroutines shut down gracefully.
	case <-time.After(5 * time.Second):
		t.Fatal("Collector goroutine did not exit on context cancellation")
	}

	ctr.Stop()

	// Verify that the data channel was closed.
	_, ok := <-docsChan
	assert.False(t, ok, "docsChan should be closed after collector stops")
}

// TestCollectorStartCanceledContext checks that Start() does not block on ready.Wait()
// when the context is already canceled and the very first iterator creation fails.
func TestCollectorStartCanceledContext(t *testing.T) {
	client, err := mongo.Connect(t.Context(), options.Client().ApplyURI("mongodb://127.0.0.1:1").SetDirect(true))
	require.NoError(t, err)
	disconnectOnCleanup(t, client)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	ctr := New(client, "test_start_canceled_context", logrus.WithField("component", "collector-test"))

	startDone := make(chan struct{})
	go func() {
		_, err := ctr.Start(ctx)
		assert.NoError(t, err)
		ctr.Stop()
		close(startDone)
	}()

	select {
	case <-startDone:
		// Success: Start() returned instead of waiting for a "ready" signal that never comes.
	case <-time.After(5 * time.Second):
		t.Fatal("Collector.Start did not return with a canceled context")
	}
}

// TestCollectorSystemProfileCreatedLater checks that the collector picks up system.profile when it doesn't exist yet at start.
func TestCollectorSystemProfileCreatedLater(t *testing.T) {
	dbName := "test_collector_profile_created_later"
	docsCount := 10

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	client, err := createSession(tests.GetTestMongoDBDSN(t), "pmm-agent")
	require.NoError(t, err)
	disconnectOnCleanup(t, client)

	// Just in case there are old dbs with matching names
	require.NoError(t, cleanUpDBs(t.Context(), t, client))
	t.Cleanup(func() {
		cleanupCtx, cancelCtx := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelCtx()
		assert.NoError(t, cleanUpDBs(cleanupCtx, t, client))
	})

	db := client.Database(dbName)
	createDBWithoutSystemProfile(t, db)

	ctr := New(client, dbName, logrus.WithField("component", "collector-test"))
	docsChan, err := ctr.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(ctr.Stop)

	// Enabling the profiler creates an empty system.profile, which still gives a closed cursor.
	require.NoError(t, db.RunCommand(ctx, bson.D{{Key: "profile", Value: 2}}).Err())
	for i := range docsCount {
		_, err = db.Collection("people").InsertOne(ctx, bson.M{"id": i})
		require.NoError(t, err)
	}

	var inserts int
	for inserts < docsCount {
		select {
		case doc := <-docsChan:
			if doc.Ns == dbName+".people" && doc.Op == "insert" {
				inserts++
			}
		case <-ctx.Done():
			t.Fatalf("collected %d of %d inserts", inserts, docsCount)
		}
	}
}

// TestConnectAndCollectClosedCursor checks that a cursor the server closes because system.profile is missing
// or empty ends the attempt, and the next attempt starts from the same time.
func TestConnectAndCollectClosedCursor(t *testing.T) {
	client, err := createSession(tests.GetTestMongoDBDSN(t), "pmm-agent-test")
	require.NoError(t, err)
	disconnectOnCleanup(t, client)

	// Just in case there are old dbs with matching names
	require.NoError(t, cleanUpDBs(t.Context(), t, client))
	t.Cleanup(func() {
		cleanupCtx, cancelCtx := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelCtx()
		assert.NoError(t, cleanUpDBs(cleanupCtx, t, client))
	})

	for name, createSystemProfile := range map[string]bool{"missing": false, "empty": true} {
		t.Run(name, func(t *testing.T) {
			dbName := "test_closed_cursor_" + name
			db := client.Database(dbName)
			createDBWithoutSystemProfile(t, db)
			if createSystemProfile {
				opts := options.CreateCollection().SetCapped(true).SetSizeInBytes(1 << 20)
				require.NoError(t, db.CreateCollection(t.Context(), "system.profile", opts))
			}

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			startTime := time.Now().Add(-time.Hour)
			next := make(chan time.Time, 1)
			go func() {
				logger := logrus.WithField("component", "collector-test")
				next <- connectAndCollect(ctx, db.Collection("system.profile"), dbName, make(chan proto.SystemProfile),
					make(chan struct{}), sync.NewCond(&sync.Mutex{}), logger, startTime)
			}()

			select {
			case actual := <-next:
				assert.Equal(t, startTime, actual)
			case <-time.After(5 * time.Second):
				t.Fatal("connectAndCollect kept waiting on a closed cursor")
			}
		})
	}
}

// TestCollectorBacksOffWithoutSystemProfile checks that the collector retries less often while system.profile stays missing.
func TestCollectorBacksOffWithoutSystemProfile(t *testing.T) {
	dbName := "test_collector_backoff"

	client, err := createSession(tests.GetTestMongoDBDSN(t), "pmm-agent-test")
	require.NoError(t, err)
	disconnectOnCleanup(t, client)

	// Just in case there are old dbs with matching names
	require.NoError(t, cleanUpDBs(t.Context(), t, client))
	t.Cleanup(func() {
		cleanupCtx, cancelCtx := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelCtx()
		assert.NoError(t, cleanUpDBs(cleanupCtx, t, client))
	})

	createDBWithoutSystemProfile(t, client.Database(dbName))

	var finds atomic.Int32
	opts, err := mongofix.ClientOptionsForDSN(tests.GetTestMongoDBDSN(t))
	require.NoError(t, err)
	opts.SetMonitor(&event.CommandMonitor{
		Started: func(_ context.Context, e *event.CommandStartedEvent) {
			if e.CommandName == "find" {
				finds.Add(1)
			}
		},
	})
	monitored, err := mongo.Connect(t.Context(), opts)
	require.NoError(t, err)
	disconnectOnCleanup(t, monitored)

	ctr := New(monitored, dbName, logrus.WithField("component", "collector-test"))
	_, err = ctr.Start(t.Context())
	require.NoError(t, err)
	<-time.After(8 * time.Second)
	ctr.Stop()

	// Waits of 1, 2 and 4 s fit 4 attempts in 8 s, one more is timing slack; a fixed 1 s wait makes 8.
	assert.LessOrEqual(t, finds.Load(), int32(5))
}

// createDBWithoutSystemProfile creates the database with the profiler disabled, so it has no system.profile,
// and restores the profiling level when the test ends.
func createDBWithoutSystemProfile(t *testing.T, db *mongo.Database) {
	t.Helper()

	var ps ProfilerStatus
	require.NoError(t, db.RunCommand(t.Context(), bson.D{{Key: "profile", Value: -1}}).Decode(&ps))
	require.NoError(t, db.RunCommand(t.Context(), bson.D{{Key: "profile", Value: 0}}).Err())
	t.Cleanup(func() {
		cmdCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		assert.NoError(t, db.RunCommand(cmdCtx, bson.D{{Key: "profile", Value: ps.Was}}).Err())
	})

	_, err := db.Collection("people").InsertOne(t.Context(), bson.M{})
	require.NoError(t, err)

	names, err := db.ListCollectionNames(t.Context(), bson.M{"name": "system.profile"})
	require.NoError(t, err)
	require.Empty(t, names)
}

func genData(ctx context.Context, client *mongo.Client, maxLoops, maxDocs int) {
	interval := time.Millisecond

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for range maxLoops {
		select {
		case <-ctx.Done():
			return
		default:
		}

		for range maxDocs {
			select {
			case <-ticker.C:
				doc := bson.M{"first_name": "zapp", "last_name": "brannigan"}
				client.Database("test_collector").Collection("people").InsertOne(context.TODO(), doc)
			case <-ctx.Done():
				return
			}
		}

		<-time.After(cursorTimeout)
	}
}

// disconnectOnCleanup closes the client when the test ends. It has to be registered
// right after the client is created so that it runs after the cleanups that still use it.
func disconnectOnCleanup(tb testing.TB, client *mongo.Client) {
	tb.Helper()

	tb.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), mgoTimeoutSessionSync)
		defer cancel()
		assert.NoError(tb, client.Disconnect(ctx))
	})
}

func createSession(dsn string, agentID string) (*mongo.Client, error) {
	ctx, cancel := context.WithTimeout(context.Background(), mgoTimeoutDialInfo)
	defer cancel()

	opts, err := mongofix.ClientOptionsForDSN(dsn)
	if err != nil {
		return nil, err
	}

	opts = opts.
		SetDirect(true).
		SetReadPreference(readpref.Nearest()).
		SetSocketTimeout(mgoTimeoutSessionSocket).
		SetAppName("QAN-mongodb-profiler-" + agentID)

	client, err := mongo.Connect(ctx, opts)
	if err != nil {
		return nil, err
	}

	return client, nil
}

func cleanUpDBs[T testing.TB](ctx context.Context, t T, sess *mongo.Client) error {
	t.Helper()
	dbs, err := sess.ListDatabaseNames(ctx, bson.M{})
	if err != nil {
		return err
	}
	for _, dbname := range dbs {
		if strings.HasPrefix(dbname, "test_") {
			err = sess.Database(dbname).Drop(ctx)
			if err != nil {
				t.Logf("failed to drop database %q: %v", dbname, err)
				continue
			}
		}
	}
	return nil
}
