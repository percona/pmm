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
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	prom "github.com/prometheus/client_golang/prometheus"
	"github.com/sirupsen/logrus"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

const (
	cleanInterval = 2 * time.Minute
	// While OTEL is off, and until the first check is stored. The collector waits for that check.
	firstCheckInterval = 10 * time.Second
)

// Cleaner enforces the retention and the size cap of the stored data, and decides whether ingest has to pause.
type Cleaner struct {
	db      *reform.DB
	storage *Storage
	// externalDefaultPasswords means that the collector can't run, see Params.
	externalDefaultPasswords bool
	now                      func() time.Time
	trigger                  chan struct{}
	l                        *logrus.Entry

	lastError atomic.Pointer[string]

	overCap           prom.Gauge
	ingestPaused      prom.Gauge
	unreachable       prom.Gauge
	droppedPartitions *prom.CounterVec
}

// NewCleaner returns a new cleaner.
func NewCleaner(db *reform.DB, storage *Storage, externalDefaultPasswords bool) *Cleaner {
	c := &Cleaner{
		db:                       db,
		storage:                  storage,
		externalDefaultPasswords: externalDefaultPasswords,
		now:                      time.Now,
		trigger:                  make(chan struct{}, 1),
		l:                        logrus.WithField("component", "otel-cleaner"),
		overCap: prom.NewGauge(prom.GaugeOpts{
			Name: "pmm_managed_otel_over_cap",
			Help: "1 if the OpenTelemetry data of today alone is larger than max_disk_gb.",
		}),
		ingestPaused: prom.NewGauge(prom.GaugeOpts{
			Name: "pmm_managed_otel_ingest_paused",
			Help: "1 if PMM Server paused the ingest of OpenTelemetry data.",
		}),
		unreachable: prom.NewGauge(prom.GaugeOpts{
			Name: "pmm_managed_otel_cleaner_unreachable_replicas",
			Help: "Number of ClickHouse replicas that did not answer or refused the last check of the OpenTelemetry data.",
		}),
		droppedPartitions: prom.NewCounterVec(prom.CounterOpts{
			Name: "pmm_managed_otel_dropped_partitions_total",
			Help: "Total number of daily partitions of OpenTelemetry data that PMM Server deleted, by reason.",
		}, []string{"reason"}),
	}
	// Without a first value of 0, increase() misses the first deletion.
	for _, reason := range []string{dropRetention, dropCap, dropDisk} {
		c.droppedPartitions.WithLabelValues(reason)
	}
	return c
}

func (c *Cleaner) metrics() []prom.Collector {
	return []prom.Collector{c.overCap, c.ingestPaused, c.unreachable, c.droppedPartitions}
}

// Describe implements prom.Collector.
func (c *Cleaner) Describe(ch chan<- *prom.Desc) {
	for _, m := range c.metrics() {
		m.Describe(ch)
	}
}

// Collect implements prom.Collector.
func (c *Cleaner) Collect(ch chan<- prom.Metric) {
	for _, m := range c.metrics() {
		m.Collect(ch)
	}
}

func (c *Cleaner) clearGauges() {
	for _, g := range []prom.Gauge{c.overCap, c.ingestPaused, c.unreachable} {
		g.Set(0)
	}
}

// Trigger asks for a pass now instead of at the next interval.
func (c *Cleaner) Trigger() {
	select {
	case c.trigger <- struct{}{}:
	default:
	}
}

// LastError returns the error of the last pass, or "" when it succeeded.
func (c *Cleaner) LastError() string {
	e := c.lastError.Load()
	if e == nil {
		return ""
	}
	return *e
}

// Run checks the stored data until ctx is done. In HA, it must run on the leader only.
func (c *Cleaner) Run(ctx context.Context) {
	// Another replica reports from then on.
	defer func() {
		c.clearGauges()
		c.lastError.Store(nil)
	}()

	for {
		evaluated, err := c.pass(ctx)
		if ctx.Err() != nil {
			return
		}
		var text string
		if err != nil {
			text = strings.ReplaceAll(clickHouseError(err), "\n", "; ")
		}
		// The texts aren't compared, because a port or a connection ID in them changes each time.
		failed := c.LastError() != ""
		switch {
		case text != "" && !failed:
			c.l.Errorf("Failed to check the stored OpenTelemetry data, retrying: %s.", text)
		case text == "" && failed:
			c.l.Info("The check of the stored OpenTelemetry data works again.")
		}
		c.lastError.Store(&text)

		interval := cleanInterval
		if !evaluated {
			interval = firstCheckInterval
		}
		select {
		case <-ctx.Done():
			return
		case <-c.trigger:
		case <-time.After(interval):
		}
	}
}

