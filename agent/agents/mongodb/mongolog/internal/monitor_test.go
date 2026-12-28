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
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/percona/percona-toolkit/src/go/mongolib/proto"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/percona/pmm/agent/utils/filereader"
)

const (
	delay         = 5 * time.Millisecond
	timeout       = 30 * time.Second
	timeToCollect = 10 * time.Second
)

func TestCollector(t *testing.T) {
	t.Parallel()

	tests, err := testFileNames(t)
	require.NoError(t, err)
	for _, test := range tests {
		t.Run(test, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), timeout)
			t.Cleanup(cancel)

			hash, err := generateRandomHash(t)
			require.NoError(t, err)
			destination := fmt.Sprintf("./testdata/mongo_%s.log", hash)

			l := logrus.WithField("test", t.Name())

			file, err := os.Create(destination)
			require.NoError(t, err)
			require.NoError(t, file.Close())
			t.Cleanup(func() {
				assert.NoError(t, os.Remove(destination))
			})

			reader, err := filereader.NewContinuousFileReader(destination, l)
			require.NoError(t, err)

			monitor := NewMonitor(destination, reader, l)

			docsChan := make(chan proto.SystemProfile, collectorChanCapacity)
			t.Cleanup(func() {
				close(docsChan)
			})

			doneChan := make(chan struct{})
			t.Cleanup(func() {
				close(doneChan)
			})

			errChan := make(chan error, 1)
			go readSourceWriteDestination(ctx, t, errChan, fmt.Sprintf("./testdata/logs/%s.log", test), destination, delay)

			var wg sync.WaitGroup
			wg.Add(1)
			monitor.Start(ctx, docsChan, doneChan, &wg)

			var data []proto.SystemProfile
			wg.Go(func() {
				for {
					select {
					case <-ctx.Done():
						return
					case <-doneChan:
						return
					case row, ok := <-docsChan:
						if !ok {
							return
						}
						data = append(data, row)
					}
				}
			})

			err = <-errChan
			require.NoError(t, err)

			// All data are written right now, lets wait
			// several more seconds to ensure all data are collected.
			<-time.After(timeToCollect)
			doneChan <- struct{}{}
			monitor.Stop()
			wg.Wait()

			expectedFile := "./testdata/expected/" + test
			if os.Getenv("REFRESH_TEST_DATA") != "" {
				err = writeData(t, data, expectedFile)
				require.NoError(t, err)
				return
			}

			expectedData, err := readData(t, expectedFile)
			require.NoError(t, err)

			require.Equal(t, reorderData(t, expectedData), reorderData(t, data))
		})
	}
}

func generateRandomHash(t *testing.T) (string, error) {
	t.Helper()

	randomBytes := make([]byte, 32)
	_, err := rand.Read(randomBytes)
	if err != nil {
		return "", err
	}

	hash := sha256.Sum256(randomBytes)
	return hex.EncodeToString(hash[:]), nil
}

func testFileNames(t *testing.T) ([]string, error) {
	t.Helper()

	files, err := os.ReadDir("./testdata/logs")
	if err != nil {
		return nil, err
	}

	names := make([]string, 0, len(files))
	for _, file := range files {
		if file.IsDir() {
			continue
		}

		name := file.Name()
		ext := filepath.Ext(name)
		names = append(names, strings.TrimSuffix(name, ext))
	}

	return names, nil
}

func reorderData(t *testing.T, data []proto.SystemProfile) []proto.SystemProfile {
	t.Helper()

	res := make([]proto.SystemProfile, 0, len(data))
	for _, d := range data {
		d.Ts = d.Ts.UTC()

		// all bson.D needs to be reordered
		d.Command = reorderBSOND(t, d.Command)
		d.OriginatingCommand = reorderBSOND(t, d.OriginatingCommand)
		d.UpdateObj = reorderBSOND(t, d.UpdateObj)

		res = append(res, d)
	}

	return res
}

func reorderBSOND(t *testing.T, data bson.D) bson.D {
	t.Helper()

	res := make([]bson.E, 0, len(data))
	for _, d := range data {
		res = append(res, d)
	}

	sort.SliceStable(res, func(i, j int) bool {
		return res[i].Key < res[j].Key
	})

	return res
}

