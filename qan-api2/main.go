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

package main

import (
	"bytes"
	"context"
	"errors"
	_ "expvar" // register /debug/vars
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	_ "net/http/pprof" //nolint:gosec
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"

	"github.com/alecthomas/kingpin/v2"
	grpc_middleware "github.com/grpc-ecosystem/go-grpc-middleware"
	grpc_validator "github.com/grpc-ecosystem/go-grpc-middleware/validator"
	grpc_prometheus "github.com/grpc-ecosystem/go-grpc-prometheus"
	grpc_gateway "github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"github.com/jmoiron/sqlx"
	prom "github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/sirupsen/logrus"
	"golang.org/x/sys/unix"
	"google.golang.org/grpc"
	channelz "google.golang.org/grpc/channelz/service"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/grpclog"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection"

	qanv1 "github.com/percona/pmm/api/qan/v1"
	"github.com/percona/pmm/qan-api2/migrations"
	"github.com/percona/pmm/qan-api2/models"
	aservice "github.com/percona/pmm/qan-api2/services/analytics"
	rservice "github.com/percona/pmm/qan-api2/services/receiver"
	"github.com/percona/pmm/qan-api2/utils/interceptors"
	"github.com/percona/pmm/utils/dsnutils"
	pmmerrors "github.com/percona/pmm/utils/errors"
	"github.com/percona/pmm/utils/logger"
	"github.com/percona/pmm/utils/secretfile"
	"github.com/percona/pmm/utils/sqlmetrics"
	"github.com/percona/pmm/version"
)

const (
	shutdownTimeout = 3 * time.Second
	defaultDsnF     = "clickhouse://%s:%s@%s/%s"
	maxIdleConns    = 5
	maxOpenConns    = 10
)

const (
	// How often retention runs when it is working.
	defaultDropOldPartitionInterval = 24 * time.Hour
	// How soon to try again after the first pass that failed. Short, so that a transient
	// ClickHouse problem costs minutes rather than a whole day of retention. It doubles with
	// each consecutive failure, up to defaultDropOldPartitionInterval.
	retentionRetryInterval = 5 * time.Minute
)

// Outcome of one pass of the retention loop. A rising failed count is how an operator learns
// that nothing is deleting anything, which otherwise only shows up much later as a full disk.
var mRetentionPasses = prom.NewCounterVec(prom.CounterOpts{
	Namespace: "qan_api2",
	Subsystem: "retention",
	Name:      "passes_total",
	Help:      "Total number of data retention passes by outcome.",
}, []string{"result"})

const (
	retentionApplied = "applied"
	retentionFailed  = "failed"
)

// runGRPCServer runs gRPC server until context is canceled, then gracefully stops it.
func runGRPCServer(ctx context.Context, db *sqlx.DB, mbm *models.MetricsBucket, bind string) {
	l := logrus.WithField("component", "gRPC")
	lis, err := net.Listen("tcp", bind)
	if err != nil {
		l.Fatalf("Cannot start gRPC server on: %v", err)
	}
	l.Infof("Starting server on http://%s/ ...", bind)

	rm := models.NewReporter(db)
	mm := models.NewMetrics(db)
	grpcServer := grpc.NewServer(
		// Do not increase that value. If larger requests are required (there are errors in logs),
		// implement request slicing on pmm-managed side:
		// send B/N requests with N buckets in each instead of 1 huge request with B buckets.
		grpc.MaxRecvMsgSize(20*1024*1024), //nolint:mnd

		grpc.UnaryInterceptor(grpc_middleware.ChainUnaryServer(
			interceptors.Unary,
			grpc_validator.UnaryServerInterceptor(),
		)),
		grpc.StreamInterceptor(grpc_middleware.ChainStreamServer(
			interceptors.Stream,
			grpc_validator.StreamServerInterceptor(),
		)),
	)

	aserv := aservice.NewService(db, rm, mm)
	qanv1.RegisterCollectorServiceServer(grpcServer, rservice.NewService(mbm))
	qanv1.RegisterQANServiceServer(grpcServer, aserv)
	reflection.Register(grpcServer)

	if l.Logger.GetLevel() >= logrus.DebugLevel {
		l.Debug("Reflection and channelz are enabled.")
		channelz.RegisterChannelzServiceToServer(grpcServer)

		l.Debug("RPC response latency histogram enabled.")
		grpc_prometheus.EnableHandlingTimeHistogram()
	}

	// run server until it is stopped gracefully or not
	go func() {
		for {
			err = grpcServer.Serve(lis)
			if err == nil || errors.Is(err, grpc.ErrServerStopped) {
				break
			}
			l.Errorf("Failed to serve: %s", err)
		}
		l.Info("Server stopped.")
	}()

	<-ctx.Done()

	// try to stop server gracefully, then not
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout) //nolint:contextcheck
	go func() {
		<-ctx.Done()
		grpcServer.Stop()
	}()
	grpcServer.GracefulStop()
	cancel()
}

