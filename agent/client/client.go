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

// Package client contains business logic of working with pmm-managed.
package client

import (
	"context"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	// Installing the gzip encoding registers it as an available compressor.
	// GRPC will automatically negotiate and use gzip if the client supports it.
	grpc_gzip "google.golang.org/grpc/encoding/gzip"
	"google.golang.org/grpc/keepalive"
	grpcstatus "google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/percona/pmm/agent/client/channel"
	"github.com/percona/pmm/agent/config"
	"github.com/percona/pmm/agent/connectionuptime"
	"github.com/percona/pmm/agent/runner"
	"github.com/percona/pmm/agent/runner/actions" // TODO https://jira.percona.com/browse/PMM-7206
	"github.com/percona/pmm/agent/runner/jobs"
	"github.com/percona/pmm/agent/tailog"
	"github.com/percona/pmm/agent/utils/backoff"
	agenterrors "github.com/percona/pmm/agent/utils/errors"
	"github.com/percona/pmm/agent/utils/templates"
	agentv1 "github.com/percona/pmm/api/agent/v1"
	rtav1 "github.com/percona/pmm/api/realtimeanalytics/v1"
	"github.com/percona/pmm/utils/tlsconfig"
	"github.com/percona/pmm/version"
)

const (
	dialTimeout       = 5 * time.Second
	backoffMinDelay   = 1 * time.Second
	backoffMaxDelay   = 15 * time.Second
	clockDriftWarning = 5 * time.Second
	// Keepalive settings detect silently dropped connections:
	// if nothing is received for keepaliveTime, a transport ping is sent;
	// if the ack does not arrive within keepaliveTimeout, the connection is closed
	// and the client reconnects. See PMM-15200.
	keepaliveTime    = 30 * time.Second
	keepaliveTimeout = 15 * time.Second
	// One slot is enough for the state queue: a SetStateRequest carries the whole desired
	// state, so one that has not been applied yet is fully superseded by a newer one.
	setStatesCap = 1
	// An RTA stream that lived longer than this was accepted by the server. A refused one can look
	// healthy for 30 seconds: without RTA data, only the next health ping shows the failure.
	rtaStableTime = time.Minute
)

// configGetter allows to get a config.
type configGetter interface {
	Get() *config.Config
}

// Client represents pmm-agent's connection to nginx/pmm-managed.
type Client struct {
	cfg               configGetter
	supervisor        supervisor
	connectionChecker connectionChecker
	softwareVersioner softwareVersioner
	serviceInfoBroker serviceInfoBroker

	l       *logrus.Entry
	backoff *backoff.Backoff
	done    chan struct{}

	// delays before the RTA channel is opened again; processRTAChannel is its only user
	rtaBackoff *backoff.Backoff

	// for unit tests only
	dialTimeout   time.Duration
	rtaStableTime time.Duration

	runner *runner.Runner

	rw         sync.RWMutex
	md         *agentv1.ServerConnectMetadata
	channel    *channel.Channel
	rtaChannel *channel.RTAChannel

	cus      *connectionuptime.Service
	logStore *tailog.Store
}

// New creates new client.
//
// Caller should call Run.
func New(
	cfg configGetter,
	supervisor supervisor,
	r *runner.Runner,
	connectionChecker connectionChecker,
	sv softwareVersioner,
	sib serviceInfoBroker,
	cus *connectionuptime.Service,
	logStore *tailog.Store,
) *Client {
	return &Client{
		cfg:               cfg,
		supervisor:        supervisor,
		connectionChecker: connectionChecker,
		softwareVersioner: sv,
		serviceInfoBroker: sib,
		l:                 logrus.WithField("component", "client"),
		backoff:           backoff.New(backoffMinDelay, backoffMaxDelay),
		rtaBackoff:        backoff.New(backoffMinDelay, backoffMaxDelay),
		dialTimeout:       dialTimeout,
		rtaStableTime:     rtaStableTime,
		runner:            r,
		cus:               cus,
		logStore:          logStore,
	}
}

// Run connects to the server, processes requests and sends responses.
//
// Once Run exits, connection is closed, and caller should cancel supervisor's context.
// Then caller should wait until Done() channel is closed.
// That Client instance can't be reused after that.
//
// Returned error is already logged and should be ignored. It is returned only for unit tests.
func (c *Client) Run(ctx context.Context) error {
	c.l.Info("Starting...")

	c.rw.Lock()
	c.done = make(chan struct{})
	c.rw.Unlock()

	cfg := c.cfg.Get()

	// do nothing until ctx is canceled if config misses critical info
	var missing string
	if cfg.ID == "" {
		missing = "Agent ID"
	}
	if cfg.Server.Address == "" {
		missing = "PMM Server address"
	}
	if missing != "" {
		c.l.Errorf("%s is not provided, halting.", missing)
		<-ctx.Done()
		close(c.done)
		return fmt.Errorf("missing "+missing+": %w", ctx.Err())
	}

	// try to connect until success, or until ctx is canceled
	var (
		agentServiceDialResult                          *dialResult
		rtaChannel                                      *channel.RTAChannel
		sharedConn                                      *grpc.ClientConn
		connErr, agentServiceDialErr, rtaServiceDialErr error
	)
	for {
		sharedConn, connErr = createConnectionToServer(cfg, c.l)
		if connErr != nil {
			c.l.Errorf("Failed to create gRPC connection to server %s: %s.", cfg.Server.Address, connErr)
		} else {
			// try to create gRPC streams to Agents and RTA services only in case gRPC connection to server was created successfully.
			agentServiceDialCtx, agentServiceDialCancel := context.WithTimeout(ctx, c.dialTimeout)
			agentServiceDialResult, agentServiceDialErr = createChannelToAgentService(agentServiceDialCtx, sharedConn, cfg, c.l)

			agentServiceDialCancel()

			if agentServiceDialErr != nil {
				c.l.Errorf("Failed to create gRPC stream to Agents service: %s.", agentServiceDialErr)
			} else {
				c.cus.RegisterConnectionStatus(time.Now(), agentServiceDialErr == nil)
				// connected to Agent service successfully
				// create a separate gRPC stream to RTA service only after successfully connecting to Agent service.
				// RTA stream shares the same underlying connection with Agent service.
				rtaServiceDialCtx, rtaServiceDialCancel := context.WithTimeout(ctx, c.dialTimeout)
				rtaChannel, rtaServiceDialErr = createChannelToRealTimeAnalyticsService(rtaServiceDialCtx, sharedConn, cfg, c.l, logrus.InfoLevel)

				rtaServiceDialCancel()

				if rtaServiceDialErr != nil {
					c.l.Errorf("Failed to create communication channel to Real-Time Analytics service: %s.", rtaServiceDialErr)
				} else {
					// stop connection loop retries - we are connected to both Agents and RTA services successfully.
					break
				}
			}
		}

		// if we are here -> something went wrong:
		// either connection creation failed, or some of channels creation failed.
		// close the connection if it was created.
		if sharedConn != nil {
			err := sharedConn.Close()
			if err != nil {
				c.l.Errorf("Connection closed: %s.", err)
			}

			c.l.Debug("Connection closed.")
		}

		retryCtx, retryCancel := context.WithTimeout(ctx, c.backoff.Delay())
		<-retryCtx.Done()
		retryCancel()
		if ctx.Err() != nil {
			break
		}
	}
	if ctx.Err() != nil {
		close(c.done)

		if connErr != nil {
			return connErr
		}

		if agentServiceDialErr != nil {
			return agentServiceDialErr
		}

		if rtaServiceDialErr != nil {
			return rtaServiceDialErr
		}
		return ctx.Err()
	}

	c.backoff.Reset()
	// A client runs again after a lost connection, so its delay can have grown on the one before.
	c.rtaBackoff.Reset()

	defer func() {
		err := sharedConn.Close()
		if err != nil {
			c.l.Errorf("Connection closed: %s.", err)
			return
		}
		c.l.Info("Connection closed.")
	}()

	c.rw.Lock()
	c.md = agentServiceDialResult.md
	c.channel = agentServiceDialResult.channel
	c.rtaChannel = rtaChannel
	c.rw.Unlock()

	c.runProcessors(ctx, sharedConn)
	return nil
}

