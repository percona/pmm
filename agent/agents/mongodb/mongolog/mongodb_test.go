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
	"errors"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/agent/utils/backoff"
	"github.com/percona/pmm/agent/utils/templates"
	"github.com/percona/pmm/agent/utils/tests"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
)

func TestMongoRun(t *testing.T) {
	testdata, err := filepath.Abs("../../../testdata/mongo")
	require.NoError(t, err)
	sslDSNTemplate, files := tests.GetTestMongoDBWithSSLDSN(t, "../../..")
	tempDir := t.TempDir()
	sslDSN, err := templates.RenderDSN(sslDSNTemplate, files, tempDir)
	require.NoError(t, err)
	for _, params := range []*Params{
		{
			DSN:           "mongodb://root:root-password@127.0.0.1:27017/admin",
			AgentID:       "test",
			LogFilePrefix: testdata,
		},
		{
			DSN:           sslDSN,
			AgentID:       "test",
			LogFilePrefix: testdata,
		},
	} {
		m, err := New(params, logrus.WithField("test", t.Name()))
		require.NoError(t, err)

		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		go m.Run(ctx)

		// collect only status changes, skip QAN data
		var actual []inventoryv1.AgentStatus
		for c := range m.Changes() {
			if c.Status != inventoryv1.AgentStatus_AGENT_STATUS_UNSPECIFIED {
				actual = append(actual, c.Status)
			}
		}

		expected := []inventoryv1.AgentStatus{
			inventoryv1.AgentStatus_AGENT_STATUS_STARTING,
			inventoryv1.AgentStatus_AGENT_STATUS_RUNNING,
			inventoryv1.AgentStatus_AGENT_STATUS_STOPPING,
			inventoryv1.AgentStatus_AGENT_STATUS_DONE,
		}
		assert.Equal(t, expected, actual)
	}
}

func TestMongoRunUnreachable(t *testing.T) {
	goroutines := runtime.NumGoroutine()

	m, err := New(&Params{
		DSN:     "mongodb://127.0.0.1:1/admin?serverSelectionTimeoutMS=10",
		AgentID: "test",
	}, logrus.WithField("test", t.Name()))
	require.NoError(t, err)
	m.backoff = backoff.New(time.Millisecond, time.Millisecond)

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	go m.Run(ctx)

	expected := []inventoryv1.AgentStatus{
		inventoryv1.AgentStatus_AGENT_STATUS_STARTING,
		inventoryv1.AgentStatus_AGENT_STATUS_WAITING,
		inventoryv1.AgentStatus_AGENT_STATUS_STOPPING,
		inventoryv1.AgentStatus_AGENT_STATUS_DONE,
	}
	assert.Equal(t, expected, collectStatuses(t, m, func(inventoryv1.AgentStatus) {}))

	// Each failed attempt must leave no MongoDB client behind.
	for deadline := time.Now().Add(5 * time.Second); runtime.NumGoroutine() > goroutines && time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
	}
	assert.LessOrEqual(t, runtime.NumGoroutine(), goroutines)
}

func TestMongoRunRetriesStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	ml := newMockMongolog(t)
	ml.On("Start", ctx).Return(errors.New("connection refused")).Twice()
	ml.On("Start", ctx).Return(errors.New("auth error")).Once()
	ml.On("Start", ctx).Return(nil).Once()
	ml.On("Stop").Once()

	logger, hook := logrustest.NewNullLogger()
	logger.SetLevel(logrus.DebugLevel)
	m := newMongo("mongodb://127.0.0.1:27017/admin", logrus.NewEntry(logger), &Params{AgentID: "test"})
	m.mongolog = ml
	m.backoff = backoff.New(time.Millisecond, time.Millisecond)
	go m.Run(ctx)

	actual := collectStatuses(t, m, func(s inventoryv1.AgentStatus) {
		if s == inventoryv1.AgentStatus_AGENT_STATUS_RUNNING {
			cancel()
		}
	})

	expected := []inventoryv1.AgentStatus{
		inventoryv1.AgentStatus_AGENT_STATUS_STARTING,
		inventoryv1.AgentStatus_AGENT_STATUS_WAITING,
		inventoryv1.AgentStatus_AGENT_STATUS_RUNNING,
		inventoryv1.AgentStatus_AGENT_STATUS_STOPPING,
		inventoryv1.AgentStatus_AGENT_STATUS_DONE,
	}
	assert.Equal(t, expected, actual)

	entries := hook.AllEntries()
	logs := make([]string, 0, len(entries))
	for _, e := range entries {
		logs = append(logs, e.Level.String()+": "+e.Message)
	}
	expectedLogs := []string{
		"warning: Can't start mongolog, retrying: connection refused",
		"warning: Can't start mongolog, retrying: auth error",
		"info: Mongolog started.",
	}
	assert.Equal(t, expectedLogs, logs)
}

func TestMongoRunStopsWhileWaiting(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	ml := newMockMongolog(t)
	ml.On("Start", ctx).Return(errors.New("connection refused")).Once()
	ml.On("Stop").Once()

	m := newMongo("mongodb://127.0.0.1:27017/admin", logrus.WithField("test", t.Name()), &Params{AgentID: "test"})
	m.mongolog = ml
	m.backoff = backoff.New(time.Hour, time.Hour)
	go m.Run(ctx)

	actual := collectStatuses(t, m, func(s inventoryv1.AgentStatus) {
		if s == inventoryv1.AgentStatus_AGENT_STATUS_WAITING {
			cancel()
		}
	})

	expected := []inventoryv1.AgentStatus{
		inventoryv1.AgentStatus_AGENT_STATUS_STARTING,
		inventoryv1.AgentStatus_AGENT_STATUS_WAITING,
		inventoryv1.AgentStatus_AGENT_STATUS_STOPPING,
		inventoryv1.AgentStatus_AGENT_STATUS_DONE,
	}
	assert.Equal(t, expected, actual)
}

func TestMongoRunCanceledWhileStarting(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	ml := newMockMongolog(t)
	ml.On("Start", ctx).Run(func(mock.Arguments) { cancel() }).Return(context.Canceled).Once()
	ml.On("Stop").Once()

	m := newMongo("mongodb://127.0.0.1:27017/admin", logrus.WithField("test", t.Name()), &Params{AgentID: "test"})
	m.mongolog = ml
	go m.Run(ctx)

	expected := []inventoryv1.AgentStatus{
		inventoryv1.AgentStatus_AGENT_STATUS_STARTING,
		inventoryv1.AgentStatus_AGENT_STATUS_STOPPING,
		inventoryv1.AgentStatus_AGENT_STATUS_DONE,
	}
	assert.Equal(t, expected, collectStatuses(t, m, func(inventoryv1.AgentStatus) {}))
}

// collectStatuses returns the statuses m reports until it is done, passing each to onStatus as it arrives.
func collectStatuses(t *testing.T, m *MongoDB, onStatus func(inventoryv1.AgentStatus)) []inventoryv1.AgentStatus {
	t.Helper()

	var actual []inventoryv1.AgentStatus
	timeout := time.After(10 * time.Second)
	for {
		select {
		case c, ok := <-m.Changes():
			if !ok {
				return actual
			}
			actual = append(actual, c.Status)
			onStatus(c.Status)
		case <-timeout:
			require.FailNow(t, "agent did not finish", "statuses so far: %v", actual)
		}
	}
}