// runJSONServer runs gRPC-gateway until context is canceled, then gracefully stops it.
func runJSONServer(ctx context.Context, grpcBindF, jsonBindF string) {
	l := logrus.WithField("component", "JSON")
	l.Infof("Starting server on http://%s/ ...", jsonBindF)

	marshaller := &grpc_gateway.JSONPb{
		UseEnumNumbers:  false,
		EmitUnpopulated: false, // PMM-14566
		UseProtoNames:   true,
		Indent:          "  ",
		DiscardUnknown:  true,
	}

	proxyMux := grpc_gateway.NewServeMux(
		grpc_gateway.WithIncomingHeaderMatcher(customMatcher),
		grpc_gateway.WithMetadata(gatewayAnnotator),
		grpc_gateway.WithMarshalerOption(grpc_gateway.MIMEWildcard, marshaller),
		grpc_gateway.WithRoutingErrorHandler(pmmerrors.PMMRoutingErrorHandler),
	)
	opts := []grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}

	type registrar func(context.Context, *grpc_gateway.ServeMux, string, []grpc.DialOption) error
	for _, r := range []registrar{
		qanv1.RegisterQANServiceHandlerFromEndpoint,
	} {
		err := r(ctx, proxyMux, grpcBindF, opts)
		if err != nil {
			l.Panic(err)
		}
	}

	mux := http.NewServeMux()
	mux.Handle("/", proxyMux)

	server := &http.Server{ //nolint:gosec
		Addr:     jsonBindF,
		ErrorLog: log.New(logrus.StandardLogger().WriterLevel(logrus.ErrorLevel), "runJSONServer: ", 0),
		Handler:  mux,
	}
	go func() {
		err := server.ListenAndServe()
		if !errors.Is(err, http.ErrServerClosed) {
			l.Panic(err)
		}
		l.Println("Server stopped.")
	}()

	<-ctx.Done()
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	err := server.Shutdown(ctx) //nolint:contextcheck
	if err != nil {
		l.Errorf("Failed to shutdown gracefully: %s \n", err)
		_ = server.Close()
	}
	cancel()
}