// runProcessors starts the goroutines that serve the connection and blocks until the first of them
// exits - that is how Run reports the connection is finished. Done() closes once they have all
// exited.
//
// Their ctx is the connection's. Run's caller cancels it after Run has returned, but so does a
// signal, or the supervisor, runner or local server finishing (see agent/commands/run.go) - any of
// which can happen while Run is still here.
//
//  1. processActionResults and processJobsResults send action and job results from the runner to
//     the channel. They exit when the runner is stopped by cancelling ctx.
//
//  2. processSupervisorRequests sends status changes, QAN and RTA data from the supervisor to the
//     channel. Its loops exit on ctx. Reporting the actual statuses is a goroutine of its own,
//     outside this accounting, because it takes the supervisor's lock and acquiring a lock cannot
//     be cancelled; the status forwarding waits for it, or for ctx.
//
//  3. processChannelRequests reads requests from the channel and processes them; processPings
//     answers Ping from a queue of its own. Both exit when the channel is closed.
//
//  4. processRTAChannel opens the RTA channel again on conn after it closes. It exits only on ctx,
//     so that a failing RTA stream does not end the connection.
//
// TODO Make 2 and 3 behave more like 1 - that seems to be simpler.
// https://jira.percona.com/browse/PMM-4245
func (c *Client) runProcessors(ctx context.Context, conn *grpc.ClientConn) {
	// The statuses those buffered changes describe are reported from the actual state below
	// instead, which is why they can be dropped here.
	c.supervisor.ClearChangesChannel()

	// Kept out of the accounting below as well as off the request loop: applying a state can
	// take as long as the agents it replaces take to stop, and Done() gates the reconnect that
	// drains what they are waiting on. See processSetStates.
	setStates := make(chan *agentv1.SetStateRequest, setStatesCap)
	go func() {
		c.processSetStates(ctx, setStates)
		c.l.Debug("processSetStates is finished")
	}()

	// Out for the same reason, and it is the same lock: reporting the actual statuses starts by
	// asking the supervisor for its Agents list, and a SetState from the connection before this
	// one can still be holding s.rw. Acquiring a lock cannot be cancelled, so under the
	// accounting below this would keep Done() - and the reconnect waiting on it - past the
	// cancellation of ctx. The channel is captured here rather than read inside, so that a
	// snapshot outliving its connection sends on its own closed channel, where it is a no-op,
	// instead of on the one the next connection installs. See PMM-15431.
	c.rw.RLock()
	channel := c.channel
	c.rw.RUnlock()

	reported := make(chan struct{})
	go func() {
		defer close(reported)
		c.SendActualStatuses(ctx, channel)
		c.l.Debug("SendActualStatuses is finished")
	}()

	var wg sync.WaitGroup
	firstDone := make(chan struct{}, 1)
	start := func(name string, process func(context.Context)) {
		wg.Go(func() {
			process(ctx)
			c.l.Debugf("%s is finished", name)
			select {
			case firstDone <- struct{}{}:
			default:
			}
		})
	}

	start("processActionResults", c.processActionResults)
	start("processJobsResults", c.processJobsResults)
	start("processSupervisorRequests", func(ctx context.Context) {
		c.processSupervisorRequests(ctx, reported)
	})
	start("processRTAChannel", func(ctx context.Context) {
		c.processRTAChannel(ctx, conn)
	})
	start("processPings", c.processPings)
	start("processChannelRequests", func(ctx context.Context) {
		c.processChannelRequests(ctx, setStates)
	})

	<-firstDone
	go func() {
		wg.Wait()
		c.l.Info("Done.")
		close(c.done)
	}()
}

// SendActualStatuses sends status of running agents to server over channel.
//
// The channel is a parameter rather than c.channel because this can outlive the connection it
// belongs to - see runProcessors - and c.channel is by then the next connection's.
func (c *Client) SendActualStatuses(ctx context.Context, channel *channel.Channel) {
	if channel == nil {
		return
	}

	for _, agent := range c.supervisor.AgentsList() {
		c.l.Infof("Sending status: %s (port %d).", agent.Status, agent.ListenPort)
		resp, err := channel.SendAndWaitResponse(
			ctx,
			&agentv1.StateChangedRequest{
				AgentId:         agent.AgentId,
				Status:          agent.Status,
				ListenPort:      agent.ListenPort,
				ProcessExecPath: agent.GetProcessExecPath(),
			},
		)
		if err != nil {
			c.l.Error(err)
			continue
		}
		if resp == nil {
			c.l.Warn("Failed to send StateChanged request.")
		}
	}
}

