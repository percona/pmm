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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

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