// runDebugServer runs debug server until context is canceled, then gracefully stops it.
func runDebugServer(ctx context.Context, debugBindF string) {
	handler := promhttp.HandlerFor(prom.DefaultGatherer, promhttp.HandlerOpts{
		ErrorLog:      logrus.WithField("component", "metrics"),
		ErrorHandling: promhttp.ContinueOnError,
	})
	http.Handle("/debug/metrics", promhttp.InstrumentMetricHandler(prom.DefaultRegisterer, handler))

	l := logrus.WithField("component", "debug")

	handlers := []string{
		"/debug/metrics",  // by http.Handle above
		"/debug/vars",     // by expvar
		"/debug/requests", // by golang.org/x/net/trace imported by google.golang.org/grpc
		"/debug/events",   // by golang.org/x/net/trace imported by google.golang.org/grpc
		"/debug/pprof",    // by net/http/pprof
	}
	for i, h := range handlers {
		handlers[i] = "http://" + debugBindF + h
	}

	var buf bytes.Buffer
	err := template.Must(template.New("debug").Parse(`
	<html>
	<body>
	<ul>
	{{ range . }}
		<li><a href="{{ . }}">{{ . }}</a></li>
	{{ end }}
	</ul>
	</body>
	</html>
	`)).Execute(&buf, handlers)
	if err != nil {
		l.Panic(err)
	}
	http.HandleFunc("/debug", func(rw http.ResponseWriter, _ *http.Request) {
		_, _ = rw.Write(buf.Bytes())
	})
	l.Infof("Starting server on http://%s/debug\nRegistered handlers:\n\t%s", debugBindF, strings.Join(handlers, "\n\t"))

	server := &http.Server{ //nolint:gosec
		Addr:     debugBindF,
		ErrorLog: log.New(logrus.StandardLogger().WriterLevel(logrus.ErrorLevel), "runDebugServer: ", 0),
	}
	go func() {
		err := server.ListenAndServe()
		if !errors.Is(err, http.ErrServerClosed) {
			l.Panic(err)
		}
		l.Info("Server stopped.")
	}()

	<-ctx.Done()
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	err = server.Shutdown(ctx) //nolint:contextcheck
	if err != nil {
		l.Errorf("Failed to shutdown gracefully: %s", err)
	}
	cancel()
}

// seedRetentionCounters gives every outcome a zero series from the start, so that an increase()
// over a condition that has never happened reads as zero rather than as no data.
func seedRetentionCounters() {
	for _, result := range []string{retentionApplied, retentionFailed} {
		mRetentionPasses.WithLabelValues(result)
	}
}

