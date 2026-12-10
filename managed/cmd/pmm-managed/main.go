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
// Package main provides the entry point for the update application.
package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	_ "expvar" // register /debug/vars
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	_ "net/http/pprof" //nolint:gosec // register /debug/pprof
	"net/url"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/alecthomas/kingpin/v2"
	grpc_middleware "github.com/grpc-ecosystem/go-grpc-middleware"
	grpc_validator "github.com/grpc-ecosystem/go-grpc-middleware/validator"
	grpc_gateway "github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	metrics "github.com/prometheus/client_golang/api"
	v1 "github.com/prometheus/client_golang/api/prometheus/v1"
	prom "github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/sirupsen/logrus"
	"golang.org/x/sync/semaphore"
	"golang.org/x/sys/unix"
	"google.golang.org/grpc"
	"google.golang.org/grpc/backoff"
	channelz "google.golang.org/grpc/channelz/service"
	"google.golang.org/grpc/credentials/insecure"
	// Installing the gzip encoding registers it as an available compressor.
	// GRPC will automatically negotiate and use gzip if the client supports it.
	_ "google.golang.org/grpc/encoding/gzip"
	"google.golang.org/grpc/grpclog"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/reflection"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	accesscontrolv1 "github.com/percona/pmm/api/accesscontrol/v1beta1"
	actionsv1 "github.com/percona/pmm/api/actions/v1"
	advisorsv1 "github.com/percona/pmm/api/advisors/v1"
	agentpb "github.com/percona/pmm/api/agent/pb"
	agentv1 "github.com/percona/pmm/api/agent/v1"
	alertingv1 "github.com/percona/pmm/api/alerting/v1"
	backupv1 "github.com/percona/pmm/api/backup/v1"
	dumpv1beta1 "github.com/percona/pmm/api/dump/v1beta1"
	hav1 "github.com/percona/pmm/api/ha/v1"
	inventoryv1 "github.com/percona/pmm/api/inventory/v1"
	logsv1 "github.com/percona/pmm/api/logs/v1"
	managementv1 "github.com/percona/pmm/api/management/v1"
	omv1 "github.com/percona/pmm/api/om/v1"
	rtav1 "github.com/percona/pmm/api/realtimeanalytics/v1"
	serverv1 "github.com/percona/pmm/api/server/v1"
	userv1 "github.com/percona/pmm/api/user/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/adre"
	"github.com/percona/pmm/managed/services/agents"
	agentgrpc "github.com/percona/pmm/managed/services/agents/grpc"
	"github.com/percona/pmm/managed/services/aiagents"
	"github.com/percona/pmm/managed/services/alerting"
	"github.com/percona/pmm/managed/services/autoinvestigate"
	"github.com/percona/pmm/managed/services/backup"
	"github.com/percona/pmm/managed/services/checks"
	"github.com/percona/pmm/managed/services/config" //nolint:staticcheck
	"github.com/percona/pmm/managed/services/dump"
	"github.com/percona/pmm/managed/services/grafana"
	"github.com/percona/pmm/managed/services/ha"
	"github.com/percona/pmm/managed/services/inventory"
	inventorygrpc "github.com/percona/pmm/managed/services/inventory/grpc"
	"github.com/percona/pmm/managed/services/investigations"
	logsservice "github.com/percona/pmm/managed/services/logs"
	"github.com/percona/pmm/managed/services/management"
	managementbackup "github.com/percona/pmm/managed/services/management/backup"
	"github.com/percona/pmm/managed/services/management/common"
	managementdump "github.com/percona/pmm/managed/services/management/dump"
	managementgrpc "github.com/percona/pmm/managed/services/management/grpc"
	"github.com/percona/pmm/managed/services/mcp"
	"github.com/percona/pmm/managed/services/minio"
	"github.com/percona/pmm/managed/services/nomad"
	"github.com/percona/pmm/managed/services/om"
	"github.com/percona/pmm/managed/services/qan"
	"github.com/percona/pmm/managed/services/realtimeanalytics"
	"github.com/percona/pmm/managed/services/scheduler"
	"github.com/percona/pmm/managed/services/server"
	"github.com/percona/pmm/managed/services/slackbot"
	"github.com/percona/pmm/managed/services/supervisord"
	"github.com/percona/pmm/managed/services/telemetry"
	"github.com/percona/pmm/managed/services/user"
	"github.com/percona/pmm/managed/services/versioncache"
	"github.com/percona/pmm/managed/services/victoriametrics"
	"github.com/percona/pmm/managed/services/vmalert"
	"github.com/percona/pmm/managed/utils/clean"
	"github.com/percona/pmm/managed/utils/distribution"
	"github.com/percona/pmm/managed/utils/encryption"
	pkgenv "github.com/percona/pmm/managed/utils/env"
	"github.com/percona/pmm/managed/utils/envvars"
	"github.com/percona/pmm/managed/utils/interceptors"
	platformClient "github.com/percona/pmm/managed/utils/platform"
	"github.com/percona/pmm/managed/utils/secrets"
	pmmerrors "github.com/percona/pmm/utils/errors"
	"github.com/percona/pmm/utils/logger"
	"github.com/percona/pmm/utils/sqlmetrics"
	"github.com/percona/pmm/version"
)

var (
	interfaceToBind = envvars.GetInterfaceToBind()
	gRPCAddr        = net.JoinHostPort(interfaceToBind, "7771")
	http1Addr       = net.JoinHostPort(interfaceToBind, "7772")
	debugAddr       = net.JoinHostPort(interfaceToBind, "7773")
)

const (
	shutdownTimeout    = 3 * time.Second
	gRPCMessageMaxSize = 100 * 1024 * 1024

	// Must not exceed pmm-agent's keepalive ping interval, see PMM-15200.
	keepaliveEnforcementMinTime = 20 * time.Second

	cleanInterval  = 10 * time.Minute
	cleanOlderThan = 30 * time.Minute

	advisorHistoryCleanInterval = time.Hour

	defaultContextTimeout = 10 * time.Second
	pProfProfileDuration  = 30 * time.Second
	pProfTraceDuration    = 10 * time.Second

	clickhouseMaxIdleConns = 5
	clickhouseMaxOpenConns = 10

	distributionInfoFilePath = "/srv/pmm-distribution"
	osInfoFilePath           = "/proc/version"
)

var pprofSemaphore = semaphore.NewWeighted(1)

func addLogsHandler(mux *http.ServeMux, logs *server.Logs) {
	l := logrus.WithField("component", "logs.zip")

	mux.HandleFunc("/v1/server/logs.zip", func(rw http.ResponseWriter, req *http.Request) {
		var lineCount int64
		contextTimeout := defaultContextTimeout
		// increase context timeout if pprof query parameter exist in request
		pprofQueryParameter, err := strconv.ParseBool(req.FormValue("pprof"))
		if err != nil {
			l.Debug("Unable to read 'pprof' query param. Using default: pprof=false")
		}
		var pprofConfig *server.PprofConfig
		if pprofQueryParameter {
			if !pprofSemaphore.TryAcquire(1) {
				rw.WriteHeader(http.StatusLocked)
				_, err := rw.Write([]byte("Pprof is already running. Please try again later."))
				if err != nil {
					l.Errorf("%+v", err)
				}
				return
			}
			defer pprofSemaphore.Release(1)

			contextTimeout += pProfProfileDuration + pProfTraceDuration
			pprofConfig = &server.PprofConfig{
				ProfileDuration: pProfProfileDuration,
				TraceDuration:   pProfTraceDuration,
			}
		}

		lc := req.FormValue("line-count")
		if lc != "" {
			lineCount, err = strconv.ParseInt(lc, 10, 32)
			if err != nil {
				l.Error(err)
				http.Error(rw, fmt.Sprintf("Unable to parse line-count parameter: %s", err), http.StatusBadRequest)
				return
			}
		}

		// fail-safe
		ctx, cancel := context.WithTimeout(req.Context(), contextTimeout)
		defer cancel()

		filename := fmt.Sprintf("pmm-server_%s.zip", time.Now().UTC().Format("2006-01-02_15-04"))
		rw.Header().Set(`Access-Control-Allow-Origin`, `*`)
		rw.Header().Set(`Content-Type`, `application/zip`)
		rw.Header().Set(`Content-Disposition`, `attachment; filename="`+filename+`"`)

		ctx = logger.Set(ctx, "logs")
		err = logs.Zip(ctx, rw, pprofConfig, int(lineCount))
		if err != nil {
			l.Errorf("%+v", err)
		}
	})
}