// pass does all checks once. It returns false while OTEL is off or the collector still waits for the first check.
func (c *Cleaner) pass(ctx context.Context) (bool, error) {
	q := c.db.WithContext(ctx)
	settings, err := models.GetSettings(q)
	if err != nil {
		return false, err
	}
	err = models.RestoreOtelSettings(q, settings)
	if err != nil {
		return false, err
	}
	state, err := models.GetOtelState(q)
	if err != nil {
		return false, err
	}
	if !settings.IsOtelCollectorEnabled() || c.externalDefaultPasswords {
		// Another PMM Server may use the same database, so nothing is deleted.
		c.clearGauges()
		if state.EvaluatedAt == nil {
			return false, nil
		}
		// What the last check found can be wrong when OTEL is on again.
		checkedBefore := state.EvaluatedAt
		state.EvaluatedAt = nil
		return false, models.SaveOtelState(q, state, checkedBefore)
	}

	var errs []error
	readsLogs, err := c.storage.probeDatasource(ctx)
	if err != nil {
		err = fmt.Errorf("failed to check the data source user: %w", err)
		if state.EvaluatedAt == nil {
			return false, err
		}
		errs = append(errs, err)
		readsLogs = state.PauseReason == models.OtelPausedByDatasource
	}

	state.DiskPaused = state.DiskPaused && settings.IsOtelDiskPauseEnabled()
	disksRead := false
	foreign, err := c.foreignTable(ctx, state)
	if !foreign {
		disksRead, err = c.clean(ctx, settings, state)
		foreign = errors.Is(err, errAnotherTable)
	}
	errs = append(errs, err)

	reason := ""
	switch {
	case readsLogs:
		reason = models.OtelPausedByDatasource
	case foreign:
		reason = models.OtelPausedByForeignTable
	case state.DiskPaused:
		reason = models.OtelPausedByDisk
	}
	c.setPauseReason(state, reason)
	// The collector waits for a check that knows how full the disks are.
	checkedBefore := state.EvaluatedAt
	if disksRead || checkedBefore != nil || !settings.IsOtelDiskPauseEnabled() {
		state.EvaluatedAt = new(c.now())
	}
	err = models.SaveOtelState(q, state, checkedBefore)
	if err != nil {
		return false, errors.Join(append(errs, err)...)
	}
	return state.EvaluatedAt != nil, errors.Join(errs...)
}

// foreignTable returns true with the reason while the logs table isn't PMM's. Without an answer, the last one counts.
func (c *Cleaner) foreignTable(ctx context.Context, state *models.OtelState) (bool, error) {
	err := c.storage.checkTable(ctx, c.storage.main)
	switch {
	case errors.Is(err, errAnotherTable):
		return true, err
	case err == nil, errors.Is(err, errNoTable), state.PauseReason != models.OtelPausedByForeignTable:
		// The other queries of the pass report a problem of ClickHouse.
		return false, nil
	default:
		return true, fmt.Errorf("failed to check the logs table: %w", err)
	}
}

func (c *Cleaner) setPauseReason(state *models.OtelState, reason string) {
	paused := 0.0
	if reason != "" {
		paused = 1
	}
	c.ingestPaused.Set(paused)

	switch reason {
	case state.PauseReason:
	case "":
		c.l.Info("Ingest of OpenTelemetry data resumes.")
	default:
		c.l.Warnf("Ingest of OpenTelemetry data pauses, reason: %s.", reason)
	}
	state.PauseReason = reason
}

