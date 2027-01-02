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
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	otelv1 "github.com/percona/pmm/api/otel/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/mask"
)

// statusCacheTime limits the more expensive queries, because the UI asks for the status all the time.
const statusCacheTime = time.Minute

// statusRefreshTimeout ends these queries, because the other callers wait for them.
const statusRefreshTimeout = 2 * clickHouseTimeout

// API serves otelv1.OtelService.
type API struct {
	otelv1.UnimplementedOtelServiceServer

	db          *reform.DB
	service     *Service
	cleaner     *Cleaner
	storage     *Storage
	supervisord supervisordService
	now         func() time.Time
	l           *logrus.Entry

	cacheM     sync.Mutex
	cachedAt   time.Time
	topSenders []*otelv1.TopSender
	// datasourceReads is true when the users of the Grafana data source can read the logs.
	datasourceReads bool
}

// APIParams are the dependencies of the API.
type APIParams struct {
	DB          *reform.DB
	Service     *Service
	Cleaner     *Cleaner
	Storage     *Storage
	Supervisord supervisordService
}

// NewAPI returns a new API.
func NewAPI(params APIParams) *API {
	return &API{
		db:          params.DB,
		service:     params.Service,
		cleaner:     params.Cleaner,
		storage:     params.Storage,
		supervisord: params.Supervisord,
		now:         time.Now,
		l:           logrus.WithField("component", "otel"),
	}
}

// GetStatus returns the state of the collector and of the stored logs. Problems with ClickHouse are part of the answer.
func (a *API) GetStatus(ctx context.Context, _ *otelv1.GetStatusRequest) (*otelv1.GetStatusResponse, error) {
	settings, err := a.settings(ctx)
	if err != nil {
		return nil, err
	}
	q := a.db.WithContext(ctx)
	state, err := models.GetOtelState(q)
	if err != nil {
		return nil, err
	}

	res := &otelv1.GetStatusResponse{
		CollectorEnabled: settings.IsOtelCollectorEnabled(),
		CollectorRunning: a.supervisord.ProgramStatus(ctx, collectorProgram) == "RUNNING",
		DiskUsedPercent:  state.DiskUsedPercent,
	}
	if res.CollectorEnabled && state.PauseReason != "" {
		res.IngestPaused = true
		res.IngestPauseReason = state.PauseReason
	}
	a.addStorageStatus(ctx, res)
	return res, nil
}

func (a *API) settings(ctx context.Context) (*models.Settings, error) {
	q := a.db.WithContext(ctx)
	settings, err := models.GetSettings(q)
	if err != nil {
		return nil, err
	}
	err = models.RestoreOtelSettings(q, settings)
	if err != nil {
		return nil, err
	}
	return settings, nil
}

// addStorageStatus adds what ClickHouse says. LastError is the first problem in this order.
func (a *API) addStorageStatus(ctx context.Context, res *otelv1.GetStatusResponse) {
	var problems []string
	defer func() {
		if len(problems) != 0 {
			res.LastError = problems[0]
		}
	}()

	err := a.service.EnableError()
	if err != nil && res.CollectorEnabled {
		problems = append(problems, "the OpenTelemetry Collector can't run: "+err.Error())
	}

	err = a.storage.checkTable(ctx, a.storage.main)
	if err != nil {
		if !errors.Is(err, errNoTable) && !errors.Is(err, errAnotherTable) {
			err = fmt.Errorf("PMM can't reach ClickHouse: %w", err)
		}
		// The other queries would only wait for the same error.
		problems = append(problems, err.Error())
		return
	}

	var partsError string
	res.DiskBytes, err = a.storage.diskBytes(ctx)
	if err != nil {
		partsError = clickHouseError(err)
	}

	err = a.storage.probeWriter(ctx)
	if err != nil {
		problems = append(problems, fmt.Sprintf("%s can't insert into %s.%s: %s", a.storage.writerName, a.storage.database, logsTable, err))
	}
	n, exception, queryLogErr := a.storage.refusedInserts(ctx)
	if n > 0 {
		problems = append(problems, fmt.Sprintf("ClickHouse refused %d inserts in the last 10 minutes: %s", n, exception))
	}
	for _, problem := range []string{a.service.LastError(), a.cleaner.LastError(), partsError} {
		if problem != "" {
			problems = append(problems, problem)
		}
	}
	// Any other error is ignored, because an external ClickHouse may keep no query log.
	if isAccessDenied(queryLogErr) {
		problems = append(problems, "PMM can't read system.query_log in ClickHouse")
	}

	// The next caller gets this answer too, so it must not depend on this one still waiting.
	res.TopSenders, res.DatasourceReadsLogs = a.cached(context.WithoutCancel(ctx))
}