// Done is closed when all supervisor's requests are sent (if possible) and connection is closed.
func (c *Client) Done() <-chan struct{} {
	return c.done
}

func (c *Client) processActionResults(ctx context.Context) {
	for {
		select {
		case result := <-c.runner.ActionsResults():
			if result == nil {
				continue
			}
			resp, err := c.channel.SendAndWaitResponse(ctx, result)
			if err != nil {
				c.l.Error(err)
				continue
			}
			if resp == nil {
				c.l.Warn("Failed to send ActionResult request.")
			}
		case <-ctx.Done():
			c.l.Infof("Actions runner Results() channel drained.")
			return
		}
	}
}

func (c *Client) processJobsResults(ctx context.Context) {
	for {
		select {
		case message := <-c.runner.JobsMessages():
			if message == nil {
				continue
			}
			c.channel.Send(&channel.AgentResponse{
				ID:      0, // Jobs send messages that don't require any responses, so we can leave message ID blank.
				Payload: message,
			})
		case <-ctx.Done():
			c.l.Infof("Jobs runner Messages() channel drained.")
			return
		}
	}
}

// processSupervisorRequests forwards what the supervisor reports to the channel.
//
// The reported channel closes once the actual statuses have been sent, which the forwarding waits
// for: a change the supervisor reports next must not be overtaken by that snapshot. It is waited
// for here rather than in runProcessors, which would hold up the request loop and pings too - by
// then they have to be answering, or the server sees a connection that says nothing at all and
// drops it as stale - and on ctx as well, because the snapshot takes a lock and so cannot be
// relied on to finish. See PMM-15431.
func (c *Client) processSupervisorRequests(ctx context.Context, reported <-chan struct{}) { //nolint:gocognit
	var wg sync.WaitGroup

	wg.Go(func() {
		select {
		case <-reported:
		case <-ctx.Done():
			return
		}

		for {
			select {
			case state := <-c.supervisor.Changes():
				if state == nil {
					continue
				}
				resp, err := c.channel.SendAndWaitResponse(ctx, state)
				if err != nil {
					c.l.Error(err)
					continue
				}
				if resp == nil {
					c.l.Warn("Failed to send StateChanged request.")
				}
			case <-ctx.Done():
				c.l.Infof("Supervisor Changes() channel drained.")
				return
			}
		}
	})

	wg.Go(func() {
		for {
			select {
			case collect := <-c.supervisor.QANRequests():
				if collect == nil {
					continue
				}
				for _, req := range c.splitQANCollectRequest(collect) {
					resp, err := c.channel.SendAndWaitResponse(ctx, req)
					if err != nil {
						c.l.Error(err)
						break
					}
					if resp == nil {
						// The channel is closed, so the remaining chunks would be no-ops.
						c.l.Warn("Failed to send QanCollect request.")

						break
					}
				}
			case <-ctx.Done():
				c.l.Infof("Supervisor QANRequests() channel drained.")
				return
			}
		}
	})

	wg.Go(func() {
		for {
			select {
			case collect := <-c.supervisor.RTARequests():
				if collect == nil {
					continue
				}

				// processRTAChannel can replace the channel at any time. Data for a closed one is dropped:
				// the next collection replaces it anyway.
				c.rw.RLock()
				rtaChannel := c.rtaChannel
				c.rw.RUnlock()

				rtaChannel.Send(collect)
			case <-ctx.Done():
				c.l.Infof("Supervisor RTARequests() channel drained.")
				return
			}
		}
	})
	wg.Wait()
}

// processRTAChannel opens the RTA channel again each time it closes, on the same connection, so that
// one failed send does not leave Real-Time Analytics without data until the agent reconnects.
func (c *Client) processRTAChannel(ctx context.Context, conn *grpc.ClientConn) {
	c.rw.RLock()
	rtaChannel := c.rtaChannel
	c.rw.RUnlock()

	opened := time.Now()
	down := false // whether the current outage is logged already
	for {
		select {
		case <-rtaChannel.Closed():
		case <-ctx.Done():
			return
		}

		if time.Since(opened) > c.rtaStableTime {
			c.rtaBackoff.Reset()
			down = false
		}
		delay := c.rtaBackoff.Delay()
		// A new stream looks open even when the server refuses it, so only one that stayed open ends the outage.
		level := logrus.WarnLevel
		if down {
			level = logrus.DebugLevel
		}
		down = true
		reason := rtaChannel.Wait()
		serverErr := rtaChannel.ServerError()
		if serverErr != nil {
			reason = serverErr
		}
		c.l.Logf(level, "Real-Time Analytics channel is closed: %v. Opening it again in %s.", reason, delay)

		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return
		}

		opened = time.Now()
		dialCtx, dialCancel := context.WithTimeout(ctx, c.dialTimeout)
		newChannel, err := createChannelToRealTimeAnalyticsService(dialCtx, conn, c.cfg.Get(), c.l, logrus.DebugLevel)
		dialCancel()
		if err != nil {
			// The old channel is still closed, so the loop waits and tries again.
			c.l.Debugf("Failed to open the Real-Time Analytics channel: %s.", err)
			continue
		}

		rtaChannel = newChannel
		c.rw.Lock()
		c.rtaChannel = rtaChannel
		c.rw.Unlock()
	}
}

// processPings answers Ping from its own goroutine, so that a pong is never queued behind a request
// the loop below has not got to yet. Some of what that loop runs is bounded only by the user's own
// timeouts - a connection check carrying --connection-timeout, gathering software versions - and
// for as long as one of those runs the agent would otherwise look dead to the server.
// See "the request loop must never block indefinitely" in agent/AGENTS.md (PMM-15431).
func (c *Client) processPings(ctx context.Context) {
	for {
		select {
		case req, more := <-c.channel.Pings():
			if !more {
				return
			}
			c.channel.Send(&channel.AgentResponse{
				ID: req.ID,
				Payload: &agentv1.Pong{
					CurrentTime: timestamppb.Now(),
				},
			})
			c.cus.RegisterConnectionStatus(time.Now(), true)
		case <-ctx.Done():
			return
		}
	}
}

