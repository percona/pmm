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

// Package channel contains protocol details of two-way communication channel between pmm-managed and pmm-agent.
package channel

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/sirupsen/logrus"
	protostatus "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"

	agentv1 "github.com/percona/pmm/api/agent/v1"
	"github.com/percona/pmm/utils/logger"
)

const agentRequestsCap = 32

var errChannelClosed = errors.New("channel is closed")

// AgentRequest represents an request from agent.
// It is similar to agentv1.AgentMessage except it can contain only requests,
// and the payload is already unwrapped (XXX instead of AgentMessage_XXX).
type AgentRequest struct {
	ID      uint32
	Payload agentv1.AgentRequestPayload
}

// ServerResponse represents server's response.
// It is similar to agentv1.ServerMessage except it can contain only responses,
// and the payload is already unwrapped (XXX instead of ServerMessage_XXX).
type ServerResponse struct {
	ID      uint32
	Status  *grpcstatus.Status
	Payload agentv1.ServerResponsePayload
}

// Metrics represents useful channel metrics.
type Metrics struct {
	Sent      float64 // a total number of messages sent to pmm-agent
	Recv      float64 // a total number of messages received from pmm-agent
	Responses float64 // the current length of the response queue
	Requests  float64 // the current length of the request queue
}

// Response is a type used to pass response from pmm-agent to the subscriber.
type Response struct {
	Payload agentv1.AgentResponsePayload
	Error   error
}

// Stream represents a bidirectional gRPC stream for sending server messages
// and receiving agent messages.
type Stream interface {
	// Send sends a message from the server to the agent.
	Send(*agentv1.ServerMessage) error

	// Recv blocks until it receives a message from the agent or an error (such as stream closure) occurs.
	Recv() (*agentv1.AgentMessage, error)
}

// Channel encapsulates two-way communication channel between pmm-managed and pmm-agent.
//
// All exported methods are thread-safe.
type Channel struct {
	s Stream

	mSent, mRecv uint32

	lastSentRequestID atomic.Uint32

	sendM sync.Mutex

	rw sync.RWMutex
	// responses maps a request ID to the channel its sender is waiting on. A nil value marks a
	// request whose sender stopped waiting, so that a response arriving later can be recognized
	// as expected rather than unsolicited.
	responses map[uint32]chan Response
	requests  chan *AgentRequest

	closeOnce sync.Once
	closeWait chan struct{}
	closeErr  error

	l *logrus.Entry
}

// New creates new two-way communication channel with given stream.
//
// Stream should not be used by the caller after channel is created.
func New(ctx context.Context, stream Stream) *Channel {
	s := &Channel{
		s: stream,

		responses: make(map[uint32]chan Response),
		requests:  make(chan *AgentRequest, agentRequestsCap),

		closeWait: make(chan struct{}),

		l: logger.Get(ctx),
	}

	go s.runReceiver()
	return s
}

// close marks channel as closed with given error - only once.
func (c *Channel) close(err error) {
	c.closeOnce.Do(func() {
		c.l.Debugf("Closing with error: %+v", err)
		c.closeErr = err

		c.rw.Lock()
		for _, ch := range c.responses {
			// unblock all subscribers; a nil channel marks an abandoned request with no subscriber
			if ch != nil {
				close(ch)
			}
		}
		// prevent future subscriptions
		c.responses = nil
		c.rw.Unlock()

		close(c.closeWait)
	})
}

// Wait blocks until channel is closed and returns the reason why it was closed.
//
// When Wait returns, underlying gRPC connection should be terminated to prevent goroutine leak.
func (c *Channel) Wait() error {
	<-c.closeWait
	return c.closeErr
}

// Requests returns a channel for incoming requests. It must be read. It is closed on any error (see Wait).
func (c *Channel) Requests() <-chan *AgentRequest {
	return c.requests
}