// runRetentionLoop calls drop for partitions older than the retention period every interval,
// until ctx is canceled. A pass that failed is retried after retry instead, which doubles with
// each consecutive failure up to interval.
//
// Every replica runs one of these against the same ClickHouse. Once a rollout completes they all
// share one retention period, and DROP PARTITION is a no-op once the partition is gone, so the
// repeated work is harmless. During a rolling upgrade that changes the period they do disagree:
// a replica still on the old, shorter period drops partitions the new one was meant to keep, and
// those cannot be recovered.
//
// Nothing here can fail loudly on its own: a node that never applies retention shows up much
// later as a full disk. So every pass records its outcome in mRetentionPasses, and the first
// failures are retried in minutes rather than waited out for a day.
func runRetentionLoop(ctx context.Context, interval, retry time.Duration, drop func(context.Context) error) {
	l := logrus.WithField("component", "retention")
	backoff := retry

	for {
		start := time.Now()
		result := retentionApplied

		err := drop(ctx)
		if ctx.Err() != nil {
			// Our own shutdown cut the pass short. Reporting that as a retention problem
			// would send an operator looking for a fault that is not there, and "will
			// retry" would be a lie: the loop is about to return.
			return
		}

		// Measured from the start of the iteration, so the cadence does not slip by however
		// long the drop took.
		deadline := start.Add(interval)
		if err != nil {
			result = retentionFailed
			l.WithError(err).WithField("retry_in", backoff).Error("Failed to apply data retention, will retry.")
			// The retry is measured from the end of the failed pass instead. A drop that
			// took longer to fail than the retry interval would otherwise be retried with
			// no delay at all, turning a degraded ClickHouse into a tight retry loop.
			deadline = time.Now().Add(backoff)
			// Nothing here can tell a transient failure from a permanent one, and a
			// partition that can never be dropped would otherwise keep a once-a-day task
			// running every few minutes for good, on every replica. Growing the delay back
			// towards the normal interval keeps the short retry for the transient case and
			// lets a stuck one settle, with the failed counter still carrying the signal.
			backoff = min(backoff+backoff, interval)
		} else {
			backoff = retry
		}
		mRetentionPasses.WithLabelValues(result).Inc()

		t := time.NewTimer(time.Until(deadline))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// clickhouseDSN returns the ClickHouse DSN, with the password read from passwordFile when that is set.
func clickhouseDSN(user, password, passwordFile, addr, database string) (string, error) {
	if passwordFile != "" {
		var err error
		password, err = secretfile.Read(passwordFile)
		if err != nil {
			return "", fmt.Errorf("failed to read the ClickHouse password: %w", err)
		}
	}
	u := url.URL{
		Scheme: "clickhouse",
		User:   url.UserPassword(user, password),
		Host:   addr,
		Path:   database,
	}
	return u.String(), nil
}

func main() {
	log.SetFlags(0)

	kingpin.Version(version.ShortInfo())
	kingpin.HelpFlag.Short('h')
	grpcBindF := kingpin.Flag("grpc-bind", "GRPC bind address and port").Default("127.0.0.1:9911").String()
	jsonBindF := kingpin.Flag("json-bind", "JSON bind address and port").Default("127.0.0.1:9922").String()
	debugBindF := kingpin.Flag("listen-debug-addr", "Debug server listen address").Default("127.0.0.1:9933").String()
	dataRetentionF := kingpin.Flag("data-retention", "QAN data Retention (in days)").Default("30").Uint()
	dsnF := kingpin.Flag("dsn", "ClickHouse database DSN. Can be overridden with database/host/port options").Default(defaultDsnF).String()
	clickhouseDatabaseF := kingpin.Flag("clickhouse-name", "ClickHouse database name").Default("pmm").Envar("PMM_CLICKHOUSE_DATABASE").String()
	clickhouseOtelDatabaseF := kingpin.Flag("clickhouse-otel-name", "ClickHouse database name for OpenTelemetry data").
		Default("otel").Envar("PMM_CLICKHOUSE_OTEL_DATABASE").String()
	clickhouseAddrF := kingpin.Flag("clickhouse-addr", "ClickHouse database address").Default("127.0.0.1:9000").Envar("PMM_CLICKHOUSE_ADDR").String()
	clickhouseUserF := kingpin.Flag("clickhouse-user", "ClickHouse database user").Default("default").Envar("PMM_CLICKHOUSE_USER").String()
	clickhousePasswordF := kingpin.Flag("clickhouse-password", "ClickHouse database user password").Default("clickhouse").Envar("PMM_CLICKHOUSE_PASSWORD").String()
	clickhousePasswordFileF := kingpin.Flag("clickhouse-password-file", "File with the ClickHouse database user password, preferred over --clickhouse-password").
		Envar("PMM_CLICKHOUSE_PASSWORD_FILE").String()

	clickhouseIsClusterF := kingpin.Flag("clickhouse-cluster", "Is ClickHouse a cluster").Default("false").Envar("PMM_CLICKHOUSE_IS_CLUSTER").Bool()
	clickhouseClusterNameF := kingpin.Flag("clickhouse-cluster-name", "ClickHouse cluster name").Default("").Envar("PMM_CLICKHOUSE_CLUSTER_NAME").String()
	clickhouseNodesF := kingpin.Flag("clickhouse-nodes", "Comma-separated ClickHouse replica hosts (PMM HA)").Default("").Envar("PMM_CLICKHOUSE_NODES").String()

	debugF := kingpin.Flag("debug", "Enable debug logging").Bool()
	traceF := kingpin.Flag("trace", "Enable trace logging (implies debug)").Bool()

	kingpin.Parse()

	logger.SetupGlobalLogger()

	logrus.Printf("%s.", version.ShortInfo())
	logrus.Printf("Clickhouse address: %s", *clickhouseAddrF)

	if *debugF {
		logrus.SetLevel(logrus.DebugLevel)
	}
	if *traceF {
		logrus.SetLevel(logrus.TraceLevel)
		grpclog.SetLoggerV2(&logger.GRPC{Entry: logrus.WithField("component", "grpclog")})
		logrus.SetReportCaller(true)
	}
	logrus.Infof("Log level: %s.", logrus.GetLevel())

	l := logrus.WithField("component", "main")
	ctx, cancel := context.WithCancel(context.Background())
	ctx = logger.Set(ctx, "main")
	defer l.Info("Done.")

	dsn := *dsnF
	if dsn == defaultDsnF {
		var err error
		dsn, err = clickhouseDSN(*clickhouseUserF, *clickhousePasswordF, *clickhousePasswordFileF, *clickhouseAddrF, *clickhouseDatabaseF)
		if err != nil {
			l.Fatalf("Cannot build the ClickHouse DSN: %s.", err)
		}
	}
	l.Info("DSN: ", dsnutils.RedactDSN(dsn))

	chNodes, err := openNodes(dsn, *clickhouseNodesF)
	if err != nil {
		l.Fatalf("ClickHouse nodes: %v", err)
	}
	db := NewDB(dsn, maxIdleConns, maxOpenConns, *clickhouseIsClusterF, *clickhouseClusterNameF, chNodes)
	prom.MustRegister(sqlmetrics.NewCollector("clickhouse", "qan-api2", db.DB))

	seedRetentionCounters()
	prom.MustRegister(mRetentionPasses)

	// handle termination signals
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, unix.SIGTERM, unix.SIGINT)
	go func() {
		s := <-signals
		signal.Stop(signals)
		l.Infof("Got %s, shutting down...\n", unix.SignalName(s.(unix.Signal))) //nolint:forcetypeassert
		cancel()
	}()

	var wg sync.WaitGroup

	// run ingestion in a separate goroutine
	mbm := models.NewMetricsBucket(db)
	prom.MustRegister(mbm)
	mbmCtx, mbmCancel := context.WithCancel(context.Background())

	wg.Go(func() {
		mbm.Run(mbmCtx)
	})

	wg.Add(1)
	go func() {
		defer func() {
			// stop ingestion only after gRPC server is fully stopped to properly insert the last batch
			mbmCancel()
			wg.Done()
		}()
		runGRPCServer(ctx, db, mbm, *grpcBindF)
	}()

	wg.Go(func() {
		runJSONServer(ctx, *grpcBindF, *jsonBindF)
	})

	wg.Go(func() {
		runDebugServer(ctx, *debugBindF)
	})

	wg.Go(func() {
		runRetentionLoop(ctx, defaultDropOldPartitionInterval, retentionRetryInterval, func(ctx context.Context) error {
			return DropOldPartition(ctx, db, *clickhouseDatabaseF, *dataRetentionF)
		})
	})

	otelDB := replicatedDB{name: *clickhouseOtelDatabaseF, rowsTable: "logs", ownTable: migrations.OtelMigrationsTable}
	databasesChecked := make(chan struct{}, 1)
	// Not in wg: its migrations can't be canceled, and a ClickHouse that doesn't answer must not hold up the shutdown.
	go runOtelSetupLoop(ctx, logrus.WithField("component", "otel-db"), otelSetupRetryInterval, databasesChecked, func(ctx context.Context) error {
		return setupOtelDB(ctx, dsn, otelDB, *clickhouseIsClusterF, *clickhouseClusterNameF, chNodes)
	})

	if len(chNodes) > 0 {
		wg.Go(func() {
			runPmmRepairLoop(ctx, haNodesURL, chNodes, []replicatedDB{{name: *clickhouseDatabaseF, rowsTable: "metrics"}, otelDB}, databasesChecked)
		})
	}

	wg.Wait()
}

// customMatcher allows to pass custom headers to the backend gRPC server.
func customMatcher(key string) (string, bool) {
	switch key {
	case models.LBACHeaderName:
		return key, true
	default:
		return grpc_gateway.DefaultHeaderMatcher(key)
	}
}

// gatewayAnnotator is used to annotate the gRPC request with metadata from the HTTP request.
func gatewayAnnotator(_ context.Context, req *http.Request) metadata.MD {
	md := metadata.MD{}
	if filters := req.Header.Get(models.LBACHeaderName); filters != "" {
		md.Set(strings.ToLower(models.LBACHeaderName), filters)
		return md
	}
	return nil
}