func dataToJSON(t *testing.T, data []proto.SystemProfile) ([]byte, error) {
	t.Helper()

	jsonData, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return nil, err
	}

	return jsonData, nil
}

func writeData(t *testing.T, data []proto.SystemProfile, name string) error {
	t.Helper()

	file, err := os.Create(name + ".json")
	if err != nil {
		return err
	}
	t.Cleanup(func() {
		assert.NoError(t, file.Close())
	})

	jsonData, err := dataToJSON(t, data)
	if err != nil {
		return err
	}
	_, err = file.Write(jsonData)
	if err != nil {
		return err
	}

	return nil
}

func readData(t *testing.T, name string) ([]proto.SystemProfile, error) {
	t.Helper()

	file, err := os.Open(name + ".json")
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() {
		assert.NoError(t, file.Close())
	})

	var data []proto.SystemProfile
	err = json.NewDecoder(file).Decode(&data)
	if err != nil {
		return nil, err
	}

	return data, nil
}

func readSourceWriteDestination(ctx context.Context, t *testing.T, errChan chan error, source, destination string, delay time.Duration) {
	t.Helper()

	srcFile, err := os.Open(source)
	if err != nil {
		errChan <- err
		return
	}
	defer func() {
		assert.NoError(t, srcFile.Close())
	}()

	scanner := bufio.NewScanner(srcFile)
	var lines []string
	for scanner.Scan() {
		select {
		case <-ctx.Done():
			errChan <- ctx.Err()
			return
		default:
		}
		lines = append(lines, scanner.Text())
	}
	err = scanner.Err()
	if err != nil {
		errChan <- err
		return
	}

	dstFile, err := os.Create(destination)
	if err != nil {
		errChan <- err
		return
	}
	defer func() {
		assert.NoError(t, dstFile.Close())
	}()

	writer := bufio.NewWriter(dstFile)
	for _, line := range lines {
		select {
		case <-ctx.Done():
			errChan <- ctx.Err()
			return
		default:
		}
		_, err = writer.WriteString(line + "\n")
		if err != nil {
			errChan <- err
			return
		}
		err = writer.Flush()
		if err != nil {
			errChan <- err
			return
		}
		time.Sleep(delay)
	}

	err = scanner.Err()
	if err != nil {
		errChan <- err
		return
	}

	errChan <- nil
}

func TestReadFileBoundsConnections(t *testing.T) {
	t.Parallel()

	authLine := func(client, user string) string {
		return fmt.Sprintf(`{"t":{"$date":"2026-12-16T10:00:00.000+00:00"},"s":"I","c":"ACCESS","id":5286306,"ctx":"conn1",`+
			`"msg":"Successfully authenticated","attr":{"client":"%s","mechanism":"SCRAM-SHA-256","user":"%s","db":"admin"}}`, client, user)
	}
	queryLine := func(remote string) string {
		return fmt.Sprintf(`{"t":{"$date":"2026-12-16T10:00:01.000+00:00"},"s":"I","c":"COMMAND","id":51803,"ctx":"conn1",`+
			`"msg":"Slow query","attr":{"type":"command","ns":"test.coll","command":{"find":"coll","$db":"test"},"remote":"%s","durationMillis":1}}`, remote)
	}
	endedLine := func(remote string) string {
		return fmt.Sprintf(`{"t":{"$date":"2026-12-16T10:00:02.000+00:00"},"s":"I","c":"NETWORK","id":22944,"ctx":"conn1",`+
			`"msg":"Connection ended","attr":{"remote":"%s","connectionId":1,"connectionCount":1}}`, remote)
	}

	const (
		limit  = 3
		churn  = 10
		pooled = "10.0.0.1:40000"
		idle   = "10.0.0.2:40000"
	)
	lines := make([]string, 0, 2*churn+5)
	lines = append(lines, authLine(idle, "carol"), authLine(pooled, "alice"))
	expectedUsers := make([]string, 0, churn+2)
	// Short-lived connections without a "Connection ended" line, as mongod logs them with systemLog.quiet.
	for i := range churn {
		lines = append(lines, authLine(fmt.Sprintf("10.0.0.3:%d", 40000+i), "bob"), queryLine(pooled))
		expectedUsers = append(expectedUsers, "alice")
	}
	lines = append(lines, queryLine(idle), endedLine(pooled), queryLine(pooled))
	expectedUsers = append(expectedUsers, "", "")

	path := filepath.Join(t.TempDir(), "mongod.log")
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	l := logrus.WithField("test", t.Name())
	reader, err := filereader.NewContinuousFileReader(path, l)
	require.NoError(t, err)
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = file.WriteString(strings.Join(lines, "\n") + "\n")
	require.NoError(t, err)
	require.NoError(t, file.Close())

	connections := newConnectionUsers(limit)
	docsChan := make(chan proto.SystemProfile, len(expectedUsers))
	doneChan := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go readFile(t.Context(), reader, connections, docsChan, doneChan, &wg, l)
	t.Cleanup(func() {
		close(doneChan)
		assert.NoError(t, reader.Close())
		wg.Wait()
	})

	users := make([]string, 0, len(expectedUsers))
	for range expectedUsers {
		select {
		case doc := <-docsChan:
			users = append(users, doc.User)
		case <-time.After(timeout):
			require.FailNow(t, "timed out waiting for slow queries")
		}
	}
	assert.Equal(t, expectedUsers, users)
	assert.Equal(t, limit-1, connections.len())
}