func addAdreHandlers(ctx context.Context, mux *http.ServeMux, db *reform.DB, grafanaClient adre.GrafanaAuth, vm v1.API, ch adre.ClickHousePools) {
	h := adre.NewHandlers(db, grafanaClient, vm, ch)
	h.SetChatInvestigator(investigations.NewHandlers(db))
	go h.SyncShippedDeployment(ctx)
	mux.HandleFunc("/v1/adre/settings", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			h.GetSettings(w, r)
		case http.MethodPost:
			h.PostSettings(w, r)
		default:
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/v1/adre/models", h.GetModels)
	mux.HandleFunc("/v1/adre/chat", h.PostChat)
	mux.HandleFunc("/v1/adre/alerts", h.GetAlerts)
	mux.HandleFunc("/v1/adre/qan-insights", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			h.GetQanInsights(w, r)
		case http.MethodPost:
			h.PostQanInsights(w, r)
		default:
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/v1/adre/qan-insights/servicenow", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		h.PostQanInsightsServiceNow(w, r)
	})
	mux.HandleFunc("/v1/adre/conversations", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			h.ListConversations(w, r)
		case http.MethodPost:
			h.CreateConversation(w, r)
		default:
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/v1/adre/conversations/", h.ServeConversationSubroutes)
	mux.HandleFunc("/v1/adre/deployment", h.ServeDeploymentSubroutes)
	mux.HandleFunc("/v1/adre/deployment/", h.ServeDeploymentSubroutes)
	mux.HandleFunc("/v1/adre/messages/search", h.SearchMessages)
	mux.HandleFunc("/v1/adre/usage/summary", h.GetUsageSummary)
	mux.HandleFunc("/v1/adre/usage/events", h.GetUsageEvents)
	mux.HandleFunc("/v1/adre/usage/", h.ServeUsageSubroutes)
	mux.HandleFunc("/v1/adre/metrics/snapshot", h.PostMetricsSnapshot)
	mux.HandleFunc("/v1/adre/clickhouse/query", h.PostClickHouseQuery)
}

func addInvestigationsHandlers(mux *http.ServeMux, db *reform.DB) {
	h := investigations.NewHandlers(db)
	mux.Handle("/v1/investigations", h)
	mux.Handle("/v1/investigations/", h)
}

type gRPCServerDeps struct {
	db                        *reform.DB
	ha                        *ha.Service
	checksService             *checks.Service
	config                    *config.Config
	agentsRegistry            *agents.Registry
	handler                   *agents.Handler
	actions                   *agents.ActionsService
	agentService              *agents.AgentService
	jobsService               *agents.JobsService
	connectionCheck           *agents.ConnectionChecker
	serviceInfoBroker         *agents.ServiceInfoBroker
	agentsStateUpdater        *agents.StateUpdater
	externalExporterStatusSvc *agents.ExternalExporterStatusService
	grafanaClient             *grafana.Client
	templatesService          *alerting.Service
	backupService             *backup.Service
	dumpService               *dump.Service
	compatibilityService      *backup.CompatibilityService
	backupRemovalService      *backup.RemovalService
	pbmPITRService            *backup.PBMPITRService
	vmClient                  *metrics.Client
	minioClient               *minio.Client
	settings                  *models.Settings
	platformClient            *platformClient.Client
	schedulerService          *scheduler.Service
	supervisord               *supervisord.Service
	server                    *server.Server
	versionCache              *versioncache.Service
	vmdb                      *victoriametrics.Service
	vmalert                   *vmalert.Service
	otelClickhouse            *sql.DB
	internalNodePrefixes      []string

	omService *om.Service
}

// parseNodeNamePrefixes splits a comma-separated list of Node name prefixes.
func parseNodeNamePrefixes(value string) []string {
	var prefixes []string
	for p := range strings.SplitSeq(value, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			prefixes = append(prefixes, p)
		}
	}

	return prefixes
}

// runGRPCServer runs gRPC server until context is canceled, then gracefully stops it.
func runGRPCServer(ctx context.Context, deps *gRPCServerDeps) {
	l := logrus.WithField("component", "gRPC")
	l.Infof("Starting server on http://%s/ ...", gRPCAddr)

	grpcMetrics := interceptors.NewServerMetricsWithExtension(&interceptors.GRPCMetricsExtension{})
	prom.MustRegister(grpcMetrics)

	gRPCServer := grpc.NewServer(
		grpc.MaxRecvMsgSize(gRPCMessageMaxSize),

		// Allow pmm-agent's keepalive pings (sent every 30s on a quiet connection, see PMM-15200)
		// instead of the default 5-minute minimum that kicks such clients with "too_many_pings".
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             keepaliveEnforcementMinTime,
			PermitWithoutStream: true,
		}),

		grpc.UnaryInterceptor(grpc_middleware.ChainUnaryServer(
			interceptors.UnaryAdd(grpcMetrics.UnaryServerInterceptor()),
			interceptors.UnaryServiceEnabledInterceptor(),
			grpc_validator.UnaryServerInterceptor(),
		)),
		grpc.StreamInterceptor(grpc_middleware.ChainStreamServer(
			interceptors.Stream(grpcMetrics.StreamServerInterceptor()),
			interceptors.StreamServiceEnabledInterceptor(),
			grpc_validator.StreamServerInterceptor(),
		)),
	)

	if l.Logger.GetLevel() >= logrus.DebugLevel {
		l.Debug("Reflection and channelz are enabled.")
		reflection.Register(gRPCServer)
		channelz.RegisterChannelzServiceToServer(gRPCServer)

		l.Debug("RPC response latency histogram enabled.")
		grpcMetrics.EnableHandlingTimeHistogram()
	}
	serverv1.RegisterServerServiceServer(gRPCServer, deps.server)
	agentv1.RegisterAgentServiceServer(gRPCServer, agentgrpc.NewAgentServer(deps.handler))
	agentpb.RegisterAgentServer(gRPCServer, agentgrpc.NewAgentPBServer(deps.handler))

	nodesSvc := inventory.NewNodesService(deps.db, deps.agentsRegistry, deps.agentsStateUpdater, deps.vmdb, deps.grafanaClient)
	agentsSvc := inventory.NewAgentsService(
		deps.db, deps.agentsRegistry, deps.agentsStateUpdater,
		deps.vmdb, deps.connectionCheck, deps.serviceInfoBroker, deps.agentService,
	)

	mgmtBackupService := managementbackup.NewBackupsService(
		deps.db, deps.backupService,
		deps.compatibilityService, deps.schedulerService,
		deps.backupRemovalService, deps.pbmPITRService,
	)
	mgmtRestoreService := managementbackup.NewRestoreService(deps.db, deps.backupService, deps.schedulerService)
	mgmtServices := common.NewMgmtServices(mgmtBackupService, mgmtRestoreService)

	servicesSvc := inventory.NewServicesService(
		deps.db, deps.agentsRegistry, deps.agentsStateUpdater,
		deps.vmdb, deps.versionCache, mgmtServices,
	)
	inventoryv1.RegisterNodesServiceServer(gRPCServer, inventorygrpc.NewNodesServer(nodesSvc))
	inventoryv1.RegisterServicesServiceServer(gRPCServer, inventorygrpc.NewServicesServer(servicesSvc))
	inventoryv1.RegisterAgentsServiceServer(gRPCServer, inventorygrpc.NewAgentsServer(agentsSvc))

	managementSvc := management.NewManagementService(
		deps.db, deps.agentsRegistry, deps.agentsStateUpdater,
		deps.connectionCheck, deps.serviceInfoBroker, deps.vmdb,
		deps.versionCache, deps.grafanaClient, v1.NewAPI(*deps.vmClient), mgmtServices,
		deps.internalNodePrefixes,
		deps.ha.Params().Enabled,
	)

	managementv1.RegisterManagementServiceServer(gRPCServer, managementSvc)
	actionsv1.RegisterActionsServiceServer(gRPCServer, managementgrpc.NewActionsServer(deps.actions, deps.db))
	advisorsv1.RegisterAdvisorServiceServer(gRPCServer, management.NewChecksAPIService(deps.checksService))

	accesscontrolv1.RegisterAccessControlServiceServer(gRPCServer, management.NewAccessControlService(deps.db))

	alertingv1.RegisterAlertingServiceServer(gRPCServer, deps.templatesService)

	backupv1.RegisterBackupServiceServer(gRPCServer, mgmtBackupService)
	backupv1.RegisterLocationsServiceServer(gRPCServer, managementbackup.NewLocationsService(deps.db, deps.minioClient))
	backupv1.RegisterRestoreServiceServer(gRPCServer, mgmtRestoreService)

	dumpv1beta1.RegisterDumpServiceServer(gRPCServer, managementdump.New(deps.db, deps.grafanaClient, deps.dumpService))

	userv1.RegisterUserServiceServer(gRPCServer, user.NewUserService(deps.db, deps.grafanaClient))

	hav1.RegisterHAServiceServer(gRPCServer, ha.NewHAServer(deps.ha))

	omv1.RegisterOmServiceServer(gRPCServer, deps.omService)

	// Register RTA service with in-memory store
	rtaStore := realtimeanalytics.NewStore()
	rtaSvc := realtimeanalytics.NewService(deps.db, deps.agentsRegistry, deps.agentsStateUpdater, rtaStore)
	rtav1.RegisterRealtimeAnalyticsServiceServer(gRPCServer, rtaSvc)
	rtav1.RegisterCollectorServiceServer(gRPCServer, rtaSvc)

	logsv1.RegisterLogsServiceServer(gRPCServer, logsservice.New(deps.otelClickhouse, deps.db))

	// Start RTA store cleanup goroutine
	go rtaStore.Run(ctx)

	// run server until it is stopped gracefully or not
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", gRPCAddr)
	if err != nil {
		l.Fatal(err)
	}
	go func() {
		for {
			err = gRPCServer.Serve(listener)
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
		gRPCServer.Stop()
	}()
	gRPCServer.GracefulStop()
	cancel()
}

