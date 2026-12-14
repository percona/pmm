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
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/sirupsen/logrus"
	"go.mongodb.org/mongo-driver/x/mongo/driver/connstring"

	"github.com/percona/pmm/agent/agents"
	mongolog "github.com/percona/pmm/agent/agents/mongodb/mongolog/internal"
	"github.com/percona/pmm/agent/agents/mongodb/shared/report"
	"github.com/percona/pmm/agent/utils/backoff"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
)

const (
	startBackoffMinDelay = 1 * time.Second
	startBackoffMaxDelay = 30 * time.Second
)

// MongoDB extracts performance data from Mongo op log.
type MongoDB struct {
	l       *logrus.Entry
	changes chan agents.Change

	mongolog Mongolog
	backoff  *backoff.Backoff
}

// Params represent Agent parameters.
type Params struct {
	DSN            string
	AgentID        string
	LogFilePrefix  string // for development and testing
	MaxQueryLength int32
}

// New creates new MongoDB QAN service.
func New(params *Params, l *logrus.Entry) (*MongoDB, error) {
	// if dsn is incorrect we should exit immediately as this is not gonna correct itself
	_, err := connstring.Parse(params.DSN)
	if err != nil {
		return nil, err
	}

	return newMongo(params.DSN, l, params), nil
}

func newMongo(mongoDSN string, l *logrus.Entry, params *Params) *MongoDB {
	m := &MongoDB{
		l:       l,
		changes: make(chan agents.Change, 10), //nolint:mnd
		backoff: backoff.New(startBackoffMinDelay, startBackoffMaxDelay),
	}
	m.mongolog = mongolog.New(mongoDSN, l, m, params.AgentID, params.LogFilePrefix, params.MaxQueryLength)
	return m
}

// Run extracts performance data and sends it to the channel until ctx is canceled.
func (m *MongoDB) Run(ctx context.Context) {
	defer func() {
		m.mongolog.Stop()
		m.changes <- agents.Change{Status: inventoryv1.AgentStatus_AGENT_STATUS_DONE}
		close(m.changes)
	}()

	m.changes <- agents.Change{Status: inventoryv1.AgentStatus_AGENT_STATUS_STARTING}

	if !m.start(ctx) {
		m.changes <- agents.Change{Status: inventoryv1.AgentStatus_AGENT_STATUS_STOPPING}
		return
	}

	m.changes <- agents.Change{Status: inventoryv1.AgentStatus_AGENT_STATUS_RUNNING}

	<-ctx.Done()
	m.changes <- agents.Change{Status: inventoryv1.AgentStatus_AGENT_STATUS_STOPPING}
}

// start starts mongolog, retrying with backoff until it starts or ctx is canceled, and reports whether it started.
func (m *MongoDB) start(ctx context.Context) bool {
	var lastErr string
	for {
		err := m.mongolog.Start(ctx)
		if err == nil {
			if lastErr != "" {
				m.l.Info("Mongolog started.")
			}
			return true
		}

		if ctx.Err() != nil {
			return false
		}

		if lastErr == "" {
			m.changes <- agents.Change{Status: inventoryv1.AgentStatus_AGENT_STATUS_WAITING}
		}
		if err.Error() != lastErr {
			m.l.Warnf("Can't start mongolog, retrying: %s", err)
			lastErr = err.Error()
		}

		t := time.NewTimer(m.backoff.Delay())
		select {
		case <-ctx.Done():
			t.Stop()
			return false
		case <-t.C:
		}
	}
}

// Changes returns channel that should be read until it is closed.
func (m *MongoDB) Changes() <-chan agents.Change {
	return m.changes
}

// Write writes MetricsBuckets to pmm-managed
func (m *MongoDB) Write(r *report.Report) error {
	m.changes <- agents.Change{MetricsBucket: r.Buckets}
	return nil
}

// Mongolog represents the internal engine that collects and processes MongoDB log data.
type Mongolog interface {
	// Start begins log collection and processing until the context is canceled.
	Start(ctx context.Context) error
	// Stop halts log collection and processing.
	Stop()
}

// Describe implements prometheus.Collector.
func (m *MongoDB) Describe(_ chan<- *prometheus.Desc) {
	// This method is needed to satisfy interface.
}

// Collect implement prometheus.Collector.
func (m *MongoDB) Collect(_ chan<- prometheus.Metric) {
	// This method is needed to satisfy interface.
}

// check interfaces.
var (
	_ prometheus.Collector = (*MongoDB)(nil)
)