func (a *API) cached(ctx context.Context) ([]*otelv1.TopSender, bool) {
	a.cacheM.Lock()
	defer a.cacheM.Unlock()

	now := a.now()
	if now.Sub(a.cachedAt) < statusCacheTime {
		return a.topSenders, a.datasourceReads
	}
	a.cachedAt = now
	ctx, cancel := context.WithTimeout(ctx, statusRefreshTimeout)
	defer cancel()

	var err error
	a.datasourceReads, err = a.storage.probeDatasource(ctx)
	if err != nil {
		a.l.Debugf("Failed to check the data source user: %s.", err)
	}
	a.topSenders, err = a.queryTopSenders(ctx)
	if err != nil {
		a.l.Debugf("Failed to get the top senders: %s.", err)
	}
	return a.topSenders, a.datasourceReads
}

func (a *API) queryTopSenders(ctx context.Context) ([]*otelv1.TopSender, error) {
	counts, err := a.storage.topSenders(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(counts))
	for i, c := range counts {
		ids[i] = c.nodeID
	}
	nodes, err := models.FindNodesByIDs(a.db.WithContext(ctx), ids)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(nodes))
	for _, n := range nodes {
		names[n.NodeID] = n.NodeName
	}
	res := make([]*otelv1.TopSender, len(counts))
	for i, c := range counts {
		res[i] = &otelv1.TopSender{NodeId: c.nodeID, NodeName: names[c.nodeID], Records: c.records}
	}
	return res, nil
}

// Purge deletes all stored logs. It refuses to touch a table that isn't PMM's.
func (a *API) Purge(ctx context.Context, _ *otelv1.PurgeRequest) (*otelv1.PurgeResponse, error) {
	err := a.storage.purge(ctx)
	if err != nil {
		code := codes.Unavailable
		if errors.Is(err, errAnotherTable) {
			code = codes.FailedPrecondition
		}
		return nil, status.Errorf(code, "Failed to delete the logs: %s.", err)
	}
	a.l.Info("All stored logs are deleted.")
	return &otelv1.PurgeResponse{}, nil
}

// TestMasking masks the secrets of a text with the rules in the request, or those in the settings, and stores nothing.
func (a *API) TestMasking(ctx context.Context, req *otelv1.TestMaskingRequest) (*otelv1.TestMaskingResponse, error) {
	settings, err := a.settings(ctx)
	if err != nil {
		return nil, err
	}
	cfg := mask.Config{Names: settings.Otel.MaskNames, Patterns: settings.Otel.MaskPatterns}
	if req.MaskNames != nil {
		cfg.Names = req.MaskNames.Values
	}
	if req.MaskPatterns != nil {
		cfg.Patterns = req.MaskPatterns.Values
	}
	// Repeated rules count once, as when they are saved.
	cfg.Names = slices.Compact(slices.Sorted(slices.Values(cfg.Names)))
	cfg.Patterns = slices.Compact(slices.Sorted(slices.Values(cfg.Patterns)))
	masker, err := mask.New(cfg)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "Invalid argument: otel mask rules: %s.", err)
	}
	return &otelv1.TestMaskingResponse{Text: masker.Text(req.Text)}, nil
}