type http1ServerDeps struct {
	logs          *server.Logs
	authServer    *grafana.AuthServer
	db            *reform.DB
	grafanaClient *grafana.Client
	vmClient      *metrics.Client
	clickhouse    adre.ClickHousePools
	mcpHandler    http.Handler
	aiAgents      *aiagents.Service
}

// runHTTP1Server runs grpc-gateway and other HTTP 1.1 APIs (like auth_request and logs.zip)
// until context is canceled, then gracefully stops it.
func runHTTP1Server(ctx context.Context, deps *http1ServerDeps) {
	l := logrus.WithField("component", "JSON")
	l.Infof("Starting server on http://%s/ ...", http1Addr)

	marshaller := &grpc_gateway.JSONPb{
		UseEnumNumbers:  false,
		EmitUnpopulated: true,
		UseProtoNames:   true,
		Indent:          "  ",
		DiscardUnknown:  true,
	}

	proxyMux := grpc_gateway.NewServeMux(
		grpc_gateway.WithMarshalerOption(grpc_gateway.MIMEWildcard, marshaller),
		grpc_gateway.WithErrorHandler(pmmerrors.PMMHTTPErrorHandler),
		grpc_gateway.WithRoutingErrorHandler(pmmerrors.PMMRoutingErrorHandler),
		grpc_gateway.WithIncomingHeaderMatcher(func(key string) (string, bool) {
			// nginx sets X-Proxy-Filter for users with label-based access filters (see auth_server.go).
			if strings.EqualFold(key, "X-Proxy-Filter") {
				return "x-proxy-filter", true
			}
			return grpc_gateway.DefaultHeaderMatcher(key)
		}),
	)

	opts := []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(gRPCMessageMaxSize)),
	}

	// Create a shared gRPC connection for handlers that use Register*Handler
	sharedConn, err := grpc.NewClient(gRPCAddr, opts...)
	if err != nil {
		l.Fatal(err)
	}
	go func() {
		<-ctx.Done()
		err := sharedConn.Close()
		if err != nil {
			l.Errorf("Failed to close the shared gRPC connection: %s", err)
		}
	}()

	// Register services using Register*Handler
	type registrar func(context.Context, *grpc_gateway.ServeMux, *grpc.ClientConn) error
	for _, r := range []registrar{
		serverv1.RegisterServerServiceHandler,

		inventoryv1.RegisterNodesServiceHandler,
		inventoryv1.RegisterServicesServiceHandler,
		inventoryv1.RegisterAgentsServiceHandler,

		managementv1.RegisterManagementServiceHandler,
		actionsv1.RegisterActionsServiceHandler,
		advisorsv1.RegisterAdvisorServiceHandler,
		accesscontrolv1.RegisterAccessControlServiceHandler,

		alertingv1.RegisterAlertingServiceHandler,

		backupv1.RegisterBackupServiceHandler,
		backupv1.RegisterLocationsServiceHandler,
		backupv1.RegisterRestoreServiceHandler,

		dumpv1beta1.RegisterDumpServiceHandler,

		omv1.RegisterOmServiceHandler,

		rtav1.RegisterRealtimeAnalyticsServiceHandler,

		logsv1.RegisterLogsServiceHandler,

		userv1.RegisterUserServiceHandler,

		hav1.RegisterHAServiceHandler,
	} {
		err := r(ctx, proxyMux, sharedConn)
		if err != nil {
			l.Fatal(err)
		}
	}

	mux := http.NewServeMux()
	addLogsHandler(mux, deps.logs)
	addAdreHandlers(ctx, mux, deps.db, deps.grafanaClient, v1.NewAPI(*deps.vmClient), deps.clickhouse)
	go adre.RunAdreChatRetentionLoop(ctx, deps.db, logrus.WithField("component", "adre-retention"), 24*time.Hour) //nolint:mnd
	mux.Handle(aiagents.APIPrefix+"/", deps.aiAgents.Handler())
	mux.Handle(aiagents.APIPrefix+"/mcp", deps.aiAgents.AppDBMCPHandler())
	mux.Handle(aiagents.APIPrefix+"/mcp/", deps.aiAgents.AppDBMCPHandler())
	mux.Handle("/v1/grafana/render", grafana.NewLegacyGETRenderGoneHandler())
	mux.Handle("/v1/grafana/render/resolve", grafana.NewResolveHandler(deps.grafanaClient))
	mux.Handle("/v1/grafana/observability-map", grafana.NewObservabilityMapHandler(deps.grafanaClient))
	mux.Handle("/v1/grafana/render/blob/", grafana.NewBlobHandler())
	addInvestigationsHandlers(mux, deps.db)
	mux.Handle("/auth_request", deps.authServer)
	mux.Handle("/mcp", deps.mcpHandler)
	mux.Handle("/mcp/", deps.mcpHandler)
	mux.Handle("/", proxyMux)

	server := &http.Server{ //nolint:gosec
		Addr:     http1Addr,
		ErrorLog: log.New(os.Stderr, "runJSONServer: ", 0),
		Handler:  mux,
	}
	go func() {
		err := server.ListenAndServe()
		if !errors.Is(err, http.ErrServerClosed) {
			l.Fatal(err)
		}
		l.Info("Server stopped.")
	}()

	<-ctx.Done()
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout) //nolint:contextcheck
	err = server.Shutdown(ctx)
	if err != nil {
		l.Errorf("Failed to shutdown gracefully: %s", err)
	}
	cancel()
}