// processSetStates applies desired states, one at a time, off the request loop: applying one waits
// for the agents it replaces to stop, and that wait reaches the server.
// See "the request loop must never block indefinitely" in agent/AGENTS.md (PMM-15431).
//
// Answering from the loop instead of from here makes SetStateResponse mean what agent.proto already
// says it means - acceptance, not application. The server only logs it, learns the outcome from the
// StateChanged requests that follow, and gives the response 5s, which applying a large state could
// exceed on its own.
func (c *Client) processSetStates(ctx context.Context, setStates <-chan *agentv1.SetStateRequest) {
	for {
		select {
		case state := <-setStates:
			// Both cases can be ready at once, and a state whose connection is already
			// gone is superseded by the one the next connection starts with. ctx goes
			// to SetState as well: this goroutine is deliberately not covered by the
			// WaitGroup that gates Done(), so the next connection can be up and its own
			// state applied while this call is still waiting for the Supervisor's lock.
			if ctx.Err() != nil {
				return
			}
			c.supervisor.SetState(ctx, state)
		case <-ctx.Done():
			return
		}
	}
}

// requestSetState queues state for processSetStates, replacing one that has not been applied yet.
// It never blocks: blocking the request loop is what PMM-15431 is about.
func (c *Client) requestSetState(setStates chan *agentv1.SetStateRequest, state *agentv1.SetStateRequest) {
	select {
	case <-setStates:
		c.l.Debug("Dropping a state update that was superseded before it was applied.")
	default:
	}

	// Single producer, so the slot freed above is still free and this cannot block.
	setStates <- state
}

func (c *Client) processChannelRequests(ctx context.Context, setStates chan *agentv1.SetStateRequest) {
LOOP:
	for {
		select {
		case req, more := <-c.channel.Requests():
			if !more {
				break LOOP
			}
			var responsePayload agentv1.AgentResponsePayload
			var status *grpcstatus.Status
			switch p := req.Payload.(type) {
			case *agentv1.SetStateRequest:
				c.requestSetState(setStates, p)
				responsePayload = &agentv1.SetStateResponse{}

			case *agentv1.StartActionRequest:
				responsePayload = &agentv1.StartActionResponse{}
				err := c.handleStartActionRequest(p)
				if err != nil {
					status = convertAgentErrorToGrpcStatus(err)
					break
				}

			case *agentv1.StopActionRequest:
				c.runner.Stop(p.ActionId)
				responsePayload = &agentv1.StopActionResponse{}

			case *agentv1.CheckConnectionRequest:
				responsePayload = c.connectionChecker.Check(ctx, p, req.ID)

			case *agentv1.ServiceInfoRequest:
				responsePayload = c.serviceInfoBroker.GetInfoFromService(ctx, p, req.ID)

			case *agentv1.StartJobRequest:
				var resp agentv1.StartJobResponse
				err := c.handleStartJobRequest(p)
				if err != nil {
					resp.Error = err.Error()
				}
				responsePayload = &resp

			case *agentv1.StopJobRequest:
				c.runner.Stop(p.JobId)
				responsePayload = &agentv1.StopJobResponse{}

			case *agentv1.JobStatusRequest:
				alive := c.runner.IsRunning(p.JobId)
				responsePayload = &agentv1.JobStatusResponse{Alive: alive}

			case *agentv1.GetVersionsRequest:
				responsePayload = &agentv1.GetVersionsResponse{Versions: c.handleVersionsRequest(p)}
			case *agentv1.PBMSwitchPITRRequest:
				var resp agentv1.PBMSwitchPITRResponse
				err := c.handlePBMSwitchRequest(ctx, p, req.ID)
				if err != nil {
					resp.Error = err.Error()
				}
				responsePayload = &resp
			case *agentv1.AgentLogsRequest:
				logs, configLogLinesCount := c.agentLogByID(p.AgentId, p.Limit)
				responsePayload = &agentv1.AgentLogsResponse{
					Logs:                     logs,
					AgentConfigLogLinesCount: uint32(configLogLinesCount), //nolint:gosec // log lines count is not expected to overflow uint32
				}
			default:
				c.l.Errorf("Unhandled server request: %v.", req)
			}
			c.cus.RegisterConnectionStatus(time.Now(), true)

			response := &channel.AgentResponse{
				ID:      req.ID,
				Payload: responsePayload,
			}
			if status != nil {
				response.Status = status
			}
			c.channel.Send(response)
		case <-ctx.Done():
			break LOOP
		}
	}
	err := c.channel.Wait()
	if err != nil {
		c.l.Debugf("Channel closed: %s.", err)
		return
	}
	c.l.Debug("Channel closed.")
}