// Send sends message to pmm-managed. It is no-op once channel is closed (see Wait).
func (c *Channel) Send(resp *ServerResponse) {
	msg := &agentv1.ServerMessage{
		Id:     resp.ID,
		Status: resp.Status.Proto(),
	}
	if resp.Payload != nil {
		msg.Payload = resp.Payload.ServerMessageResponsePayload()
	}
	c.send(msg)
}

// SendAndWaitResponse sends request to pmm-agent and blocks until the response is available,
// the channel is closed, or ctx is done, whichever happens first.
// If the subscription got canceled or the channel is closed, the returned payload is nil and the
// error contains the reason.
// When ctx is done it returns ctx.Err(), unless the response had already been delivered by then, in
// which case that response is returned instead.
// It is no-op once channel is closed (see Wait).
func (c *Channel) SendAndWaitResponse(ctx context.Context, payload agentv1.ServerRequestPayload) (agentv1.AgentResponsePayload, error) { //nolint:ireturn
	id := c.lastSentRequestID.Add(1)
	ch := c.subscribe(id)

	c.send(&agentv1.ServerMessage{
		Id:      id,
		Payload: payload.ServerMessageRequestPayload(),
	})

	select {
	case resp, ok := <-ch:
		if !ok {
			return nil, errChannelClosed
		}
		return resp.Payload, resp.Error

	case <-ctx.Done():
		// select picks a ready case at random, so the response may already have been delivered
		// when ctx expired, and it may land while we are giving up. Marking the request
		// abandoned settles that: it succeeds only while nothing has taken the subscription,
		// and once taken the publisher is committed to sending, so the response is imminent.
		// Reporting a timeout for a response that did arrive would be wrong - for the stale
		// connection probe it decides whether a live agent gets kicked.
		if c.abandon(id) {
			return nil, ctx.Err()
		}

		resp, ok := <-ch
		if !ok {
			return nil, errChannelClosed
		}
		return resp.Payload, resp.Error
	}
}

func (c *Channel) send(msg *agentv1.ServerMessage) {
	c.sendM.Lock()
	select {
	case <-c.closeWait:
		c.sendM.Unlock()
		return
	default:
	}

	// Check log level before calling formatting function.
	// Do not waste resources in case debug level is not enabled.
	if c.l.Logger.IsLevelEnabled(logrus.DebugLevel) {
		// do not use default compact representation for large/complex messages
		if size := proto.Size(msg); size < 100 { //nolint:mnd
			c.l.Debugf("Sending message (%d bytes): %s.", size, logger.RedactMessage(msg))
		} else {
			c.l.Debugf("Sending message (%d bytes):\n%s\n", size, prototext.Format(logger.RedactMessage(msg)))
		}
	}

	err := c.s.Send(msg)
	c.sendM.Unlock()
	if err != nil {
		c.close(fmt.Errorf("failed to send message: %w", err))
		return
	}
	atomic.AddUint32(&c.mSent, 1)
}