// runDebugServer runs debug server until context is canceled, then gracefully stops it.
// TODO merge with HTTP1 server? https://jira.percona.com/browse/PMM-4326
func runDebugServer(ctx context.Context) {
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
		handlers[i] = "http://" + debugAddr + h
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
		l.Fatal(err)
	}
	http.HandleFunc("/debug", func(rw http.ResponseWriter, _ *http.Request) {
		_, _ = rw.Write(buf.Bytes())
	})
	l.Infof("Starting server on http://%s/debug\nRegistered handlers:\n\t%s", debugAddr, strings.Join(handlers, "\n\t"))

	server := &http.Server{ //nolint:gosec
		Addr:     debugAddr,
		ErrorLog: log.New(os.Stderr, "runDebugServer: ", 0),
	}
	go func() {
		err := server.ListenAndServe()
		if !errors.Is(err, http.ErrServerClosed) {
			l.Fatal(err)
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

type setupDeps struct {
	sqlDB       *sql.DB
	ha          *ha.Service
	supervisord *supervisord.Service
	vmdb        *victoriametrics.Service
	vmalert     *vmalert.Service
	server      *server.Server
	provisioner *alerting.Provisioner
	l           *logrus.Entry
}

// setup performs setup tasks that depend on database.
func setup(ctx context.Context, deps *setupDeps) bool {
	l := reform.NewPrintfLogger(deps.l.Debugf)
	db := reform.NewDB(deps.sqlDB, postgresql.Dialect, l)

	// log and ignore validation errors; fail on other errors
	deps.l.Infof("Updating settings...")
	env := os.Environ()
	sort.Strings(env)
	if errs := deps.server.UpdateSettingsFromEnv(ctx, env); len(errs) != 0 {
		// This should be impossible in the normal workflow.
		// An invalid environment variable must be caught with pmm-managed-init
		// and the docker run must be terminated.
		deps.l.Errorln("Failed to update settings from environment:")
		for _, e := range errs {
			deps.l.Errorln(e)
		}
		return false
	}

	// Runs after UpdateSettingsFromEnv above, which has already written grafana.ini and started
	// Grafana, so the rules are usually applied by restarting it rather than by being in place
	// first. Moving this earlier would avoid that restart but would read the settings before the
	// environment has been applied to them, so the Percona Alerting gate could see a stale value.
	// It only asks the provisioner's own goroutine for the work, because applying can mean waiting
	// minutes for Grafana, and nothing here may hold up the servers that start after setup.
	deps.l.Infof("Requesting provisioning of built-in alert rules...")
	deps.provisioner.ProvisionAtStartup()

	deps.l.Infof("Updating supervisord configuration...")
	settings, err := models.GetSettings(db.Querier)
	if err != nil {
		deps.l.Warnf("Failed to get settings: %s.", err)
		return false
	}
	err = deps.supervisord.UpdateConfiguration(settings)
	if err != nil {
		deps.l.Warnf("Failed to update supervisord configuration: %s.", err)
		return false
	}

	deps.l.Infof("Checking VictoriaMetrics...")
	err = deps.vmdb.IsReady(ctx)
	if err != nil {
		deps.l.Warnf("Failed to check VictoriaMetrics readiness: %+v.", err)
		return false
	}
	deps.vmdb.RequestConfigurationUpdate()

	deps.l.Infof("Checking VMAlert...")
	err = deps.vmalert.IsReady(ctx)
	if err != nil {
		deps.l.Warnf("VMAlert problem: %+v.", err)
		return false
	}
	deps.vmalert.RequestConfigurationUpdate()

	deps.l.Info("Setup completed.")
	return true
}

func getQANClient(sqlDB *sql.DB, dbName, qanAPIAddr string) *qan.Client {
	bc := backoff.DefaultConfig
	bc.MaxDelay = time.Second

	opts := []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithConnectParams(grpc.ConnectParams{
			Backoff: bc,
		}),
		grpc.WithUserAgent("pmm-managed/" + version.Version),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(gRPCMessageMaxSize),
			// Wait for connection to be ready before sending RPC calls
			grpc.WaitForReady(true),
		),
	}

	conn, err := grpc.NewClient(qanAPIAddr, opts...)
	if err != nil {
		logrus.Fatalf("Failed to connect QAN API %s: %s.", qanAPIAddr, err)
	}

	l := logrus.WithField("component", "reform/qan")
	reformL := sqlmetrics.NewReform("postgres", dbName+"/qan", l.Tracef)
	prom.MustRegister(reformL)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reformL)
	return qan.NewClient(conn, db)
}

func migrateDB(ctx context.Context, sqlDB *sql.DB, params models.SetupDBParams) {
	l := logrus.WithField("component", "migration")
	params.Logf = l.Debugf
	params.SetupFixtures = models.SetupFixtures

	const timeout = 5 * time.Minute
	timeoutCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		select {
		case <-timeoutCtx.Done():
			l.Fatalf("Could not migrate DB: timeout")
		default:
		}
		l.Infof("Migrating database...")
		_, err := models.SetupDB(timeoutCtx, sqlDB, params)
		if err == nil {
			l.Infof("Database migration completed.")
			return
		}
		if errors.Is(err, models.ErrEncryptionKeyMismatch) {
			// Retrying cannot help, and nothing was written: stop until the right key is in place.
			if params.HANodeID != "" {
				l.Fatalf("%s. Every PMM Server node in an HA cluster must use the same encryption key: "+
					"copy %s from a node that works and restart this one.", err, encryption.DefaultKeyPath())
			}
			l.Fatalf("%s.", err)
		}

		l.Warnf("Failed to migrate database: %s.", err)
		time.Sleep(time.Second)
	}
}

// newClickhouseDB return a new Clickhouse db.
func newClickhouseDB(dsn string, maxIdleConns, maxOpenConns int) (*sql.DB, error) {
	db, err := sql.Open("clickhouse", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open connection to QAN DB: %w", err)
	}

	db.SetConnMaxLifetime(0)
	db.SetMaxIdleConns(maxIdleConns)
	db.SetMaxOpenConns(maxOpenConns)

	return db, nil
}

// readCredential returns secrets.Value, warning when the default applies and exiting when a resolved credential can't
// be read, because with the default pmm-managed would reset its database password.
func readCredential(l *logrus.Entry, value string, name secrets.Name, defaultValue string) string {
	v, err := secrets.Value(value, name, defaultValue)
	switch {
	case errors.Is(err, secrets.ErrNotResolved):
		l.Warnf("Credential %s has no file in %s, so PMM Server uses the default value.", name, secrets.Dir)
	case err != nil:
		l.Fatalf("Cannot read credential %s: %s.", name, err)
	}
	return v
}

