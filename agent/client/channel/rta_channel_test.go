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

package channel

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	rtav1 "github.com/percona/pmm/api/realtimeanalytics/v1"
)

// marshalingStream marshals what it sends as the gRPC codec does, which refuses invalid UTF-8 in string fields.
type marshalingStream struct {
	grpc.ClientStream

	sent []*rtav1.CollectRequest
}

func (s *marshalingStream) Send(msg *rtav1.CollectRequest) error {
	_, err := proto.Marshal(msg)
	if err != nil {
		return err
	}

	s.sent = append(s.sent, msg)
	return nil
}

func (s *marshalingStream) CloseAndRecv() (*rtav1.CollectResponse, error) {
	return &rtav1.CollectResponse{}, nil
}

func TestRTAChannelSendInvalidUTF8(t *testing.T) {
	stream := &marshalingStream{}
	c := NewRTAChannel(stream)
	t.Cleanup(func() { c.close(nil) })

	// "café" in LATIN1, as pg_stat_activity returns it for a LATIN1 database.
	latin1 := "SELECT 'caf\xe9'"
	c.Send(&rtav1.CollectRequest{Queries: []*rtav1.QueryData{{
		QueryText: latin1,
		Payload: &rtav1.QueryData_PostgresqlPayload{PostgresqlPayload: &rtav1.QueryPostgreSQLData{
			DatabaseName: "caf\xe9",
			BlockedBy:    []*rtav1.BlockingTransaction{{BlockingQuery: latin1}},
		}},
	}}})

	select {
	case <-c.closeWait:
		t.Fatalf("channel closed: %v", c.closeErr)
	default:
	}

	require.Len(t, stream.sent, 1)
	query := stream.sent[0].Queries[0]
	assert.Equal(t, "SELECT 'caf�'", query.QueryText)
	assert.Equal(t, "caf�", query.GetPostgresqlPayload().DatabaseName)
	assert.Equal(t, "SELECT 'caf�'", query.GetPostgresqlPayload().BlockedBy[0].BlockingQuery)
}

// collectorServer passes on what it receives and closes the channel when the stream ends.
type collectorServer struct {
	rtav1.UnimplementedCollectorServiceServer

	received chan *rtav1.CollectRequest
}

func (s *collectorServer) Collect(stream rtav1.CollectorService_CollectServer) error {
	defer close(s.received)

	for {
		msg, err := stream.Recv()
		if err != nil {
			return err
		}

		s.received <- msg
	}
}

// rtaQuery returns a query of about size bytes that has been running for the given number of seconds.
func rtaQuery(id string, seconds, size int) *rtav1.QueryData {
	return &rtav1.QueryData{
		ServiceId:              "service-1",
		ServiceName:            "mongo-rs0",
		QueryId:                id,
		QueryText:              strings.Repeat("x", size),
		QueryExecutionDuration: durationpb.New(time.Duration(seconds) * time.Second),
	}
}

func queryIDs(msg *rtav1.CollectRequest) []string {
	ids := make([]string, 0, len(msg.Queries))
	for _, q := range msg.Queries {
		ids = append(ids, q.QueryId)
	}

	return ids
}

// TestRTAChannelSendLargeCollection uses a real gRPC server with the limit of pmm-managed, which ends the stream
// when a message is larger.
func TestRTAChannelSendLargeCollection(t *testing.T) {
	lis := bufconn.Listen(1024 * 1024)
	collector := &collectorServer{received: make(chan *rtav1.CollectRequest, 2)}
	server := grpc.NewServer(grpc.MaxRecvMsgSize(100 * 1024 * 1024))
	rtav1.RegisterCollectorServiceServer(server, collector)

	go server.Serve(lis)
	t.Cleanup(server.Stop)

	conn, err := grpc.NewClient("passthrough:///bufconn",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })

	stream, err := rtav1.NewCollectorServiceClient(conn).Collect(t.Context())
	require.NoError(t, err)

	c := NewRTAChannel(stream)

	receive := func() *rtav1.CollectRequest {
		t.Helper()

		select {
		case msg, ok := <-collector.received:
			require.True(t, ok, "the server ended the stream")
			return msg
		case <-time.After(30 * time.Second):
			require.Fail(t, "the server received nothing")
			return nil
		}
	}

	// 170 operations with a 350 KB command, which is both in the text and in the raw JSON.
	command := strings.Repeat("x", 350*1024)
	large := &rtav1.CollectRequest{}
	for range 170 {
		large.Queries = append(large.Queries, &rtav1.QueryData{ServiceId: "service-1", QueryText: command, QueryRawJson: command})
	}

	c.Send(large)
	assert.NotEmpty(t, receive().Queries)

	c.Send(&rtav1.CollectRequest{Queries: []*rtav1.QueryData{rtaQuery("small", 1, 10)}})
	assert.Equal(t, []string{"small"}, queryIDs(receive()))
}

