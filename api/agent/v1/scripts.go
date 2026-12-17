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

package agentv1

import "time"

// Limits of a run_script job. pmm-agent applies them, and pmm-managed checks a request against
// those that bound a request before it sends one, so both sides read them from here.
const (
	// RunScriptMaxFilesBytes is the most the names and contents of a run's files may add up to.
	RunScriptMaxFilesBytes = 1 << 20
	// RunScriptMaxFiles is the most files a run may have.
	RunScriptMaxFiles = 64
	// RunScriptMaxCommandEnvBytes is the most a run's command and environment may add up to.
	RunScriptMaxCommandEnvBytes = 64 << 10
	// RunScriptDefaultTimeout is the time limit of a run that names none.
	RunScriptDefaultTimeout = 24 * time.Hour
	// RunScriptMaxTimeout is the longest time limit a run may ask for.
	RunScriptMaxTimeout = 7 * 24 * time.Hour
	// RunScriptDefaultStartWithin is how long a run that names no limit may wait for a free slot.
	RunScriptDefaultStartWithin = time.Hour
	// RunScriptMaxStartWithin is the longest wait for a free slot a run may ask for.
	RunScriptMaxStartWithin = 24 * time.Hour
	// RunScriptDefaultMaxOutputBytes is the output limit of a run that names none.
	RunScriptDefaultMaxOutputBytes = 16 << 20
	// RunScriptMaxOutputBytes is the largest output limit a run may ask for.
	RunScriptMaxOutputBytes = 100 << 20
	// RunScriptDefaultFileMode is the mode of a file that names none.
	RunScriptDefaultFileMode = 0o600
	// RunScriptDefaultKeepFilesFor is how long the output files of a run that names no period are kept.
	RunScriptDefaultKeepFilesFor = time.Hour
	// RunScriptMaxKeepFilesFor is the longest a run may ask for its output files to be kept.
	RunScriptMaxKeepFilesFor = 24 * time.Hour
	// RunScriptCapacity is how many runs of a host may be running at the same time.
	RunScriptCapacity = 16
	// RunScriptQueue is how many more runs a host lets wait for a free slot. A run counts against
	// the two limits until its result is acknowledged.
	RunScriptQueue = 64
	// RunScriptRunQueueBytes is the most output pmm-agent queues for one run.
	RunScriptRunQueueBytes = 4 << 20
	// RunScriptHostQueueBytes is the most output pmm-agent queues for all runs of a host.
	RunScriptHostQueueBytes = 32 << 20
	// RunScriptKeptTailBytes is the most of the end of a run's output that pmm-agent always keeps,
	// beside its queue: this, or half of the run's output limit when that is less.
	RunScriptKeptTailBytes = 64 << 10
	// RunScriptMaxBatchBytes is the most one batch of progress and results carries.
	RunScriptMaxBatchBytes = 256 << 10
	// RunScriptStopGrace is how long a stopped run has between SIGTERM and SIGKILL.
	RunScriptStopGrace = 5 * time.Second
	// RunScriptShutdownTimeout is how long a stopping pmm-agent waits for its results to be acknowledged.
	RunScriptShutdownTimeout = 5 * time.Second
	// RunScriptMaxReadBytes is the most one read of a run's file returns.
	RunScriptMaxReadBytes = 2 << 20
	// RunScriptOOMScoreAdj is the oom_score_adj of every run, so that the kernel picks a run first.
	RunScriptOOMScoreAdj = 1000
	// RunScriptSignalHold is how long the result of a run ended by a SIGTERM pmm-agent did not send is held.
	RunScriptSignalHold = time.Second
	// RunScriptSweepBudget is the most time the sweep of left-over processes takes at start-up.
	RunScriptSweepBudget = 15 * time.Second

	// RunScriptIDEnv names the variable that carries the run's id.
	RunScriptIDEnv = "PMM_RUN_ID"
	// RunScriptAgentIDEnv names the variable that carries the id of the pmm-agent that started the run.
	RunScriptAgentIDEnv = "PMM_RUN_AGENT_ID"
	// RunScriptDirEnv names the variable that carries the run directory.
	RunScriptDirEnv = "PMM_RUN_DIR"
	// RunScriptOutputDirEnv names the variable that carries the run's output directory.
	RunScriptOutputDirEnv = "PMM_RUN_OUTPUT_DIR"
)