func main() { //nolint:gocognit,maintidx,cyclop
	// empty version breaks much of pmm-managed logic
	if version.Version == "" {
		panic("pmm-managed version is not set during build.")
	}

	log.SetFlags(0)
	log.SetPrefix("stdlog: ")

	kingpin.Version(version.FullInfo())
	kingpin.HelpFlag.Short('h')

	// Base URL only: each consumer appends its own /api/apps/<module> path.
	// When unset, om.ResolveExtensions fills both in for the side-car PMM_ENABLE_EXTENSIONS provisions.
	extensionsURLF := kingpin.Flag("extensions-url", "Base URL of the PMM Extensions API, e.g. http://127.0.0.1:8000").
		Envar("PMM_EXTENSIONS_URL").String()
	extensionsTokenF := kingpin.Flag("extensions-token", "Bearer token for the PMM Extensions API").
		Envar("PMM_EXTENSIONS_TOKEN").String()

	victoriaMetricsURLF := kingpin.Flag("victoriametrics-url", "VictoriaMetrics base URL").Envar("PMM_VM_URL").
		Default(models.VMBaseURL).String()
	victoriaMetricsVMAlertURLF := kingpin.Flag("victoriametrics-vmalert-url", "VictoriaMetrics VMAlert base URL").Envar("PMM_VM_ALERT_URL").
		Default("http://127.0.0.1:8880/").String()
	victoriaMetricsConfigF := kingpin.Flag("victoriametrics-config", "VictoriaMetrics scrape configuration file path").
		Default("/etc/victoriametrics-promscrape.yml").String()

	grafanaAddrF := kingpin.Flag("grafana-addr", "Grafana HTTP API address").Default("127.0.0.1:3000").String()
	qanAPIAddrF := kingpin.Flag("qan-api-addr", "QAN API gRPC API address").Default("127.0.0.1:9911").String()

	postgresAddrF := kingpin.Flag("postgres-addr", "PostgreSQL address").
		Default(models.DefaultPostgreSQLAddr).
		Envar("PMM_POSTGRES_ADDR").
		String()
	postgresDBNameF := kingpin.Flag("postgres-name", "PostgreSQL database name").
		Default("pmm-managed").
		Envar("PMM_POSTGRES_DBNAME").
		String()
	postgresDBUsernameF := kingpin.Flag("postgres-username", "PostgreSQL database username").
		Default("pmm-managed").
		Envar("PMM_POSTGRES_USERNAME").
		String()
	postgresSSLModeF := kingpin.Flag("postgres-ssl-mode", "PostgreSQL SSL mode").
		Default(models.DisableSSLMode).
		Envar("PMM_POSTGRES_SSL_MODE").
		Enum(models.DisableSSLMode, models.RequireSSLMode, models.VerifyCaSSLMode, models.VerifyFullSSLMode)
	postgresSSLCAPathF := kingpin.Flag("postgres-ssl-ca-path", "PostgreSQL SSL CA root certificate path").
		Envar("PMM_POSTGRES_SSL_CA_PATH").
		String()
	postgresDBPasswordF := kingpin.Flag("postgres-password", "PostgreSQL database password; read from "+secrets.Dir+" when unset").
		Envar("PMM_POSTGRES_DBPASSWORD").
		String()
	postgresSSLKeyPathF := kingpin.Flag("postgres-ssl-key-path", "PostgreSQL SSL key path").
		Envar("PMM_POSTGRES_SSL_KEY_PATH").
		String()
	postgresSSLCertPathF := kingpin.Flag("postgres-ssl-cert-path", "PostgreSQL SSL certificate path").
		Envar("PMM_POSTGRES_SSL_CERT_PATH").
		String()

	haEnabled := kingpin.Flag("ha-enable", "Enable HA").
		Envar("PMM_HA_ENABLE").
		Bool()
	// The built-in alert rules are rendered from the shipped templates while pmm-managed starts, so
	// they are configured here rather than in the settings table: changing an environment variable
	// means recreating the container, which is exactly when the rules are written anyway.
	haAlertsEnabled := kingpin.Flag("enable-ha-alerts", "Provision the built-in High Availability alert rules").
		Envar("PMM_ENABLE_HA_ALERTS").
		Default("true").
		Bool()
	componentAlertsEnabled := kingpin.Flag("enable-component-alerts", "Provision the built-in alert rules for PMM Server's own components").
		Envar("PMM_ENABLE_COMPONENT_ALERTS").
		Default("true").
		Bool()
	haNodeID := kingpin.Flag("ha-node-id", "HA Node ID").
		Envar("PMM_HA_NODE_ID").
		String()
	haAdvertiseAddress := kingpin.Flag("ha-advertise-address", "HA Advertise address").
		Envar("PMM_HA_ADVERTISE_ADDRESS").
		String()
	haPeers := kingpin.Flag("ha-peers", "HA Peers").
		Envar("PMM_HA_PEERS").
		String()
	haRaftPort := kingpin.Flag("ha-raft-port", "HA raft port").
		Envar("PMM_HA_RAFT_PORT").
		Default("9760").
		Int()
	haGossipPort := kingpin.Flag("ha-gossip-port", "HA gossip port").
		Envar("PMM_HA_GOSSIP_PORT").
		Default("9761").
		Int()
	haGrafanaGossipPort := kingpin.Flag("ha-grafana-gossip-port", "HA Grafana gossip port").
		Envar("PMM_HA_GRAFANA_GOSSIP_PORT").
		Default("9762").
		Int()
	haNamespace := kingpin.Flag("ha-namespace", "HA Kubernetes namespace").
		Envar("PMM_HA_NAMESPACE").
		String()

	internalNodePrefixesF := kingpin.Flag("internal-node-name-prefixes",
		"Comma-separated list of Node name prefixes reserved for the internal infrastructure of this PMM deployment").
		Envar("PMM_INTERNAL_NODE_NAME_PREFIXES").
		String()

	supervisordConfigDirF := kingpin.Flag("supervisord-config-dir", "Supervisord configuration directory").Required().String()

	logLevelF := kingpin.Flag("log-level", "Set logging level").Envar("PMM_LOG_LEVEL").Default("info").Enum("trace", "debug", "info", "warn", "error", "fatal")
	debugF := kingpin.Flag("debug", "Enable debug logging").Envar("PMM_DEBUG").Bool()
	traceF := kingpin.Flag("trace", "[DEPRECATED] Enable trace logging (implies debug)").Envar("PMM_TRACE").Bool()

	clickHouseDatabaseF := kingpin.Flag("clickhouse-name", "Clickhouse database name").Default("pmm").Envar("PMM_CLICKHOUSE_DATABASE").String()
	aiAgentsGatewayURLF := kingpin.Flag("ai-agents-gateway-url", "Admin URL of the built-in LLM gateway that governs AI agents").
		Default("http://127.0.0.1:4000").Envar("PMM_AI_AGENTS_GATEWAY_URL").String()
	aiAgentsGatewayKeyF := kingpin.Flag("ai-agents-gateway-key", "Admin (master) key of the built-in LLM gateway; overrides the one PMM generates").
		Envar("PMM_AI_AGENTS_GATEWAY_KEY").String()
	clickhouseAddrF := kingpin.Flag("clickhouse-addr", "Clickhouse database address").Default("127.0.0.1:9000").Envar("PMM_CLICKHOUSE_ADDR").String()
	clickhouseUsernameF := kingpin.Flag("clickhouse-username", "Clickhouse database user").Default("default").Envar("PMM_CLICKHOUSE_USER").String()
	clickhousePasswordF := kingpin.Flag("clickhouse-password", "Clickhouse database user password; read from "+secrets.Dir+" when unset").
		Envar("PMM_CLICKHOUSE_PASSWORD").String()

	// Nomad garbage collection flags
	nomadGCIntervalF := kingpin.Flag("nomad-gc-interval", "Interval at which Nomad attempts to garbage collect terminal allocation directories.").
		Default("1m").
		Envar("PMM_NOMAD_GC_INTERVAL").
		Duration()
	nomadGCDiskUsageThresholdF := kingpin.Flag("nomad-gc-disk-usage-threshold",
		"Disk usage percent which Nomad tries to maintain by garbage collecting terminal allocations.").
		Default("80").
		Envar("PMM_NOMAD_GC_DISK_USAGE_THRESHOLD").
		Int()
	nomadGCInodeUsageThresholdF := kingpin.Flag("nomad-gc-inode-usage-threshold",
		"Inode usage percent which Nomad tries to maintain by garbage collecting terminal allocations.").
		Default("70").
		Envar("PMM_NOMAD_GC_INODE_USAGE_THRESHOLD").
		Int()
	nomadGCMaxAllocsF := kingpin.Flag("nomad-gc-max-allocs",
		"Maximum number of allocations which a client will track before triggering a garbage collection of terminal allocations.").
		Default("50").
		Envar("PMM_NOMAD_GC_MAX_ALLOCS").
		Int()
	nomadGCParallelDestroysF := kingpin.Flag("nomad-gc-parallel-destroys",
		"Maximum number of parallel destroys allowed by the garbage collector.").
		Default("2").
		Envar("PMM_NOMAD_GC_PARALLEL_DESTROYS").
		Int()

	kingpin.Parse()

	logger.SetupGlobalLogger()

	level := parseLoggerConfig(*logLevelF, *debugF, *traceF)

	logrus.SetLevel(level)

	if level == logrus.TraceLevel {
		grpclog.SetLoggerV2(&logger.GRPC{Entry: logrus.WithField("component", "grpclog")})
		logrus.SetReportCaller(true)
	}

	logrus.Infof("Log level: %s.", logrus.GetLevel())

	l := logrus.WithField("component", "main")
	ctx, cancel := context.WithCancel(context.Background())
	ctx = logger.Set(ctx, "main")
	defer l.Info("Done.")

	nodes := parseHAPeers(l, *haPeers)
	haParams := &models.HAParams{
		Enabled:           *haEnabled,
		NodeID:            *haNodeID,
		AdvertiseAddress:  *haAdvertiseAddress,
		Nodes:             nodes,
		RaftPort:          *haRaftPort,
		GossipPort:        *haGossipPort,
		GrafanaGossipPort: *haGrafanaGossipPort,
		Namespace:         *haNamespace,
	}
	haService := ha.New(haParams)

	*postgresDBPasswordF = readCredential(l, *postgresDBPasswordF, secrets.PostgresPassword, "pmm-managed")
	*clickhousePasswordF = readCredential(l, *clickhousePasswordF, secrets.ClickHousePassword, "clickhouse")

	cfg := config.NewService()
	err := cfg.Load()
	if err != nil {
		l.Panicf("Failed to load config: %+v", err)
	}
	// in order to reproduce postgres behaviour.
	if *postgresSSLModeF == models.RequireSSLMode && *postgresSSLCAPathF != "" {
		*postgresSSLModeF = models.VerifyCaSSLMode
	}
	ds := cfg.Config.Services.Telemetry.DataSources

	pmmdb := ds.PmmDBSelect
	pmmdb.Credentials.Username = *postgresDBUsernameF
	pmmdb.Credentials.Password = *postgresDBPasswordF
	pmmdb.DSN.Scheme = "postgres"
	pmmdb.DSN.Host = *postgresAddrF
	pmmdb.DSN.DB = *postgresDBNameF
	q := make(url.Values)
	q.Set("sslmode", *postgresSSLModeF)
	if *postgresSSLModeF != models.DisableSSLMode {
		q.Set("sslrootcert", *postgresSSLCAPathF)
		q.Set("sslcert", *postgresSSLCertPathF)
		q.Set("sslkey", *postgresSSLKeyPathF)
	}
	pmmdb.DSN.Params = q.Encode()

	grafanadb := ds.GrafanaDBSelect
	grafanadb.Credentials.Password = readCredential(l, os.Getenv("GF_DATABASE_PASSWORD"), secrets.GrafanaDBPassword, grafanadb.Credentials.Password)
	grafanadb.DSN.Scheme = "postgres"
	grafanadb.DSN.Host = *postgresAddrF
	grafanadb.DSN.DB = "grafana"
	grafanadb.DSN.Params = q.Encode()

	chParams, err := models.NewClickHouseParams(
		*clickhouseAddrF,
		*clickHouseDatabaseF,
		*clickhouseUsernameF,
		*clickhousePasswordF,
	)
	if err != nil {
		l.Panicf("cannot load clickhouse params: %+v", err)
	}

	qanDB := ds.QanDBSelect
	qanDB.DSN = chParams.URL().String()

	ds.VM.Address = *victoriaMetricsURLF

	vmParams, err := models.NewVictoriaMetricsParams(
		models.BasePrometheusConfigPath,
		*victoriaMetricsURLF,
	)
	if err != nil {
		l.Panicf("cannot load victoriametrics params problem: %+v", err)
	}

	setupParams := models.SetupDBParams{
		Address:     *postgresAddrF,
		Name:        *postgresDBNameF,
		Username:    *postgresDBUsernameF,
		Password:    *postgresDBPasswordF,
		SSLMode:     *postgresSSLModeF,
		SSLCAPath:   *postgresSSLCAPathF,
		SSLKeyPath:  *postgresSSLKeyPathF,
		SSLCertPath: *postgresSSLCertPathF,
		HANodeID:    *haNodeID,
		HAPeers:     nodes,
	}

	sqlDB, err := models.OpenDB(setupParams)
	if err != nil {
		l.Panicf("Failed to connect to database: %+v", err)
	}
	defer sqlDB.Close() //nolint:errcheck

	if *haEnabled {
		models.AgentConfigFilePath = "/srv/pmm-agent/config/pmm-agent.yaml"
		info := agents.HARemoteWriteInfo(vmParams)
		if info != "" {
			l.Info(info)
		}
		warning := agents.HARemoteWriteWarning(vmParams)
		if warning != "" {
			l.Warn(warning)
		}
	}

	migrateDB(ctx, sqlDB, setupParams)

	prom.MustRegister(sqlmetrics.NewCollector("postgres", *postgresDBNameF, sqlDB))
	reformL := sqlmetrics.NewReform("postgres", *postgresDBNameF, logrus.WithField("component", "reform").Tracef)
	prom.MustRegister(reformL)
	db := reform.NewDB(sqlDB, postgresql.Dialect, reformL)

	// Generate unique PMM Server ID if it's not already.
	err = models.SetPMMServerID(db)
	if err != nil {
		l.Panicf("failed to set PMM Server ID")
	}

	cleaner := clean.New(db)
	advisorHistoryCleaner := clean.NewInsights(db)
	externalRules := vmalert.NewExternalRules()
	vmdb, err := victoriametrics.NewVictoriaMetrics(*victoriaMetricsConfigF, db, vmParams, chParams, haService)
	if err != nil {
		l.Panicf("VictoriaMetrics service problem: %+v", err)
	}

	vmalert, err := vmalert.NewVMAlert(externalRules, *victoriaMetricsVMAlertURLF)
	if err != nil {
		l.Panicf("VictoriaMetrics VMAlert service problem: %+v", err)
	}
	prom.MustRegister(vmalert)

	minioClient := minio.New()

	qanClient := getQANClient(sqlDB, *postgresDBNameF, *qanAPIAddrF)

	agentsRegistry := agents.NewRegistry(db, vmParams, haService)

	// TODO remove once PMM cluster is Active-Active
	// TODO kick non-pmm-server agents only
	// haService.AddLeaderService(ha.NewStandardService(
	// 	"agentsRegistry",
	// 	func(_ context.Context) error { return nil },
	// 	func() { agentsRegistry.KickAll(ctx) }))

	pbmPITRService := backup.NewPBMPITRService()
	backupRemovalService := backup.NewRemovalService(db, pbmPITRService)
	backupRetentionService := backup.NewRetentionService(db, backupRemovalService)
	prom.MustRegister(agentsRegistry)

	inventoryMetrics := inventory.NewInventoryMetrics(db, agentsRegistry)
	inventoryMetricsCollector := inventory.NewInventoryMetricsCollector(inventoryMetrics)
	prom.MustRegister(inventoryMetricsCollector)

	haMetricsCollector := ha.NewHAMetricsCollector(haService)
	prom.MustRegister(haMetricsCollector)

	connectionCheck := agents.NewConnectionChecker(agentsRegistry)
	serviceInfoBroker := agents.NewServiceInfoBroker(agentsRegistry)

	updater := server.NewUpdater(db)

	logs := server.NewLogs(version.FullInfo(), updater, vmParams)

	supervisord := supervisord.New(
		*supervisordConfigDirF,
		&models.Params{
			VMParams: vmParams,
			PGParams: &models.PGParams{
				Addr:        *postgresAddrF,
				DBName:      *postgresDBNameF,
				DBUsername:  *postgresDBUsernameF,
				SSLMode:     *postgresSSLModeF,
				SSLCAPath:   *postgresSSLCAPathF,
				SSLKeyPath:  *postgresSSLKeyPathF,
				SSLCertPath: *postgresSSLCertPathF,
			},
			HAParams: haParams,
		},
		db,
	)

	// Keep the agent always running, even on follower nodes.
	err = supervisord.StartSupervisedService("pmm-agent")
	if err != nil {
		l.Warnf("Could not start pmm-agent: %s", err)
	}

	platformAddress, err := envvars.GetPlatformAddress()
	if err != nil {
		l.Fatal(err)
	}

	platformClient := platformClient.NewClient(platformAddress)

	dus := distribution.NewService(distributionInfoFilePath, osInfoFilePath, l)
	telemetry, err := telemetry.NewService(db, platformClient, version.Version, dus, cfg.Config.Services.Telemetry)
	if err != nil {
		l.Fatalf("Could not create telemetry service: %s", err)
	}

	grafanaClient := grafana.NewClient(*grafanaAddrF)
	prom.MustRegister(grafanaClient)

	nomadClientConfig := &models.NomadClient{
		GCInterval:            *nomadGCIntervalF,
		GCDiskUsageThreshold:  *nomadGCDiskUsageThresholdF,
		GCInodeUsageThreshold: *nomadGCInodeUsageThresholdF,
		GCMaxAllocs:           *nomadGCMaxAllocsF,
		GCParallelDestroys:    *nomadGCParallelDestroysF,
	}
	nomad, err := nomad.New(db, nomadClientConfig)
	if err != nil {
		l.Fatalf("Could not create Nomad client: %s", err)
	}

	jobsService := agents.NewJobsService(db, agentsRegistry, backupRetentionService)
	agentsStateUpdater := agents.NewStateUpdater(db, agentsRegistry, vmdb, vmParams, nomad)
	agentsHandler := agents.NewHandler(db, qanClient, vmdb, agentsRegistry, agentsStateUpdater, jobsService)

	actionsService := agents.NewActionsService(qanClient, agentsRegistry)

	vmClient, err := metrics.NewClient(metrics.Config{Address: *victoriaMetricsURLF})
	if err != nil {
		l.Fatalf("Could not create Victoria Metrics client: %s", err)
	}

	clickhouseClient, err := newClickhouseDB(qanDB.DSN, clickhouseMaxIdleConns, clickhouseMaxOpenConns)
	if err != nil {
		l.Fatalf("Could not create Clickhouse client: %s", err)
	}
	otelChURI := chParams.URL()
	otelChURI.Path = "otel"
	clickhouseOTelClient, err := newClickhouseDB(otelChURI.String(), clickhouseMaxIdleConns, clickhouseMaxOpenConns)
	if err != nil {
		l.Fatalf("Could not create Clickhouse otel client: %s", err)
	}
	adreClickHouse := adre.ClickHousePools{PMM: clickhouseClient, OTel: clickhouseOTelClient}
	aiAgentsService := aiagents.New(aiagents.Params{
		DB:                db,
		Grafana:           grafanaClient,
		OTel:              clickhouseOTelClient,
		QAN:               clickhouseClient,
		BuiltinGatewayURL: *aiAgentsGatewayURLF,
		BuiltinGatewayKey: *aiAgentsGatewayKeyF,
		Supervisor:        supervisord,
		Postgres:          setupParams,
	})
	aiAgentsService.SetDBExecutor(aiagents.NewExecutor(db, actionsService))
	externalExporterStatusSvc := agents.NewExternalExporterStatusService(db, v1.NewAPI(vmClient))

	checksService := checks.New(db, actionsService, v1.NewAPI(vmClient), clickhouseClient)
	prom.MustRegister(checksService)

	alertingService, err := alerting.NewService(db, grafanaClient)
	if err != nil {
		l.Fatalf("Could not create alerting service: %s", err)
	}
	alertingService.CollectTemplates(ctx)

	alertThresholdMetricsCollector := alerting.NewAlertThresholdMetricsCollector(db)
	prom.MustRegister(alertThresholdMetricsCollector)

	alertingProvisioner := alerting.NewProvisioner(alerting.ProvisionerParams{
		DB:                     db,
		GrafanaCli:             grafanaClient,
		Supervisord:            supervisord,
		Leader:                 haService,
		GrafanaDBAddr:          *postgresAddrF,
		GrafanaDBSSLParams:     q.Encode(),
		HAEnabled:              *haEnabled,
		HAAlertsEnabled:        *haAlertsEnabled,
		ComponentAlertsEnabled: *componentAlertsEnabled,
	})
	prom.MustRegister(alertingProvisioner.Collector())

	agentService := agents.NewAgentService(agentsRegistry)

	versioner := agents.NewVersionerService(agentsRegistry)
	compatibilityService := backup.NewCompatibilityService(db, versioner)
	backupService := backup.NewService(db, jobsService, agentService, compatibilityService, pbmPITRService)
	backupMetricsCollector := backup.NewMetricsCollector(db)
	prom.MustRegister(backupMetricsCollector)

	schedulerService := scheduler.New(db, backupService)
	versionCache := versioncache.New(db, versioner)

	dumpService := dump.New(db, &dump.URLs{
		ClickhouseURL: chParams.URL().String(),
		VMURL:         *victoriaMetricsURLF,
	})

	// Constructed ahead of serverParams so server.Server can hold it for the OpenManager enable/disable switch.
	omService := om.New(db, v1.NewAPI(vmClient), haService, logrus.WithField("component", "om"))
	extensionsURL, extensionsToken := om.ResolveExtensions(*extensionsURLF, *extensionsTokenF, logrus.WithField("component", "om"))
	omService.WithProbeSource(extensionsURL, extensionsToken)
	omService.WithBootstrapSource(extensionsURL, extensionsToken)
	omService.WithAgentRegistry(agentsRegistry)
	omService.WithStateUpdater(agentsStateUpdater)
	prom.MustRegister(om.NewMetricsCollector(omService))

	serverParams := &server.Params{
		DB:                   db,
		VMDB:                 vmdb,
		VMAlert:              vmalert,
		AgentsStateUpdater:   agentsStateUpdater,
		ChecksService:        checksService,
		TemplatesService:     alertingService,
		Supervisord:          supervisord,
		TelemetryService:     telemetry,
		GrafanaClient:        grafanaClient,
		VMAlertExternalRules: externalRules,
		Updater:              updater,
		Dus:                  dus,
		HAService:            haService,
		Nomad:                nomad,
		QANClient:            qanClient,
		OmService:            omService,
	}

	server, err := server.NewServer(serverParams)
	if err != nil {
		l.Panicf("Server problem: %+v", err)
	}

	// handle unix signals
	terminationSignals := make(chan os.Signal, 1)
	signal.Notify(terminationSignals, unix.SIGTERM, unix.SIGINT)
	updateSignals := make(chan os.Signal, 1)
	signal.Notify(updateSignals, unix.SIGHUP)
	go func() {
		for {
			select {
			case s := <-terminationSignals:
				signal.Stop(terminationSignals)
				l.Warnf("Got %s, shutting down...", unix.SignalName(s.(unix.Signal))) //nolint:forcetypeassert
				cancel()
				return
			case s := <-updateSignals:
				l.Infof("Got %s, reloading configuration...", unix.SignalName(s.(unix.Signal))) //nolint:forcetypeassert
				err := server.UpdateConfigurations(ctx)
				if err != nil {
					l.Warnf("Couldn't reload configuration: %s", err)
				} else {
					l.Info("Configuration reloaded")
				}
			}
		}
	}()

	// try synchronously once, then retry in the background
	deps := &setupDeps{
		sqlDB:       sqlDB,
		ha:          haService,
		supervisord: supervisord,
		vmdb:        vmdb,
		vmalert:     vmalert,
		server:      server,
		provisioner: alertingProvisioner,
		l:           logrus.WithField("component", "setup"),
	}
	if !setup(ctx, deps) {
		go func() {
			const delay = 2 * time.Second
			for {
				deps.l.Warnf("Retrying in %s.", delay)
				sleepCtx, sleepCancel := context.WithTimeout(ctx, delay)
				<-sleepCtx.Done()
				sleepCancel()

				if ctx.Err() != nil {
					return
				}

				if setup(ctx, deps) {
					return
				}
			}
		}()
	}

	settings, err := models.GetSettings(sqlDB)
	if err != nil {
		l.Fatalf("Failed to get settings: %+v.", err)
	}

	authServer := grafana.NewAuthServer(grafanaClient, db)

	mcpSettings := func() *models.Settings {
		settings, err := models.GetSettings(db)
		if err != nil {
			logrus.WithField("component", "mcp").Warnf("Failed to get settings: %s.", err)
			return &models.Settings{}
		}
		return settings
	}
	mcpService, err := mcp.New(mcp.Params{
		Enabled:       func() bool { return mcpSettings().IsMCPEnabled() },
		LoopbackURL:   os.Getenv(pkgenv.MCPLoopbackURL),
		RawSQL:        pkgenv.GetMCPRawSQL(),
		ActionTimeout: pkgenv.GetMCPActionTimeout(),
		PublicAddress: func(context.Context) string { return mcpSettings().PMMPublicAddress },
		Registerer:    prom.DefaultRegisterer,
	})
	if err != nil {
		l.Fatalf("Failed to create MCP service: %+v.", err)
	}

	l.Info("Starting services...")
	var wg sync.WaitGroup

	wg.Go(func() {
		authServer.Run(ctx)
	})

	wg.Go(func() {
		vmalert.Run(ctx)
	})

	wg.Go(func() {
		vmdb.Run(ctx)
	})

	wg.Go(func() {
		externalExporterStatusSvc.Run(ctx)
	})

	haService.AddLeaderService(ha.NewContextService("ai-agents", func(ctx context.Context) error {
		aiAgentsService.Run(ctx)
		return nil
	}))

	haService.AddLeaderService(ha.NewContextService("checks", func(ctx context.Context) error {
		checksService.Run(ctx)
		return nil
	}))

	wg.Go(func() {
		alertingProvisioner.Run(ctx)
	})

	wg.Go(func() {
		updater.Run(ctx)
	})

	haService.AddLeaderService(ha.NewContextService("telemetry", func(ctx context.Context) error {
		telemetry.Run(ctx)
		return nil
	}))

	haService.AddLeaderService(ha.NewContextService("scheduler", func(ctx context.Context) error {
		schedulerService.Run(ctx)
		return nil
	}))

	haService.AddLeaderService(ha.NewContextService("versionCache", func(ctx context.Context) error {
		versionCache.Run(ctx)
		return nil
	}))

	// Leader-only: each collection prunes the shared run history, so running it on every HA node
	// would have nodes pruning each other's runs.
	haService.AddLeaderService(ha.NewContextService("om", func(ctx context.Context) error {
		omService.Run(ctx)
		return nil
	}))

	// Leader-only: two nodes driving the same bootstrap run would double-dispatch every step.
	// Separate from "om" so each runs on its own cadence and one failing does not stop the other.
	haService.AddLeaderService(ha.NewContextService("om-bootstrap-stepper", func(ctx context.Context) error {
		omService.RunBootstrapStepper(ctx)
		return nil
	}))

	wg.Go(func() {
		runGRPCServer(ctx,
			&gRPCServerDeps{
				actions:                   actionsService,
				agentService:              agentService,
				agentsRegistry:            agentsRegistry,
				agentsStateUpdater:        agentsStateUpdater,
				externalExporterStatusSvc: externalExporterStatusSvc,
				backupRemovalService:      backupRemovalService,
				backupService:             backupService,
				checksService:             checksService,
				compatibilityService:      compatibilityService,
				config:                    &cfg.Config,
				connectionCheck:           connectionCheck,
				db:                        db,
				dumpService:               dumpService,
				grafanaClient:             grafanaClient,
				handler:                   agentsHandler,
				ha:                        haService,
				internalNodePrefixes:      parseNodeNamePrefixes(*internalNodePrefixesF),
				jobsService:               jobsService,
				minioClient:               minioClient,
				pbmPITRService:            pbmPITRService,
				platformClient:            platformClient,
				schedulerService:          schedulerService,
				server:                    server,
				serviceInfoBroker:         serviceInfoBroker,
				settings:                  settings,
				supervisord:               supervisord,
				templatesService:          alertingService,
				versionCache:              versionCache,
				vmalert:                   vmalert,
				omService:                 omService,
				vmClient:                  &vmClient,
				vmdb:                      vmdb,
				otelClickhouse:            clickhouseOTelClient,
			})
	})

	// Auto-investigate: authoritative, idempotent investigations driven solely by the Slack alert scrape.
	// The Service holds the episode dedup state and runs inside the leader-only adre-slack service below.
	adreAutoL := logrus.WithField("component", "adre-auto-investigate")
	adreSlackNotifier := slackbot.NewSlackNotifier(db, adreAutoL)
	adreInvRunner := investigations.NewHandlers(db)
	// Post finished auto-investigations back into the alert's Slack thread (scrape path); no-op otherwise.
	adreInvRunner.SetReportNotifier(adreSlackNotifier)
	autoInvestigateSvc := autoinvestigate.New(db, adreInvRunner, adreSlackNotifier, adreAutoL)

	wg.Go(func() {
		runHTTP1Server(ctx, &http1ServerDeps{
			logs:          logs,
			authServer:    authServer,
			db:            db,
			grafanaClient: grafanaClient,
			vmClient:      &vmClient,
			clickhouse:    adreClickHouse,
			mcpHandler:    mcpService.Handler(),
			aiAgents:      aiAgentsService,
		})
	})

	wg.Go(func() {
		runDebugServer(ctx)
	})

	haService.AddLeaderService(ha.NewContextService("cleaner", func(ctx context.Context) error {
		cleaner.Run(ctx, cleanInterval, cleanOlderThan)
		return nil
	}))

	haService.AddLeaderService(ha.NewContextService("advisor-history-cleaner", func(ctx context.Context) error {
		advisorHistoryCleaner.Run(ctx, advisorHistoryCleanInterval)
		return nil
	}))

	adreSlackL := logrus.WithField("component", "adre-slack")
	haService.AddLeaderService(ha.NewContextService("adre-slack", func(ctx context.Context) error {
		return slackbot.Run(ctx, db, autoInvestigateSvc, adreSlackL)
	}))

	wg.Go(func() {
		err := haService.Run(ctx)
		if err != nil {
			l.Fatalf("cannot start high availability service: %+v", err)
		}
	})

	wg.Wait()
}

