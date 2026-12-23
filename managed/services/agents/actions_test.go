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

package agents

import (
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	agentv1 "github.com/percona/pmm/api/agent/v1"
	qanv1 "github.com/percona/pmm/api/qan/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/agents/channel"
	"github.com/percona/pmm/utils/logger"
)

// explainAgent is a pmm-agent's stream that accepts an action and keeps the request.
type explainAgent struct {
	requests chan *agentv1.ServerMessage
	replies  chan *agentv1.AgentMessage
}

func (a explainAgent) Send(msg *agentv1.ServerMessage) error {
	a.requests <- msg
	a.replies <- &agentv1.AgentMessage{
		Id:      msg.Id,
		Payload: &agentv1.AgentMessage_StartAction{StartAction: &agentv1.StartActionResponse{}},
	}
	return nil
}

func (a explainAgent) Recv() (*agentv1.AgentMessage, error) {
	msg, ok := <-a.replies
	if !ok {
		return nil, io.EOF
	}
	return msg, nil
}

// TestStartMySQLExplainActionSchema pins the schema that pmm-agent is told to run the EXPLAIN in.
func TestStartMySQLExplainActionSchema(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		database, want string
	}{
		"RequestedDatabase": {database: "tenant_b", want: "tenant_b"},
		"RecordedSchema":    {want: "tenant_a"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			qan := newMockQanClient(t)
			qan.On("ExplainFingerprintByQueryID", mock.Anything, "service-id", "query-id").
				Return(&qanv1.ExplainFingerprintByQueryIDResponse{ExplainFingerprint: "SELECT 1"}, nil).Once()
			// The mock fails the test on a call it doesn't expect, so a requested database leaves QAN's pick unread.
			if tc.database == "" {
				qan.On("SchemaByQueryID", mock.Anything, "service-id", "query-id").
					Return(&qanv1.SchemaByQueryIDResponse{Schema: "tenant_a"}, nil).Once()
			}

			agent := explainAgent{requests: make(chan *agentv1.ServerMessage, 1), replies: make(chan *agentv1.AgentMessage, 1)}
			t.Cleanup(func() { close(agent.replies) })
			r := &Registry{agents: map[string]*pmmAgentInfo{"agent-id": {channel: channel.New(logger.Set(t.Context(), name), agent)}}}

			err := NewActionsService(qan, r).StartMySQLExplainAction(t.Context(), "action-id", "agent-id", "service-id", "dsn",
				"query-id", tc.database, nil, agentv1.MysqlExplainOutputFormat_MYSQL_EXPLAIN_OUTPUT_FORMAT_JSON,
				nil, &models.DelimiterPair{}, false)
			require.NoError(t, err)
			request := <-agent.requests
			assert.Equal(t, tc.want, request.GetStartAction().GetMysqlExplainParams().GetSchema())
		})
	}
}
