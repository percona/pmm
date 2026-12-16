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

package mongolog

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	driverbson "go.mongodb.org/mongo-driver/bson"
	"gopkg.in/mgo.v2/bson"
)

func TestQuietLogging(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name        string
		cmdLineOpts driverbson.D
		expected    bool
	}{
		{
			name: "CommandLine",
			cmdLineOpts: driverbson.D{
				{Key: "argv", Value: driverbson.A{"mongod", "--quiet", "--logpath", "/var/log/mongod.log"}},
				{Key: "parsed", Value: driverbson.D{
					{Key: "systemLog", Value: driverbson.D{{Key: "path", Value: "/var/log/mongod.log"}, {Key: "quiet", Value: true}}},
				}},
			},
			expected: true,
		},
		{
			name: "ConfigFile",
			cmdLineOpts: driverbson.D{
				{Key: "argv", Value: driverbson.A{"mongod", "--config", "/etc/mongod.conf"}},
				{Key: "parsed", Value: driverbson.D{
					{Key: "config", Value: "/etc/mongod.conf"},
					{Key: "systemLog", Value: driverbson.D{
						{Key: "destination", Value: "file"},
						{Key: "path", Value: "/var/log/mongod.log"},
						{Key: "quiet", Value: true},
					}},
				}},
			},
			expected: true,
		},
		{
			name: "Disabled",
			cmdLineOpts: driverbson.D{
				{Key: "argv", Value: driverbson.A{"mongod", "--config", "/etc/mongod.conf"}},
				{Key: "parsed", Value: driverbson.D{
					{Key: "systemLog", Value: driverbson.D{{Key: "path", Value: "/var/log/mongod.log"}, {Key: "quiet", Value: false}}},
				}},
			},
			expected: false,
		},
		{
			name: "NotSet",
			cmdLineOpts: driverbson.D{
				{Key: "argv", Value: driverbson.A{"mongod", "--logpath", "/var/log/mongod.log"}},
				{Key: "parsed", Value: driverbson.D{
					{Key: "systemLog", Value: driverbson.D{{Key: "destination", Value: "file"}, {Key: "path", Value: "/var/log/mongod.log"}}},
				}},
			},
			expected: false,
		},
		{
			name: "NoParsed",
			cmdLineOpts: driverbson.D{
				{Key: "argv", Value: driverbson.A{"mongod"}},
			},
			expected: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			raw, err := driverbson.Marshal(tc.cmdLineOpts)
			require.NoError(t, err)
			// getLogSettings decodes the getCmdLineOpts reply the same way.
			var result bson.M
			require.NoError(t, driverbson.Unmarshal(raw, &result))

			assert.Equal(t, tc.expected, quietLogging(result))
		})
	}
}
