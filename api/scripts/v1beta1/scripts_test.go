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

package scriptsv1beta1

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/durationpb"

	agentv1 "github.com/percona/pmm/api/agent/v1"
)

const testRunID = "3f2c1c1e-8f4b-4f5e-9d5a-0c1b2a3d4e5f"

func validStartRunRequest() *StartRunRequest {
	return &StartRunRequest{
		RunId:      testRunID,
		PmmAgentId: "5a0b6d0e-3c1f-4a55-9a59-6f7f4b1f0c11",
		Files:      []*RunFile{{Name: "run.sh", Content: "echo ok\n"}},
		Command:    []string{"/bin/sh", "run.sh"},
	}
}

func runIDs(count int) []string {
	ids := make([]string, count)
	for i := range ids {
		ids[i] = fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
	}
	return ids
}

func runFiles(count int) []*RunFile {
	files := make([]*RunFile, count)
	for i := range files {
		files[i] = &RunFile{Name: fmt.Sprintf("file-%d", i)}
	}
	return files
}

func TestStartRunRequestValidation(t *testing.T) {
	t.Parallel()

	for _, mode := range []uint32{0, 0o400, 0o500, 0o600, 0o700} {
		t.Run(fmt.Sprintf("valid with mode %#o", mode), func(t *testing.T) {
			t.Parallel()

			request := validStartRunRequest()
			request.Files[0].Mode = mode
			require.NoError(t, request.ValidateAll())
		})
	}

	t.Run("valid with a file name of 255 bytes", func(t *testing.T) {
		t.Parallel()

		request := validStartRunRequest()
		request.Files[0].Name = strings.Repeat("é", 127) + "a"
		require.NoError(t, request.ValidateAll())
	})

	for _, name := range []string{".env", "..report", "a.b"} {
		t.Run("valid with the file name "+name, func(t *testing.T) {
			t.Parallel()

			request := validStartRunRequest()
			request.Files[0].Name = name
			require.NoError(t, request.ValidateAll())
		})
	}

	invalid := map[string]func(*StartRunRequest){
		"empty run_id":                   func(r *StartRunRequest) { r.RunId = "" },
		"run_id that is not a UUID":      func(r *StartRunRequest) { r.RunId = "not-a-uuid" },
		"no pmm_agent_id":                func(r *StartRunRequest) { r.PmmAgentId = "" },
		"empty command":                  func(r *StartRunRequest) { r.Command = nil },
		"empty command item":             func(r *StartRunRequest) { r.Command = []string{"/bin/sh", ""} },
		"empty file name":                func(r *StartRunRequest) { r.Files[0].Name = "" },
		"file name with a path":          func(r *StartRunRequest) { r.Files[0].Name = "a/b" },
		"file name of 256 bytes":         func(r *StartRunRequest) { r.Files[0].Name = strings.Repeat("é", 128) },
		"file name of one dot":           func(r *StartRunRequest) { r.Files[0].Name = "." },
		"file name of two dots":          func(r *StartRunRequest) { r.Files[0].Name = ".." },
		"file mode 0644":                 func(r *StartRunRequest) { r.Files[0].Mode = 0o644 },
		"file mode 0200":                 func(r *StartRunRequest) { r.Files[0].Mode = 0o200 },
		"file mode 01600":                func(r *StartRunRequest) { r.Files[0].Mode = 0o1600 },
		"file mode 0777":                 func(r *StartRunRequest) { r.Files[0].Mode = 0o777 },
		"env name that starts with 1":    func(r *StartRunRequest) { r.Env = []*EnvVar{{Name: "1X", Value: "v"}} },
		"env name with a dash":           func(r *StartRunRequest) { r.Env = []*EnvVar{{Name: "A-B", Value: "v"}} },
		"timeout of 7 days and 1 s":      func(r *StartRunRequest) { r.Timeout = durationpb.New(7*24*time.Hour + time.Second) },
		"negative timeout":               func(r *StartRunRequest) { r.Timeout = durationpb.New(-time.Second) },
		"start_within of 24 h and 1 s":   func(r *StartRunRequest) { r.StartWithin = durationpb.New(24*time.Hour + time.Second) },
		"keep_files_for of 24 h and 1 s": func(r *StartRunRequest) { r.KeepFilesFor = durationpb.New(24*time.Hour + time.Second) },
		"negative max_output_bytes":      func(r *StartRunRequest) { r.MaxOutputBytes = -1 },
		"max_output_bytes over 100 MiB":  func(r *StartRunRequest) { r.MaxOutputBytes = 100<<20 + 1 },
	}
	for name, change := range invalid {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			request := validStartRunRequest()
			change(request)
			require.Error(t, request.ValidateAll())
		})
	}
}