func (c *Client) handleStartActionRequest(p *agentv1.StartActionRequest) error {
	timeout := p.Timeout.AsDuration()
	timeoutErr := p.Timeout.CheckValid()
	if timeoutErr != nil {
		timeout = 0
	}

	cfg := c.cfg.Get()
	var action actions.Action
	var err error
	switch params := p.Params.(type) {
	case *agentv1.StartActionRequest_MysqlExplainParams:
		action, err = actions.NewMySQLExplainAction(p.ActionId, timeout, params.MysqlExplainParams)

	case *agentv1.StartActionRequest_MysqlShowCreateTableParams:
		action = actions.NewMySQLShowCreateTableAction(p.ActionId, timeout, params.MysqlShowCreateTableParams)

	case *agentv1.StartActionRequest_MysqlShowTableStatusParams:
		action = actions.NewMySQLShowTableStatusAction(p.ActionId, timeout, params.MysqlShowTableStatusParams)

	case *agentv1.StartActionRequest_MysqlShowIndexParams:
		action = actions.NewMySQLShowIndexAction(p.ActionId, timeout, params.MysqlShowIndexParams)

	case *agentv1.StartActionRequest_PostgresqlShowCreateTableParams:
		action, err = actions.NewPostgreSQLShowCreateTableAction(p.ActionId, timeout, params.PostgresqlShowCreateTableParams, cfg.Paths.TempDir)

	case *agentv1.StartActionRequest_PostgresqlShowIndexParams:
		action, err = actions.NewPostgreSQLShowIndexAction(p.ActionId, timeout, params.PostgresqlShowIndexParams, cfg.Paths.TempDir)

	case *agentv1.StartActionRequest_MongodbExplainParams:
		action, err = actions.NewMongoDBExplainAction(p.ActionId, timeout, params.MongodbExplainParams, cfg.Paths.TempDir)

	case *agentv1.StartActionRequest_MysqlQueryShowParams:
		action = actions.NewMySQLQueryShowAction(p.ActionId, timeout, params.MysqlQueryShowParams)

	case *agentv1.StartActionRequest_MysqlQuerySelectParams:
		action = actions.NewMySQLQuerySelectAction(p.ActionId, timeout, params.MysqlQuerySelectParams)

	case *agentv1.StartActionRequest_PostgresqlQueryShowParams:
		action, err = actions.NewPostgreSQLQueryShowAction(p.ActionId, timeout, params.PostgresqlQueryShowParams, cfg.Paths.TempDir)

	case *agentv1.StartActionRequest_PostgresqlQuerySelectParams:
		action, err = actions.NewPostgreSQLQuerySelectAction(p.ActionId, timeout, params.PostgresqlQuerySelectParams, cfg.Paths.TempDir)

	case *agentv1.StartActionRequest_MongodbQueryGetparameterParams:
		action, err = actions.NewMongoDBQueryAdmincommandAction(
			p.ActionId,
			timeout,
			params.MongodbQueryGetparameterParams.Dsn,
			params.MongodbQueryGetparameterParams.TextFiles,
			"getParameter",
			"*",
			cfg.Paths.TempDir,
		)

	case *agentv1.StartActionRequest_MongodbQueryBuildinfoParams:
		action, err = actions.NewMongoDBQueryAdmincommandAction(
			p.ActionId,
			timeout,
			params.MongodbQueryBuildinfoParams.Dsn,
			params.MongodbQueryBuildinfoParams.TextFiles,
			"buildInfo",
			1,
			cfg.Paths.TempDir,
		)

	case *agentv1.StartActionRequest_MongodbQueryGetcmdlineoptsParams:
		action, err = actions.NewMongoDBQueryAdmincommandAction(
			p.ActionId,
			timeout,
			params.MongodbQueryGetcmdlineoptsParams.Dsn,
			params.MongodbQueryGetcmdlineoptsParams.TextFiles,
			"getCmdLineOpts",
			1,
			cfg.Paths.TempDir,
		)

	case *agentv1.StartActionRequest_MongodbQueryReplsetgetstatusParams:
		action, err = actions.NewMongoDBQueryAdmincommandAction(
			p.ActionId,
			timeout,
			params.MongodbQueryReplsetgetstatusParams.Dsn,
			params.MongodbQueryReplsetgetstatusParams.TextFiles,
			"replSetGetStatus",
			1,
			cfg.Paths.TempDir,
		)

	case *agentv1.StartActionRequest_MongodbQueryGetdiagnosticdataParams:
		action, err = actions.NewMongoDBQueryAdmincommandAction(
			p.ActionId,
			timeout,
			params.MongodbQueryGetdiagnosticdataParams.Dsn,
			params.MongodbQueryGetdiagnosticdataParams.TextFiles,
			"getDiagnosticData",
			1,
			cfg.Paths.TempDir,
		)

	case *agentv1.StartActionRequest_PtSummaryParams:
		action = actions.NewProcessAction(p.ActionId, timeout, cfg.Paths.PTSummary, []string{})

	case *agentv1.StartActionRequest_PtPgSummaryParams:
		action = actions.NewProcessAction(p.ActionId, timeout, cfg.Paths.PTPGSummary, argListFromPgParams(params.PtPgSummaryParams))

	case *agentv1.StartActionRequest_PtMysqlSummaryParams:
		action = actions.NewPTMySQLSummaryAction(p.ActionId, timeout, cfg.Paths.PTMySQLSummary, params.PtMysqlSummaryParams)

	case *agentv1.StartActionRequest_PtMongodbSummaryParams:
		action = actions.NewProcessAction(p.ActionId, timeout, cfg.Paths.PTMongoDBSummary, argListFromMongoDBParams(params.PtMongodbSummaryParams))
	case *agentv1.StartActionRequest_RestartSysServiceParams:
		var service string
		switch params.RestartSysServiceParams.SystemService {
		case agentv1.StartActionRequest_RestartSystemServiceParams_SYSTEM_SERVICE_MONGOD:
			service = "mongod"
		case agentv1.StartActionRequest_RestartSystemServiceParams_SYSTEM_SERVICE_PBM_AGENT:
			service = "pbm-agent"
		default:
			return fmt.Errorf("invalid service '%s' specified in mongod restart request: %w",
				params.RestartSysServiceParams.SystemService, agenterrors.ErrInvalidArgument)
		}
		action = actions.NewProcessAction(p.ActionId, timeout, "systemctl", []string{"restart", service})

	default:
		return fmt.Errorf("invalid action type request: %T: %w", params, agenterrors.ErrActionUnimplemented)
	}

	if err != nil {
		return fmt.Errorf("failed to create action: %w", err)
	}

	return c.runner.StartAction(action)
}

