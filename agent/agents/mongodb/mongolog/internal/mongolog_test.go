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
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/percona/pmm/agent/agents/mongodb/shared/report"
	"github.com/percona/pmm/agent/utils/tests"
)

type discardWriter struct{}

func (discardWriter) Write(*report.Report) error {
	return nil
}

func TestStartWarnsOnQuiet(t *testing.T) {
	dsn := tests.GetTestMongoDBDSN(t)
	logFilePrefix, err := filepath.Abs("../../../../testdata/mongo")
	require.NoError(t, err)
	client := tests.OpenTestMongoDB(t, dsn)

	setQuiet := func(ctx context.Context, quiet bool) error {
		return client.Database("admin").RunCommand(ctx, bson.D{{Key: "setParameter", Value: 1}, {Key: "quiet", Value: quiet}}).Err()
	}
	t.Cleanup(func() {
		// t.Context() is already canceled when cleanup runs.
		ctx := context.Background()
		assert.NoError(t, setQuiet(ctx, false))
		assert.NoError(t, client.Disconnect(ctx))
	})

	for _, quiet := range []bool{false, true} {
		t.Run(fmt.Sprintf("quiet=%t", quiet), func(t *testing.T) {
			require.NoError(t, setQuiet(t.Context(), quiet))
			logger, hook := logrustest.NewNullLogger()
			l := New(dsn, logrus.NewEntry(logger), discardWriter{}, "test", logFilePrefix, 0)

			require.NoError(t, l.Start(t.Context()))
			l.Stop()

			warned := slices.ContainsFunc(hook.AllEntries(), func(e *logrus.Entry) bool {
				return e.Level == logrus.WarnLevel && strings.Contains(e.Message, "systemLog.quiet")
			})
			assert.Equal(t, quiet, warned)
		})
	}
}