// clean drops what has to go, and updates in state how full the disks are and whether that pauses ingest. It returns
// whether it read the disks of a replica.
func (c *Cleaner) clean(ctx context.Context, settings *models.Settings, state *models.OtelState) (bool, error) {
	hosts, readErr := c.storage.stored(ctx)
	unanswered := len(c.storage.hosts) - len(hosts)
	c.unreachable.Set(float64(unanswered))
	if readErr != nil {
		readErr = fmt.Errorf("failed to read the stored partitions: %w", readErr)
	}
	if len(hosts) == 0 {
		return false, readErr
	}
	today, err := c.storage.today(ctx)
	if err != nil {
		return false, errors.Join(readErr, fmt.Errorf("failed to read the day from ClickHouse: %w", err))
	}

	plan := PlanCleanup(CleanupInput{
		Partitions:          largestPartitions(hosts),
		LogsRetentionDays:   settings.Otel.LogsRetentionDays,
		TracesRetentionDays: settings.Otel.TracesRetentionDays,
		MaxDiskGB:           settings.Otel.MaxDiskGB,
		Today:               today,
	})
	overCap := 0.0
	if plan.OverCap {
		overCap = 1
	}
	c.overCap.Set(overCap)
	dropErr := c.drop(ctx, plan.Drop, hosts)

	missing := unanswered
	var disks []Disk
	var disksErr error
	for _, h := range hosts {
		disks = append(disks, h.disks...)
		if h.disksErr != nil {
			missing++
			disksErr = cmp.Or(disksErr, fmt.Errorf("failed to read the disks: %w", h.disksErr))
		}
	}
	// A replica without a result can be the one with the full disk.
	keep := state.DiskPaused && missing > 0
	disksRead := missing < len(c.storage.hosts)
	if !keep && disksRead {
		state.DiskUsedPercent = 0
	}
	for _, d := range disks {
		state.DiskUsedPercent = max(state.DiskUsedPercent, uint32(percent(d.used(), d.Total)))
	}

	state.DiskPaused = keep || PlanPause(disks, state.DiskPaused, settings.IsOtelDiskPauseEnabled())
	if state.DiskPaused && dropErr == nil {
		dropErr = c.drop(ctx, planRoom(hosts, today), hosts)
	}
	var keepErr error
	if keep && unanswered > 0 {
		keepErr = fmt.Errorf("ingest stays paused until all ClickHouse replicas answer: %d of %d did not", unanswered, len(c.storage.hosts))
	}
	return disksRead, errors.Join(readErr, dropErr, disksErr, keepErr)
}

// drop drops the partitions and updates hosts. A partition that ClickHouse refuses to drop doesn't stop the others.
func (c *Cleaner) drop(ctx context.Context, partitions []PlannedDrop, hosts []hostData) error {
	var errs []error
	for _, p := range partitions {
		err := c.storage.dropPartition(ctx, p.Partition)
		if err != nil {
			errs = append(errs, fmt.Errorf("failed to drop partition %s of %s.%s: %w", p.ID, c.storage.database, p.Table, err))
			if isRefused(err) {
				continue
			}
			break
		}
		c.droppedPartitions.WithLabelValues(p.Reason).Inc()
		c.l.Infof("Dropped partition %s of %s.%s, reason: %s.", p.ID, c.storage.database, p.Table, p.Reason)
		for i := range hosts {
			hosts[i].markDropped(p.Partition)
		}
	}
	return errors.Join(errs...)
}

// partitionKey is the same for a partition on all hosts and disks.
type partitionKey struct{ table, id string }

func (p Partition) key() partitionKey { return partitionKey{p.Table, p.ID} }

// largestPartitions returns each partition once, with its size on the host where it is the largest.
func largestPartitions(hosts []hostData) []Partition {
	var keys []partitionKey
	largest := make(map[partitionKey]Partition)
	for _, h := range hosts {
		sizes := make(map[partitionKey]uint64)
		for _, p := range h.partitions {
			sizes[p.key()] += p.Bytes
		}
		for _, p := range h.partitions {
			old, ok := largest[p.key()]
			if !ok {
				keys = append(keys, p.key())
			}
			p.Bytes = max(old.Bytes, sizes[p.key()])
			largest[p.key()] = p
		}
	}
	res := make([]Partition, len(keys))
	for i, k := range keys {
		res[i] = largest[k]
	}
	return res
}

// planRoom returns what has to go until no disk of any host is too full, each partition once.
func planRoom(hosts []hostData, today time.Time) []PlannedDrop {
	var res []PlannedDrop
	seen := make(map[partitionKey]struct{})
	for _, h := range hosts {
		for _, d := range h.disks {
			for _, p := range PlanMakeRoom(h.partitions, d, today) {
				_, ok := seen[p.key()]
				if !ok {
					seen[p.key()] = struct{}{}
					res = append(res, PlannedDrop{Partition: p, Reason: dropDisk})
				}
			}
		}
	}
	return res
}