// runReceiver receives messages from server.
func (c *Channel) runReceiver() {
	defer func() {
		close(c.requests)
		c.l.Debug("Exiting receiver goroutine.")
	}()

	for {
		msg, err := c.s.Recv()
		if err != nil {
			c.close(fmt.Errorf("failed to receive message: %w", err))
			return
		}
		atomic.AddUint32(&c.mRecv, 1)

		// Check log level before calling formatting function.
		// Do not waste resources in case debug level is not enabled.
		if c.l.Logger.IsLevelEnabled(logrus.DebugLevel) {
			// do not use default compact representation for large/complex messages
			if size := proto.Size(msg); size < 100 { //nolint:mnd
				c.l.Debugf("Received message (%d bytes): %s.", size, logger.RedactMessage(msg))
			} else {
				c.l.Debugf("Received message (%d bytes):\n%s\n", size, prototext.Format(logger.RedactMessage(msg)))
			}
		}

		switch p := msg.Payload.(type) {
		// requests
		case *agentv1.AgentMessage_Ping:
			c.requests <- &AgentRequest{
				ID:      msg.Id,
				Payload: p.Ping,
			}
		case *agentv1.AgentMessage_StateChanged:
			c.requests <- &AgentRequest{
				ID:      msg.Id,
				Payload: p.StateChanged,
			}
		case *agentv1.AgentMessage_QanCollect:
			c.requests <- &AgentRequest{
				ID:      msg.Id,
				Payload: p.QanCollect,
			}
		case *agentv1.AgentMessage_ActionResult:
			c.requests <- &AgentRequest{
				ID:      msg.Id,
				Payload: p.ActionResult,
			}
		case *agentv1.AgentMessage_JobMessages:
			c.requests <- &AgentRequest{
				ID:      msg.Id,
				Payload: p.JobMessages,
			}

		// simple messages
		case *agentv1.AgentMessage_JobResult:
			c.requests <- &AgentRequest{
				ID:      msg.Id,
				Payload: p.JobResult,
			}
		case *agentv1.AgentMessage_JobProgress:
			c.requests <- &AgentRequest{
				ID:      msg.Id,
				Payload: p.JobProgress,
			}

		// responses
		case *agentv1.AgentMessage_Pong:
			c.publish(msg.Id, msg.Status, p.Pong)
		case *agentv1.AgentMessage_SetState:
			c.publish(msg.Id, msg.Status, p.SetState)
		case *agentv1.AgentMessage_StartAction:
			c.publish(msg.Id, msg.Status, p.StartAction)
		case *agentv1.AgentMessage_StopAction:
			c.publish(msg.Id, msg.Status, p.StopAction)
		case *agentv1.AgentMessage_StartJob:
			c.publish(msg.Id, msg.Status, p.StartJob)
		case *agentv1.AgentMessage_StopJob:
			c.publish(msg.Id, msg.Status, p.StopJob)
		case *agentv1.AgentMessage_JobStatus:
			c.publish(msg.Id, msg.Status, p.JobStatus)
		case *agentv1.AgentMessage_CheckConnection:
			c.publish(msg.Id, msg.Status, p.CheckConnection)
		case *agentv1.AgentMessage_GetVersions:
			c.publish(msg.Id, msg.Status, p.GetVersions)
		case *agentv1.AgentMessage_PbmSwitchPitr:
			c.publish(msg.Id, msg.Status, p.PbmSwitchPitr)
		case *agentv1.AgentMessage_AgentLogs:
			c.publish(msg.Id, msg.Status, p.AgentLogs)
		case *agentv1.AgentMessage_ServiceInfo:
			c.publish(msg.Id, msg.Status, p.ServiceInfo)
		case *agentv1.AgentMessage_ListRuns:
			c.publish(msg.Id, msg.Status, p.ListRuns)
		case *agentv1.AgentMessage_ReadRunFile:
			c.publish(msg.Id, msg.Status, p.ReadRunFile)

		case nil:
			c.cancel(msg.Id, fmt.Errorf("unimplemented: failed to handle received message %s", msg))
			if msg.Status != nil && grpcstatus.FromProto(msg.Status).Code() == codes.Unimplemented {
				// This means pmm-agent does not know the message payload type we just sent.
				// We continue here to stop endless cycle of Unimplemented messages between pmm-managed and pmm-agent.
				c.l.Warnf("pmm-agent was not able to process message with id: %d, handling of that payload type is unimplemented", msg.Id)
				continue
			}
			c.Send(&ServerResponse{
				ID:     msg.Id,
				Status: grpcstatus.New(codes.Unimplemented, "can't handle message type sent, it is not implemented"),
			})
		}
	}
}

func (c *Channel) subscribe(id uint32) chan Response {
	ch := make(chan Response, 1)
	c.rw.Lock()
	if c.responses == nil { // Channel is closed, no more subscriptions
		c.rw.Unlock()
		close(ch)
		return ch
	}

	_, ok := c.responses[id]
	if ok {
		// it is possible only on lastSentRequestID wrap around, and we can't recover from that
		c.l.Panicf("Already have subscriber for ID %d.", id)
	}

	c.responses[id] = ch
	c.rw.Unlock()
	return ch
}

