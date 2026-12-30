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

package om

import (
	"slices"
	"time"
)

// Clock limits of a restore, in seconds of MongoDB's cluster time or of a host's clock.
const (
	// PBM itself takes an agent for lost after this.
	restoreSilentAfter = 30
	restoreDeadAfter   = 300
	// An agent takes a command that is at most this much older than its process.
	restoreCommandSlack = 60
)

// restoreDeadReads is how many reads in a row must show a restore as dead.
const restoreDeadReads = 3

// restoreSettledLimit is how many settled commands a host step takes.
const restoreSettledLimit = 4000

// PBM's status of a restore; the other ones are of a restore that has not ended.
const (
	pbmRestoreDone       = "done"
	pbmRestorePartlyDone = "partlyDone"
	pbmRestoreCanceled   = "canceled"
	pbmRestoreError      = "error"
)

// restoreErrorAgentLost is PBM's error of a restore whose agent fell silent, which may go on nevertheless.
const restoreErrorAgentLost = "agent_lost"

// pbmLockRestore is the type of a restore's lock.
const pbmLockRestore = "restore"

// restoreState is what a restore_state step read from the primary: PBM's restore commands, records and locks, and MongoDB's
// cluster time after them, the one clock their heartbeats compare with.
type restoreState struct {
	// ReadAt is the time by the clock of the host the step ran on, before it read anything.
	ReadAt            int64            `json:"read_at"`
	Member            string           `json:"member"`
	ReplicaSet        string           `json:"replica_set"`
	ClusterTime       int64            `json:"cluster_time"`
	Commands          []restoreCommand `json:"commands"`
	CommandsTruncated bool             `json:"commands_truncated"`
	Records           []restoreRecord  `json:"records"`
	Locks             []restoreLock    `json:"locks"`

	Members []inventoryMember `json:"members"`
	Clients []inventoryClient `json:"clients"`
}

// restoreCommand is one restore command PBM's agents poll; it waits as long as PBM has no record of its restore.
type restoreCommand struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Backup    string `json:"backup"`
	SentAt    int64  `json:"sent_at"`
	HasRecord bool   `json:"has_record"`
}

// restoreRecord is what PBM keeps of one restore.
type restoreRecord struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Backup         string  `json:"backup"`
	Status         string  `json:"status"`
	HeartbeatAt    *int64  `json:"heartbeat_at"`
	DataDropped    bool    `json:"data_dropped"`
	ErrorCode      *string `json:"error_code"`
	ErrorNamespace *string `json:"error_namespace"`
}

// restoreLock is one of PBM's locks, a dead one too.
type restoreLock struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Node        string `json:"node"`
	HeartbeatAt *int64 `json:"heartbeat_at"`
}

// readable reports whether a reading has every list a conclusion counts on; one that is absent is not an empty one.
func (s *restoreState) readable() bool {
	return s != nil && s.ReadAt > 0 && s.Member != "" && s.ClusterTime > 0 && s.Commands != nil && s.Records != nil && s.Locks != nil
}

// record returns PBM's record of a restore, or nil.
func (s *restoreState) record(name string) *restoreRecord {
	i := slices.IndexFunc(s.Records, func(record restoreRecord) bool { return record.Name == name })
	if i < 0 {
		return nil
	}
	return &s.Records[i]
}

// lockOf returns the lock of a restore, or nil; its record may lack the id, which its command then has.
func (s *restoreState) lockOf(record restoreRecord) *restoreLock {
	id := record.ID
	if id == "" {
		for _, command := range s.Commands {
			if command.Name == record.Name {
				id = command.ID
			}
		}
	}
	i := slices.IndexFunc(s.Locks, func(lock restoreLock) bool { return id != "" && lock.ID == id })
	if i < 0 {
		return nil
	}
	return &s.Locks[i]
}

// holds reports whether a lock is the one of the restore that PBM calls by the name.
func (s *restoreState) holds(name string, lock restoreLock) bool {
	record := s.record(name)
	if record == nil {
		record = &restoreRecord{Name: name}
	}
	own := s.lockOf(*record)
	return own != nil && own.ID == lock.ID
}

// waiting returns the commands without a record but those whose ids are settled.
func (s *restoreState) waiting(settled []string) []restoreCommand {
	var waiting []restoreCommand
	for _, command := range s.Commands {
		if !command.HasRecord && !slices.Contains(settled, command.ID) {
			waiting = append(waiting, command)
		}
	}
	return waiting
}