func TestListRunsRequestValidation(t *testing.T) {
	t.Parallel()

	require.NoError(t, (&ListRunsRequest{}).ValidateAll())
	require.NoError(t, (&ListRunsRequest{RunIds: runIDs(1000)}).ValidateAll())
	require.Error(t, (&ListRunsRequest{RunIds: runIDs(1001)}).ValidateAll())
	require.Error(t, (&ListRunsRequest{RunIds: []string{testRunID, "not-a-uuid"}}).ValidateAll())

	pageSize := int32(1001)
	require.Error(t, (&ListRunsRequest{PageSize: &pageSize}).ValidateAll())
}

func TestReadRunFileRequestValidation(t *testing.T) {
	t.Parallel()

	require.NoError(t, (&ReadRunFileRequest{RunId: testRunID, Name: "report.txt", Length: 2097152}).ValidateAll())
	require.Error(t, (&ReadRunFileRequest{RunId: testRunID, Name: "report.txt", Length: 2097153}).ValidateAll())
	require.Error(t, (&ReadRunFileRequest{RunId: testRunID, Name: "report.txt"}).ValidateAll())
	require.Error(t, (&ReadRunFileRequest{RunId: testRunID, Name: "a/b", Length: 1}).ValidateAll())
	require.Error(t, (&ReadRunFileRequest{RunId: testRunID, Name: ".", Length: 1}).ValidateAll())
	require.Error(t, (&ReadRunFileRequest{RunId: testRunID, Name: "..", Length: 1}).ValidateAll())
	require.NoError(t, (&ReadRunFileRequest{RunId: testRunID, Name: "..report", Length: 1}).ValidateAll())
	require.Error(t, (&ReadRunFileRequest{RunId: testRunID, Name: "report.txt", Offset: -1, Length: 1}).ValidateAll())
}

func TestDefinitionMatchesLimits(t *testing.T) {
	t.Parallel()

	durations := map[string]struct {
		limit time.Duration
		set   func(*StartRunRequest, *durationpb.Duration)
	}{
		"timeout":        {agentv1.RunScriptMaxTimeout, func(r *StartRunRequest, d *durationpb.Duration) { r.Timeout = d }},
		"start_within":   {agentv1.RunScriptMaxStartWithin, func(r *StartRunRequest, d *durationpb.Duration) { r.StartWithin = d }},
		"keep_files_for": {agentv1.RunScriptMaxKeepFilesFor, func(r *StartRunRequest, d *durationpb.Duration) { r.KeepFilesFor = d }},
	}
	for name, tt := range durations {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			atLimit := validStartRunRequest()
			tt.set(atLimit, durationpb.New(tt.limit))
			require.NoError(t, atLimit.ValidateAll())

			pastLimit := validStartRunRequest()
			tt.set(pastLimit, durationpb.New(tt.limit+time.Nanosecond))
			require.Error(t, pastLimit.ValidateAll())
		})
	}

	t.Run("files", func(t *testing.T) {
		t.Parallel()

		atLimit := validStartRunRequest()
		atLimit.Files = runFiles(agentv1.RunScriptMaxFiles)
		require.NoError(t, atLimit.ValidateAll())

		pastLimit := validStartRunRequest()
		pastLimit.Files = runFiles(agentv1.RunScriptMaxFiles + 1)
		require.Error(t, pastLimit.ValidateAll())
	})

	t.Run("max_output_bytes", func(t *testing.T) {
		t.Parallel()

		atLimit := validStartRunRequest()
		atLimit.MaxOutputBytes = agentv1.RunScriptMaxOutputBytes
		require.NoError(t, atLimit.ValidateAll())

		pastLimit := validStartRunRequest()
		pastLimit.MaxOutputBytes = agentv1.RunScriptMaxOutputBytes + 1
		require.Error(t, pastLimit.ValidateAll())
	})

	t.Run("read length", func(t *testing.T) {
		t.Parallel()

		atLimit := &ReadRunFileRequest{RunId: testRunID, Name: "report.txt", Length: agentv1.RunScriptMaxReadBytes}
		require.NoError(t, atLimit.ValidateAll())

		pastLimit := &ReadRunFileRequest{RunId: testRunID, Name: "report.txt", Length: agentv1.RunScriptMaxReadBytes + 1}
		require.Error(t, pastLimit.ValidateAll())
	})
}