func (c *Client) handleStartJobRequest(p *agentv1.StartJobRequest) error {
	err := p.Timeout.CheckValid()
	if err != nil {
		return err
	}
	timeout := p.Timeout.AsDuration()

	var job jobs.Job
	switch j := p.Job.(type) {
	case *agentv1.StartJobRequest_MysqlBackup:
		var locationConfig jobs.BackupLocationConfig
		switch cfg := j.MysqlBackup.LocationConfig.(type) {
		case *agentv1.StartJobRequest_MySQLBackup_S3Config:
			locationConfig.Type = jobs.S3BackupLocationType
			locationConfig.S3Config = &jobs.S3LocationConfig{
				Endpoint:     cfg.S3Config.Endpoint,
				AccessKey:    cfg.S3Config.AccessKey,
				SecretKey:    cfg.S3Config.SecretKey,
				BucketName:   cfg.S3Config.BucketName,
				BucketRegion: cfg.S3Config.BucketRegion,
			}
		default:
			return fmt.Errorf("unknown location config: %T", j.MysqlBackup.LocationConfig)
		}

		dbConnCfg := jobs.DBConnConfig{
			User:     j.MysqlBackup.User,
			Password: j.MysqlBackup.Password,
			Address:  j.MysqlBackup.Address,
			Port:     int(j.MysqlBackup.Port),
			Socket:   j.MysqlBackup.Socket,
		}
		job = jobs.NewMySQLBackupJob(p.JobId, timeout, j.MysqlBackup.Name, dbConnCfg, locationConfig, j.MysqlBackup.Folder)

	case *agentv1.StartJobRequest_MysqlRestoreBackup:
		var locationConfig jobs.BackupLocationConfig
		switch cfg := j.MysqlRestoreBackup.LocationConfig.(type) {
		case *agentv1.StartJobRequest_MySQLRestoreBackup_S3Config:
			locationConfig.Type = jobs.S3BackupLocationType
			locationConfig.S3Config = &jobs.S3LocationConfig{
				Endpoint:     cfg.S3Config.Endpoint,
				AccessKey:    cfg.S3Config.AccessKey,
				SecretKey:    cfg.S3Config.SecretKey,
				BucketName:   cfg.S3Config.BucketName,
				BucketRegion: cfg.S3Config.BucketRegion,
			}
		default:
			return fmt.Errorf("unknown location config: %T", j.MysqlRestoreBackup.LocationConfig)
		}

		job = jobs.NewMySQLRestoreJob(p.JobId, timeout, j.MysqlRestoreBackup.Name, locationConfig, j.MysqlRestoreBackup.Folder)

	case *agentv1.StartJobRequest_MongodbBackup:
		var locationConfig jobs.BackupLocationConfig
		switch cfg := j.MongodbBackup.LocationConfig.(type) {
		case *agentv1.StartJobRequest_MongoDBBackup_S3Config:
			locationConfig.Type = jobs.S3BackupLocationType
			locationConfig.S3Config = &jobs.S3LocationConfig{
				Endpoint:     cfg.S3Config.Endpoint,
				AccessKey:    cfg.S3Config.AccessKey,
				SecretKey:    cfg.S3Config.SecretKey,
				BucketName:   cfg.S3Config.BucketName,
				BucketRegion: cfg.S3Config.BucketRegion,
			}
		case *agentv1.StartJobRequest_MongoDBBackup_FilesystemConfig:
			locationConfig.Type = jobs.FilesystemBackupLocationType
			locationConfig.FilesystemStorageConfig = &jobs.FilesystemBackupLocationConfig{
				Path: cfg.FilesystemConfig.Path,
			}
		default:
			return fmt.Errorf("unknown location config: %T", j.MongodbBackup.LocationConfig)
		}

		dsn, err := c.getMongoDSN(j.MongodbBackup.Dsn, j.MongodbBackup.TextFiles, p.JobId)
		if err != nil {
			return err
		}

		job, err = jobs.NewMongoDBBackupJob(p.JobId, timeout, j.MongodbBackup.Name, dsn, locationConfig,
			j.MongodbBackup.EnablePitr, j.MongodbBackup.DataModel, j.MongodbBackup.Folder)
		if err != nil {
			return err
		}

	case *agentv1.StartJobRequest_MongodbRestoreBackup:
		var locationConfig jobs.BackupLocationConfig
		switch cfg := j.MongodbRestoreBackup.LocationConfig.(type) {
		case *agentv1.StartJobRequest_MongoDBRestoreBackup_S3Config:
			locationConfig.Type = jobs.S3BackupLocationType
			locationConfig.S3Config = &jobs.S3LocationConfig{
				Endpoint:     cfg.S3Config.Endpoint,
				AccessKey:    cfg.S3Config.AccessKey,
				SecretKey:    cfg.S3Config.SecretKey,
				BucketName:   cfg.S3Config.BucketName,
				BucketRegion: cfg.S3Config.BucketRegion,
			}
		case *agentv1.StartJobRequest_MongoDBRestoreBackup_FilesystemConfig:
			locationConfig.Type = jobs.FilesystemBackupLocationType
			locationConfig.FilesystemStorageConfig = &jobs.FilesystemBackupLocationConfig{
				Path: cfg.FilesystemConfig.Path,
			}
		default:
			return fmt.Errorf("unknown location config: %T", j.MongodbRestoreBackup.LocationConfig)
		}

		dsn, err := c.getMongoDSN(j.MongodbRestoreBackup.Dsn, j.MongodbRestoreBackup.TextFiles, p.JobId)
		if err != nil {
			return err
		}

		job = jobs.NewMongoDBRestoreJob(p.JobId, timeout, j.MongodbRestoreBackup.Name,
			j.MongodbRestoreBackup.PitrTimestamp.AsTime(), dsn, locationConfig,
			c.supervisor, j.MongodbRestoreBackup.Folder, j.MongodbRestoreBackup.PbmMetadata.Name)
	default:
		return fmt.Errorf("unknown job type: %T", j)
	}

	return c.runner.StartJob(job)
}

func (c *Client) getMongoDSN(dsn string, files *agentv1.TextFiles, jobID string) (string, error) {
	tempDir := filepath.Join(c.cfg.Get().Paths.TempDir, "mongodb-backup-restore", strings.ReplaceAll(jobID, "/", "_"))
	res, err := templates.RenderDSN(dsn, files, tempDir)
	defer templates.CleanupTempDir(tempDir, c.l)
	if err != nil {
		return "", err
	}

	// TODO following line is a quick patch. Come up with something better.
	res = strings.Replace(res, "directConnection=true", "directConnection=false", 1)

	return res, nil
}

func (c *Client) agentLogByID(agentID string, limit uint32) ([]string, uint) {
	var (
		logs     []string
		capacity uint
	)

	if c.cfg.Get().ID == agentID {
		logs, capacity = c.logStore.GetLogs()
	} else {
		logs, capacity = c.supervisor.AgentLogByID(agentID)
	}

	if limit > 0 && len(logs) > int(limit) {
		logs = logs[len(logs)-int(limit):]
	}

	for i, log := range logs {
		logs[i] = strings.TrimSuffix(log, "\n")
	}

	return logs, capacity
}