// abandon leaves a marker behind instead of dropping the entry, which is the whole difference
// from removeResponseChannel: the sender is gone, but a response may still arrive, and only the
// marker tells that apart from a response to an ID the server never sent.
//
// It reports whether the request was still tracked. False means the publisher took the entry
// first and is committed to delivering a response, so there is nothing left to mark: writing
// the marker anyway would leave an entry behind that nothing ever clears.
func (c *Channel) abandon(id uint32) bool {
	c.rw.Lock()
	defer c.rw.Unlock()
	// Channel is closed, no subscriptions left
	if c.responses == nil {
		return false
	}
	if _, ok := c.responses[id]; !ok {
		return false
	}
	c.responses[id] = nil

	return true
}

// subscription tells what the responses map held for a request ID.
type subscription int

const (
	// A sender is still waiting on the returned channel.
	subscriptionWaiting subscription = iota
	// The sender stopped waiting for the response (see abandon).
	subscriptionAbandoned
	// Nothing was ever tracked for the ID.
	subscriptionUnknown
	// The channel is closed, so there are no subscriptions left.
	subscriptionClosed
)

// removeResponseChannel drops the entry for id and returns the channel its sender is waiting on,
// together with what was there. The channel is non-nil only for subscriptionWaiting.
func (c *Channel) removeResponseChannel(id uint32) (chan Response, subscription) {
	c.rw.Lock()
	defer c.rw.Unlock()
	if c.responses == nil {
		return nil, subscriptionClosed
	}

	ch, ok := c.responses[id]
	if !ok {
		return nil, subscriptionUnknown
	}
	delete(c.responses, id)

	if ch == nil {
		return nil, subscriptionAbandoned
	}

	return ch, subscriptionWaiting
}

// deliver passes resp to whoever is waiting for id, and reports the cases where nobody is.
// It closes the subscription channel for an error, as nothing can follow one.
func (c *Channel) deliver(id uint32, resp Response) {
	ch, s := c.removeResponseChannel(id)
	switch s {
	case subscriptionWaiting:
		ch <- resp
		if resp.Error != nil {
			close(ch)
		}
	case subscriptionAbandoned:
		c.l.Debugf("Response for ID %d arrived after its sender stopped waiting for it.", id)
	case subscriptionUnknown:
		c.l.Errorf("No subscriber for ID %d", id)
	case subscriptionClosed:
	}
}

// cancel sends an error to the subscriber and closes the subscription channel.
func (c *Channel) cancel(id uint32, err error) {
	c.deliver(id, Response{Error: err})
}

func (c *Channel) publish(id uint32, status *protostatus.Status, resp agentv1.AgentResponsePayload) {
	if status != nil && grpcstatus.FromProto(status).Code() != codes.OK {
		var logged any = resp
		if m, ok := resp.(proto.Message); ok {
			logged = logger.RedactMessage(m)
		}
		c.l.Errorf("got response %v with status %v", logged, status)
		c.cancel(id, grpcstatus.FromProto(status).Err())
		return
	}

	c.deliver(id, Response{Payload: resp})
}

// Metrics returns current channel metrics.
func (c *Channel) Metrics() *Metrics {
	c.rw.RLock()
	var responses int
	for _, ch := range c.responses {
		// abandoned requests have no sender waiting on them, so they are not queued responses
		if ch != nil {
			responses++
		}
	}
	requests := len(c.requests)
	c.rw.RUnlock()

	return &Metrics{
		Sent:      float64(atomic.LoadUint32(&c.mSent)),
		Recv:      float64(atomic.LoadUint32(&c.mRecv)),
		Responses: float64(responses),
		Requests:  float64(requests),
	}
}