func TestReadFileStopsWhileSending(t *testing.T) {
	t.Parallel()

	queryLine := `{"t":{"$date":"2026-12-16T10:00:01.000+00:00"},"s":"I","c":"COMMAND","id":51803,"ctx":"conn1",` +
		`"msg":"Slow query","attr":{"type":"command","ns":"test.coll","command":{"find":"coll","$db":"test"},"remote":"10.0.0.1:40000","durationMillis":1}}`

	path := filepath.Join(t.TempDir(), "mongod.log")
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	l := logrus.WithField("test", t.Name())
	reader, err := filereader.NewContinuousFileReader(path, l)
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, reader.Close())
	})
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = file.WriteString(queryLine + "\n" + queryLine + "\n")
	require.NoError(t, err)
	require.NoError(t, file.Close())

	// Nothing receives from the channel, so the second query waits for room in it.
	docsChan := make(chan proto.SystemProfile, 1)
	doneChan := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go readFile(t.Context(), reader, newConnectionUsers(maxConnectionUsers), docsChan, doneChan, &wg, l)
	require.Eventually(t, func() bool { return len(docsChan) == 1 }, timeout, delay)

	close(doneChan)
	stopped := make(chan struct{})
	go func() {
		wg.Wait()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(timeout):
		require.FailNow(t, "readFile kept sending a query after doneChan was closed")
	}
}

func TestMonitorStopClosesReaderAfterReadFileReturns(t *testing.T) {
	t.Parallel()

	queryLine := `{"t":{"$date":"2026-12-16T10:00:01.000+00:00"},"s":"I","c":"COMMAND","id":51803,"ctx":"conn1",` +
		`"msg":"Slow query","attr":{"type":"command","ns":"test.coll","command":{"find":"coll","$db":"test"},"remote":"10.0.0.1:40000","durationMillis":1}}`

	path := filepath.Join(t.TempDir(), "mongod.log")
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	l := logrus.WithField("test", t.Name())
	reader, err := filereader.NewContinuousFileReader(path, l)
	require.NoError(t, err)
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = file.WriteString(queryLine + "\n" + queryLine + "\n")
	require.NoError(t, err)
	require.NoError(t, file.Close())

	docsChan := make(chan proto.SystemProfile, 1)
	doneChan := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	monitor := NewMonitor(path, reader, l)
	monitor.Start(t.Context(), docsChan, doneChan, &wg)
	require.Eventually(t, func() bool { return len(docsChan) == 1 }, timeout, delay)

	// The reading goroutine returns and marks the monitor stopped before Stop runs.
	close(doneChan)
	wg.Wait()
	require.Eventually(t, func() bool {
		monitor.m.Lock()
		defer monitor.m.Unlock()
		return !monitor.running
	}, timeout, delay)

	monitor.Stop()
	assert.Nil(t, reader.Metrics(), "the log file is still open")
}