type dialResult struct {
	channel *channel.Channel
	md      *agentv1.ServerConnectMetadata
}

// createConnectionToServer tries to connect to the server once.
func createConnectionToServer(cfg *config.Config, l *logrus.Entry) (*grpc.ClientConn, error) {
	opts := []grpc.DialOption{
		grpc.WithUserAgent("pmm-agent/" + version.Version),
		grpc.WithDefaultCallOptions(
			// Wait for connection to be ready before sending RPC calls
			grpc.WaitForReady(true),
		),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:    keepaliveTime,
			Timeout: keepaliveTimeout,
		}),
	}
	if cfg.Server.WithoutTLS {
		opts = append(opts, grpc.WithTransportCredentials(insecure.NewCredentials()))
	} else {
		host, _, _ := net.SplitHostPort(cfg.Server.Address)
		tlsConfig := tlsconfig.Get()
		tlsConfig.ServerName = host
		tlsConfig.InsecureSkipVerify = cfg.Server.InsecureTLS
		opts = append(opts, grpc.WithTransportCredentials(credentials.NewTLS(tlsConfig)))
	}

	if cfg.Server.Username != "" {
		if cfg.Server.Username == "service_token" || cfg.Server.Username == "api_key" {
			opts = append(opts, grpc.WithPerRPCCredentials(&tokenAuth{
				token: cfg.Server.Password,
			}))
		} else {
			opts = append(opts, grpc.WithPerRPCCredentials(&basicAuth{
				username: cfg.Server.Username,
				password: cfg.Server.Password,
			}))
		}
	}

	l.Infof("Creating gRPC client to %s ...", cfg.Server.FilteredURL())

	conn, err := grpc.NewClient(cfg.Server.Address, opts...)
	if err != nil {
		msg := err.Error()
		l.Errorf("Failed to create gRPC client to %s: %s.", cfg.Server.Address, msg)

		return nil, fmt.Errorf("failed to create client: %w", err)
	}

	return conn, nil
}

// createChannelToAgentService tries to create a two-way communication channel to the agent service using the provided gRPC connection.
func createChannelToAgentService(dialCtx context.Context, conn *grpc.ClientConn, cfg *config.Config, l *logrus.Entry) (*dialResult, error) {
	// gRPC stream is created without lifetime timeout.
	// However, we need to cancel it if two-way communication channel can't be established
	// when pmm-managed is down. A separate timer is used for that.
	streamCtx, streamCancel := context.WithCancel(context.Background())
	teardown := func() {
		streamCancel()
		err := conn.Close()
		if err != nil {
			l.Debugf("Connection closed: %s.", err)
			return
		}
		l.Debugf("Connection closed.")
	}
	d, ok := dialCtx.Deadline()
	if !ok {
		panic("no deadline in dialCtx")
	}
	streamCancelT := time.AfterFunc(time.Until(d), streamCancel)
	defer streamCancelT.Stop()

	l.Infof("Establishing two-way communication channel to Agents Service at %s ...", cfg.Server.FilteredURL())
	start := time.Now()
	streamCtx = agentv1.AddAgentConnectMetadata(streamCtx, &agentv1.AgentConnectMetadata{
		ID:      cfg.ID,
		Version: version.Version,
	})
	stream, err := agentv1.NewAgentServiceClient(conn).Connect(streamCtx) //nolint:contextcheck
	if err != nil {
		l.Errorf("Failed to establish two-way communication channel to Agents Service: %s.", err)
		teardown()
		return nil, fmt.Errorf("failed to connect: %w", err)
	}

	// So far, nginx can handle all that itself without pmm-managed.
	// We need to exchange one pair of messages (ping/pong) for metadata headers to reach pmm-managed
	// to ensure that pmm-managed is alive and that Agent ID is valid.

	channel := channel.New(stream)

	_, clockDrift, err := getNetworkInformation(dialCtx, channel) // ping/pong
	if err != nil {
		msg := err.Error()

		// improve error message
		if s, ok := grpcstatus.FromError(err); ok {
			msg = strings.TrimSuffix(s.Message(), ".")
		}

		l.Errorf("Failed to establish two-way communication channel to Agents Service: %s.", msg)
		teardown()
		return nil, err
	}

	// read metadata header after receiving pong
	md, err := agentv1.ReceiveServerConnectMetadata(stream)
	l.Debugf("Received server metadata: %+v. Error: %+v.", md, err)
	if err != nil {
		l.Errorf("Failed to receive server metadata: %s.", err)
		teardown()
		return nil, fmt.Errorf("failed to receive server metadata: %w", err)
	}
	if md.ServerVersion == "" {
		l.Errorf("Server metadata does not contain server version.")
		teardown()
		return nil, errors.New("empty server version in metadata")
	}

	level := logrus.InfoLevel
	if clockDrift > clockDriftWarning || -clockDrift > clockDriftWarning {
		level = logrus.WarnLevel
	}

	l.Logf(level, "Two-way communication channel to Agents Service established in %s. Estimated clock drift: %s.",
		time.Since(start), clockDrift)

	return &dialResult{
		channel: channel,
		md:      md,
	}, nil
}

// createChannelToRealTimeAnalyticsService tries to create a uni-directional communication channel to the Real-Time Analytics service using the provided gRPC connection.
// The Agents service uses the same connection, so it stays open on failure: closing it is up to the caller.
// So is logging the failure. The progress messages are logged at the given level.
func createChannelToRealTimeAnalyticsService(
	dialCtx context.Context,
	conn *grpc.ClientConn,
	cfg *config.Config,
	l *logrus.Entry,
	level logrus.Level,
) (*channel.RTAChannel, error) {
	// gRPC stream is created without lifetime timeout.
	// However, we need to cancel it if communication channel can't be established
	// when pmm-managed is down. A separate timer is used for that.
	streamCtx, streamCancel := context.WithCancel(context.Background())
	d, ok := dialCtx.Deadline()
	if !ok {
		panic("no deadline in dialCtx")
	}

	streamCancelT := time.AfterFunc(time.Until(d), streamCancel)
	defer streamCancelT.Stop()

	l.Logf(level, "Establishing client streaming communication channel to Real-Time Analytics Service at %s ...", cfg.Server.FilteredURL())

	start := time.Now()
	streamCtx = agentv1.AddAgentConnectMetadata(streamCtx, &agentv1.AgentConnectMetadata{
		ID:      cfg.ID,
		Version: version.Version,
	})
	// Send the RPC compressed.
	stream, err := rtav1.NewCollectorServiceClient(conn).Collect(streamCtx, grpc.UseCompressor(grpc_gzip.Name)) //nolint:contextcheck
	if err != nil {
		streamCancel()

		return nil, fmt.Errorf("failed to connect: %w", err)
	}

	l.Logf(level, "Client streaming communication channel to Real-Time Analytics Service established in %s.",
		time.Since(start))

	return channel.NewRTAChannel(stream), nil
}