func TestRTAChannelSendLimitsMessageSize(t *testing.T) {
	const mib = 1024 * 1024

	newChannel := func(t *testing.T) (*RTAChannel, *marshalingStream, *logrustest.Hook) {
		t.Helper()

		stream := &marshalingStream{}
		c := NewRTAChannel(stream)
		t.Cleanup(func() { c.close(nil) })

		logger, hook := logrustest.NewNullLogger()
		c.l = logrus.NewEntry(logger)

		return c, stream, hook
	}

	t.Run("keeps the longest-running queries", func(t *testing.T) {
		c, stream, hook := newChannel(t)

		queries := []*rtav1.QueryData{
			rtaQuery("1s", 1, 30*mib), rtaQuery("4s", 4, 30*mib), rtaQuery("2s", 2, 30*mib), rtaQuery("3s", 3, 30*mib),
		}
		c.Send(&rtav1.CollectRequest{Queries: queries})

		require.Len(t, stream.sent, 1)
		assert.Equal(t, []string{"4s", "3s"}, queryIDs(stream.sent[0]))
		assert.LessOrEqual(t, proto.Size(stream.sent[0]), 80*mib)
		assert.Equal(t, "1s", queries[0].QueryId, "the slice of the caller must stay as it is")

		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, logrus.WarnLevel, hook.LastEntry().Level)
		assert.Contains(t, hook.LastEntry().Message, "mongo-rs0")
		assert.Contains(t, hook.LastEntry().Message, "2 of 4")
	})

	t.Run("a query that is too large alone does not hide the others", func(t *testing.T) {
		c, stream, _ := newChannel(t)

		c.Send(&rtav1.CollectRequest{Queries: []*rtav1.QueryData{
			rtaQuery("1s", 1, 10), rtaQuery("9s", 9, 81*mib), rtaQuery("2s", 2, 10),
		}})

		require.Len(t, stream.sent, 1)
		assert.Equal(t, []string{"2s", "1s"}, queryIDs(stream.sent[0]))
	})

	t.Run("a message under the limit is unchanged", func(t *testing.T) {
		c, stream, hook := newChannel(t)

		msg := &rtav1.CollectRequest{Queries: []*rtav1.QueryData{
			rtaQuery("1s", 1, 30*mib), rtaQuery("3s", 3, 30*mib), rtaQuery("2s", 2, 10*mib),
		}}
		want := proto.Clone(msg)
		c.Send(msg)

		require.Len(t, stream.sent, 1)
		assert.True(t, proto.Equal(want, stream.sent[0]))
		assert.Empty(t, hook.AllEntries())
	})

	t.Run("warns once until a collection fits again", func(t *testing.T) {
		c, _, hook := newChannel(t)

		send := func(serviceID string, size int) {
			first, second := rtaQuery("1s", 1, size), rtaQuery("2s", 2, size)
			first.ServiceId, second.ServiceId = serviceID, serviceID
			c.Send(&rtav1.CollectRequest{Queries: []*rtav1.QueryData{first, second}})
		}

		send("service-1", 45*mib)
		send("service-1", 45*mib)
		assert.Len(t, hook.AllEntries(), 1)

		// Neither a health ping nor another service ends the episode.
		c.Send(&rtav1.CollectRequest{})
		send("service-2", 10)
		send("service-1", 45*mib)
		assert.Len(t, hook.AllEntries(), 1)

		send("service-2", 45*mib)
		assert.Len(t, hook.AllEntries(), 2)

		send("service-1", 10)
		send("service-1", 45*mib)
		assert.Len(t, hook.AllEntries(), 3)
	})
}