// recorded returns the ids of the commands that have a record or had one in an earlier reading; an id whose command is gone is
// dropped, unless the reading left commands out.
func (s *restoreState) recorded(before []string) []string {
	ids := []string{}
	for _, command := range s.Commands {
		if command.HasRecord || slices.Contains(before, command.ID) {
			ids = append(ids, command.ID)
		}
	}
	if !s.CommandsTruncated {
		return ids
	}
	for _, id := range before {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// busy reports whether PBM works on the cluster: a lock, or the record of an unended restore, has a recent heartbeat.
func (s *restoreState) busy() bool {
	for _, lock := range s.Locks {
		if s.fresh(lock.HeartbeatAt, restoreSilentAfter) {
			return true
		}
	}
	return slices.ContainsFunc(s.Records, func(record restoreRecord) bool {
		return !record.ended() && s.fresh(record.HeartbeatAt, restoreDeadAfter)
	})
}

// fresh reports whether a heartbeat is at most limit seconds old.
func (s *restoreState) fresh(heartbeat *int64, limit int64) bool {
	return heartbeat != nil && s.ClusterTime-*heartbeat <= limit
}

// ended reports whether PBM ended the restore.
func (r *restoreRecord) ended() bool {
	return slices.Contains([]string{pbmRestoreDone, pbmRestorePartlyDone, pbmRestoreCanceled, pbmRestoreError}, r.Status)
}

// restoreVerdict is what one reading says of a restore that PBM has started.
type restoreVerdict int

const (
	// The reading says nothing of the restore.
	restoreVerdictUnknown restoreVerdict = iota
	restoreVerdictRunning
	// PBM has lost sight of the restore, which may go on.
	restoreVerdictSilent
	// Nothing has moved the restore for so long that its agent may be fenced.
	restoreVerdictDead
	restoreVerdictDone
	restoreVerdictFailed
)

// judgeRestore says how a restore stands by a reading, and how many readings in a row have shown it dead, of which deadReads
// came before; every time in it is cluster time, so none is compared with a clock of PMM or a host.
func judgeRestore(state *restoreState, name string, deadReads int) (restoreVerdict, int) {
	if !state.readable() {
		return restoreVerdictUnknown, 0
	}
	record := state.record(name)
	if record == nil {
		return restoreVerdictUnknown, 0
	}
	if record.Status == pbmRestoreDone {
		return restoreVerdictDone, 0
	}
	if record.ended() {
		return restoreVerdictFailed, 0
	}
	var last int64
	if record.HeartbeatAt != nil {
		last = *record.HeartbeatAt
	}
	lock := state.lockOf(*record)
	if lock != nil && lock.HeartbeatAt != nil {
		last = max(last, *lock.HeartbeatAt)
	}
	age := state.ClusterTime - last
	switch {
	case last == 0:
		// Without any heartbeat there is no age to judge.
		return restoreVerdictSilent, 0
	case age <= restoreSilentAfter:
		return restoreVerdictRunning, 0
	case age <= restoreDeadAfter:
		return restoreVerdictSilent, 0
	case deadReads+1 < restoreDeadReads:
		return restoreVerdictSilent, deadReads + 1
	}
	return restoreVerdictDead, deadReads + 1
}

// agentProcess is what a pbm_agent_restart step says of a member's backup agent, in the time of that member's own clock.
type agentProcess struct {
	Running        bool   `json:"running"`
	StartedAt      *int64 `json:"started_at"`
	OtherProcesses int    `json:"other_processes"`
	// ForeignProcesses are those of users who neither run the unit nor are root.
	ForeignProcesses int   `json:"foreign_processes"`
	ReadAt           int64 `json:"read_at"`
}

// mayTake reports whether the member's agent, or one started later, may still take a command; nil is a member not read.
func (p *agentProcess) mayTake(command restoreCommand) bool {
	if p == nil || p.OtherProcesses > 0 {
		return true
	}
	started := p.ReadAt
	if p.Running {
		if p.StartedAt == nil {
			return true
		}
		started = *p.StartedAt
	}
	return started <= command.SentAt+restoreCommandSlack
}

// settledCommands returns the ids of the waiting commands that no data-bearing member's agent can take any more, and the
// commands that one still may.
func settledCommands(waiting []restoreCommand, agents []*agentProcess) ([]string, []restoreCommand) {
	var settled []string
	var open []restoreCommand
	for _, command := range waiting {
		if len(agents) == 0 || slices.ContainsFunc(agents, func(p *agentProcess) bool { return p.mayTake(command) }) {
			open = append(open, command)
			continue
		}
		settled = append(settled, command.ID)
	}
	return settled, open
}

// ownCommands returns the restore commands for a backup that were not there before PMM sent its own, within the time the
// host ran the start when that is known.
func ownCommands(state *restoreState, backup string, seen []string, from, until *int64) []restoreCommand {
	var own []restoreCommand
	for _, command := range state.Commands {
		if command.Backup != backup || slices.Contains(seen, command.ID) || (from != nil && command.SentAt < *from) ||
			(from != nil && until != nil && command.SentAt > *until) {
			continue
		}
		own = append(own, command)
	}
	return own
}

// newSince reports whether PBM has a restore command, record or lock that an earlier reading did not show.
func (s *restoreState) newSince(commands, records []string) bool {
	return s.CommandsTruncated ||
		slices.ContainsFunc(s.Commands, func(command restoreCommand) bool { return !slices.Contains(commands, command.ID) }) ||
		slices.ContainsFunc(s.Records, func(record restoreRecord) bool { return !slices.Contains(records, record.Name) }) ||
		slices.ContainsFunc(s.Locks, func(lock restoreLock) bool {
			return lock.Type == pbmLockRestore && !slices.Contains(commands, lock.ID)
		})
}

// memberDown returns the host of a data-bearing member the primary cannot use, or empty when there is none.
func (s *restoreState) memberDown() string {
	for _, member := range s.Members {
		if !member.Arbiter && (!member.Healthy || !slices.Contains(restoreMemberStates, member.State)) {
			return agentNode(member.Host)
		}
	}
	return ""
}

// since returns how long ago a time was, and nothing for one that is unset.
func since(at *time.Time) time.Duration {
	if at == nil {
		return 0
	}
	return time.Since(*at)
}