func getNetworkInformation(ctx context.Context, channel *channel.Channel) (latency, clockDrift time.Duration, err error) { //nolint:nonamedreturns
	start := time.Now()
	var resp agentv1.ServerResponsePayload
	resp, err = channel.SendAndWaitResponse(ctx, &agentv1.Ping{})
	if err != nil {
		return latency, clockDrift, err
	}
	if resp == nil {
		err = channel.Wait()
		return latency, clockDrift, err
	}
	roundtrip := time.Since(start)
	currentTime := resp.(*agentv1.Pong).CurrentTime //nolint:forcetypeassert
	serverTime := currentTime.AsTime()
	err = currentTime.CheckValid()
	if err != nil {
		err = fmt.Errorf("failed to decode Ping: %w", err)
		return latency, clockDrift, err
	}
	latency = roundtrip / 2 //nolint:mnd
	clockDrift = serverTime.Sub(start) - latency
	return latency, clockDrift, err
}

// GetNetworkInformation sends ping request to the server and returns info about latency and clock drift.
func (c *Client) GetNetworkInformation(ctx context.Context) (latency, clockDrift time.Duration, err error) { //nolint:nonamedreturns
	c.rw.RLock()
	channel := c.channel
	c.rw.RUnlock()
	if channel == nil {
		err = errors.New("not connected")
		return latency, clockDrift, err
	}

	latency, clockDrift, err = getNetworkInformation(ctx, channel)
	return latency, clockDrift, err
}

// GetServerConnectMetadata returns current server's metadata, or nil.
func (c *Client) GetServerConnectMetadata() *agentv1.ServerConnectMetadata {
	c.rw.RLock()
	md := c.md
	c.rw.RUnlock()
	return md
}

// GetConnectionUpTime returns connection uptime between agent and server in percentage (from 0 to 100).
func (c *Client) GetConnectionUpTime() float32 {
	return c.cus.GetConnectedUpTimeUntil(time.Now())
}

// Describe implements "unchecked" prometheus.Collector.
func (c *Client) Describe(chan<- *prometheus.Desc) {
	// Sending no descriptor at all marks the Collector as “unchecked”,
	// i.e. no checks will be performed at registration time, and the
	// Collector may yield any Metric it sees fit in its Collect method.
}

// Collect implements "unchecked" prometheus.Collector.
func (c *Client) Collect(ch chan<- prometheus.Metric) {
	c.rw.RLock()
	channel := c.channel
	rtaChannel := c.rtaChannel
	c.rw.RUnlock()

	desc := prometheus.NewDesc("pmm_agent_connected", "Has value 1 if two-way communication channel is established.", nil, nil)
	if channel != nil {
		ch <- prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, 1)
		channel.Collect(ch)
	} else {
		ch <- prometheus.MustNewConstMetric(desc, prometheus.GaugeValue, 0)
	}

	if rtaChannel != nil {
		rtaChannel.Collect(ch)
	}

	c.supervisor.Collect(ch)
}

// argListFromPgParams creates an array of strings from the pointer to the parameters for pt-pg-sumamry.
func argListFromPgParams(pParams *agentv1.StartActionRequest_PTPgSummaryParams) []string {
	var args []string

	if pParams.Host != "" {
		args = append(args, "--host", pParams.Host)
	}

	if pParams.Port > 0 && pParams.Port <= 65535 {
		args = append(args, "--port", strconv.Itoa(int(pParams.Port)))
	}

	if pParams.Username != "" {
		args = append(args, "--username", pParams.Username)
	}

	pswd := strings.TrimSpace(pParams.Password)
	if pswd != "" {
		args = append(args, "--password", pswd)
	}

	if pParams.Tls {
		args = append(args, "--no-disable-ssl")
	}

	return args
}

// argListFromMongoDBParams creates an array of strings from the pointer to the parameters for pt-mongodb-sumamry.
func argListFromMongoDBParams(pParams *agentv1.StartActionRequest_PTMongoDBSummaryParams) []string {
	var args []string

	// Only adds the arguments are valid

	if pParams.Username != "" {
		args = append(args, "--username", pParams.Username)
	}

	if pParams.Password != "" {
		// TODO change this line when pt-mongodb-summary is updated
		args = append(args, "--password="+pParams.Password)
	}

	if pParams.Host != "" {
		hostPortStr := pParams.Host

		// If valid port attaches ':' and the port number after address
		if pParams.Port > 0 && pParams.Port <= 65535 {
			hostPortStr += ":" + strconv.Itoa(int(pParams.Port))
		}

		args = append(args, hostPortStr)
	}

	return args
}

func convertAgentErrorToGrpcStatus(agentErr error) *grpcstatus.Status {
	var status *grpcstatus.Status
	switch {
	case errors.Is(agentErr, agenterrors.ErrInvalidArgument):
		status = grpcstatus.New(codes.InvalidArgument, agentErr.Error())
	case errors.Is(agentErr, agenterrors.ErrActionQueueOverflow):
		status = grpcstatus.New(codes.ResourceExhausted, agentErr.Error())
	case errors.Is(agentErr, agenterrors.ErrActionUnimplemented):
		status = grpcstatus.New(codes.Unimplemented, agentErr.Error())
	default:
		status = grpcstatus.New(codes.Internal, agentErr.Error())
	}
	return status
}

// check interface.
var (
	_ prometheus.Collector = (*Client)(nil)
)