// parseHAPeers splits the PMM_HA_PEERS value into node addresses, trimming surrounding
// whitespace and dropping empty and duplicate entries. The peer list is expected to name
// every node in the cluster, including this one, and its length is reported as
// pmm_ha_expected_nodes. A trailing comma or a padded list would otherwise inflate that
// count and make the node-unreachable and quorum alerts fire on a healthy cluster.
func parseHAPeers(l *logrus.Entry, peers string) []string {
	var nodes []string
	seen := make(map[string]struct{})

	for node := range strings.SplitSeq(peers, ",") {
		node = strings.TrimSpace(node)
		if node == "" {
			continue
		}
		if _, ok := seen[node]; ok {
			l.WithField("peer", node).Warn("Ignoring duplicate entry in PMM_HA_PEERS.")
			continue
		}
		seen[node] = struct{}{}
		nodes = append(nodes, node)
	}

	return nodes
}

func parseLoggerConfig(level string, debug, trace bool) logrus.Level {
	if trace {
		return logrus.TraceLevel
	}

	if debug {
		return logrus.DebugLevel
	}

	if level != "" {
		parsedLevel, err := logrus.ParseLevel(level)

		if err != nil {
			logrus.Warnf("Cannot parse logging level: %s, error: %v", level, err)
		} else {
			return parsedLevel
		}
	}

	return logrus.InfoLevel
}
