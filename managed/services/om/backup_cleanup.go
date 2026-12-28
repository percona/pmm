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
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/AlekSi/pointer"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/om/duetime"
)

const (
	// How many backups the clock begins to delete at once, over all clusters.
	backupCleanupsPerPass = 5
	// How long after a failed delete the clock tries again.
	backupCleanupRetryAfter = time.Hour
	// After how many failed deletes a backup is shown as one PMM cannot delete, and tried only once a day.
	backupCleanupTriesShown = 3
	// How long after a failed delete the clock tries a backup again that is shown as one PMM cannot delete.
	backupCleanupPause = 24 * time.Hour
)

// errCleanupOver says that a backup is not to be deleted any more.
var errCleanupOver = errors.New("the backup is not to be deleted any more")

// notGoodWarnings are what a finished backup has that cannot stand in for a good one of its rule.
var notGoodWarnings = []string{backupWarningNamespacesMissing, backupWarningIncompatible, backupWarningPartlyRestored, backupWarningDeleteSent}

// backupWorth is what a backup is worth to the rule whose retention keeps it.
type backupWorth int

const (
	// A backup whose state may still change: it is neither counted nor deleted.
	backupUnsettled backupWorth = iota
	// One of no use, which goes once there is a newer good one.
	backupWorthless
	// One that is not known to be good: it does not count, and goes when a good one of its age would.
	backupUncertain
	backupGood
)

// ruleBackup is a backup and what else its retention depends on.
type ruleBackup struct {
	*models.OmBackup

	// manifest says that PMM read what the backup holds, and seen that PBM lists it since it was configured last.
	manifest bool
	seen     bool
	warnings []string
}

func (b ruleBackup) has(warnings ...string) bool {
	return slices.ContainsFunc(b.warnings, func(code string) bool { return slices.Contains(warnings, code) })
}

func (b ruleBackup) worth() backupWorth {
	switch b.Status {
	case models.OmBackupDone:
		switch {
		case !b.seen:
			return backupUnsettled
		case b.has(backupWarningNamespacesMissing, backupWarningDeleteSent):
			return backupWorthless
		case b.has(backupWarningIncompatible):
			return backupUncertain
		case b.PbmStatus != backupPbmDone:
			// Its files may be back at PBM's next read of the storage.
			return backupUnsettled
		case !b.manifest || b.has(notGoodWarnings...):
			return backupUncertain
		}
		return backupGood
	case models.OmBackupFailed, models.OmBackupCancelled:
		if !b.seen || b.has(backupWarningStalled) {
			// PBM may still be taking a stalled one.
			return backupUnsettled
		}
		return backupWorthless
	default:
		return backupUnsettled
	}
}

// mayBeGood reports whether a backup is good or may turn out to be.
func (b ruleBackup) mayBeGood() bool {
	return (b.Status == models.OmBackupDone || b.Status == models.OmBackupMissing) &&
		!b.has(backupWarningNamespacesMissing, backupWarningPartlyRestored, backupWarningDeleteSent)
}

// expiredBackup is a backup its rule does not keep, and the names of the newer good ones that is because of.
type expiredBackup struct {
	*models.OmBackup

	reliesOn []string
}

// notKept returns the backups that a rule does not keep, the oldest first, given all of its backups and which of them count
// as good.
func notKept(rule *models.OmBackupPolicyRule, backups []ruleBackup, counts func(ruleBackup) bool) []expiredBackup {
	newestFirst := slices.Clone(backups)
	slices.SortFunc(newestFirst, func(a, b ruleBackup) int {
		return cmp.Or(backupTime(b.OmBackup).Compare(backupTime(a.OmBackup)), cmp.Compare(b.Name, a.Name))
	})
	var expired []expiredBackup
	var good []*models.OmBackup
	for _, backup := range newestFirst {
		// A clock that was wrong can make a backup look older than the ones taken before it.
		var newer []*models.OmBackup
		for _, other := range good {
			if !other.FirstSeenAt.Before(backup.FirstSeenAt) {
				newer = append(newer, other)
			}
		}
		if counts(backup) {
			good = append(good, backup.OmBackup)
		}
		worth := backup.worth()
		needed := 1
		if worth != backupWorthless && rule.KeepLast != nil {
			needed = *rule.KeepLast
		}
		if worth == backupUnsettled || len(newer) < needed {
			continue
		}
		if worth != backupWorthless && rule.KeepDays != nil &&
			backupTime(newer[0]).Sub(backupTime(backup.OmBackup)) <= time.Duration(*rule.KeepDays)*24*time.Hour {
			continue
		}
		gone := expiredBackup{OmBackup: backup.OmBackup}
		for _, other := range newer[:needed] {
			gone.reliesOn = append(gone.reliesOn, other.Name)
		}
		expired = append(expired, gone)
	}
	slices.Reverse(expired)
	return expired
}

// backupTime returns when a backup started, or when PMM first saw one whose start is not known.
func backupTime(backup *models.OmBackup) time.Time {
	if backup.StartedAt != nil {
		return *backup.StartedAt
	}
	return backup.FirstSeenAt
}

// judgedRule is what a rule that applies to a cluster says of its backups there.
type judgedRule struct {
	*models.OmBackupPolicyRule

	schedule *models.OmBackupSchedule
	// first says that nothing is deleted before PMM marked what the rule does not keep, for a person to confirm.
	first bool
	// expired are the backups the rule does not keep, without the ones that wait for a confirmation.
	expired []expiredBackup
	// notAfterNext are the backups the rule would not keep if all that may be good were and a good one were taken now.
	notAfterNext []expiredBackup
	// keptAgain are backups that wait for a confirmation and are not in notAfterNext.
	keptAgain []*models.OmBackup
	// unconfirmed are the backups that go once a person confirms it.
	unconfirmed []*models.OmBackup
	// goneOnceConfirmed are the ones of them that go before another good backup.
	goneOnceConfirmed []*models.OmBackup
	// unsettled are the ended backups that PMM cannot judge now.
	unsettled []ruleBackup
}

// notKeptAfterNext returns the backups that a rule would not keep if all that may be good were and a good one were taken now.
func notKeptAfterNext(rule *models.OmBackupPolicyRule, backups []ruleBackup, now time.Time) []expiredBackup {
	latest := now
	for _, backup := range backups {
		latest = laterOf(latest, laterOf(backupTime(backup.OmBackup), backup.FirstSeenAt))
	}
	// A clock that is ahead must not make a backup look newer than the next one.
	latest = latest.Add(time.Nanosecond)
	next := ruleBackup{OmBackup: &models.OmBackup{Status: models.OmBackupDone, StartedAt: &latest, FirstSeenAt: latest}}
	return notKept(rule, append(slices.Clone(backups), next), ruleBackup.mayBeGood)
}

// judgeBackups judges the backups of the rules that apply to a cluster by PMM's records and, when it is given, by the latest
// list of PBM; it returns nothing for a cluster without backup settings applied.
func judgeBackups(q *reform.Querier, clusterID string, read *scannedBackups, now time.Time) ([]judgedRule, error) {
	rules, err := models.ListOmBackupPolicyRulesOn(q, clusterID)
	if err != nil || len(rules) == 0 {
		return nil, err
	}
	configuredAt, err := pbmConfiguredAt(q, clusterID)
	if err != nil || configuredAt == nil {
		return nil, err
	}
	schedules, err := models.ListOmBackupSchedulesOf(q, clusterID)
	if err != nil {
		return nil, err
	}
	ofRule, err := backupsOfRules(q, clusterID, rules, func(backup *models.OmBackup) bool {
		if backup.LastSeenAt == nil || !backup.LastSeenAt.After(*configuredAt) {
			return false
		}
		if read == nil {
			return true
		}
		_, listed := read.names[backup.Name]
		return listed
	})
	if err != nil {
		return nil, err
	}
	judged := make([]judgedRule, 0, len(rules))
	for _, rule := range rules {
		schedule := schedules[rule.ID]
		if schedule == nil {
			continue
		}
		backups := ofRule[rule.ID]
		at := schedule.JudgedAt
		one := judgedRule{
			OmBackupPolicyRule: rule, schedule: schedule,
			first:        at == nil || at.Before(rule.ScheduleSince) || !at.After(*configuredAt) || goodAfterLongGap(rule, backups, *at),
			notAfterNext: notKeptAfterNext(rule, backups, now),
		}
		marked := make(map[string]bool)
		for _, backup := range backups {
			if backup.worth() == backupUnsettled && backup.Status != models.OmBackupRunning {
				one.unsettled = append(one.unsettled, backup)
			}
			if !backup.CleanupUnconfirmed {
				continue
			}
			switch {
			case backup.worth() == backupUnsettled:
				marked[backup.ID] = true
			case slices.ContainsFunc(one.notAfterNext, func(other expiredBackup) bool { return other.ID == backup.ID }):
				marked[backup.ID] = true
				one.unconfirmed = append(one.unconfirmed, backup.OmBackup)
			default:
				one.keptAgain = append(one.keptAgain, backup.OmBackup)
			}
		}
		isGood := func(backup ruleBackup) bool { return backup.worth() == backupGood }
		others := slices.DeleteFunc(slices.Clone(backups), func(backup ruleBackup) bool { return marked[backup.ID] })
		one.expired = notKept(rule, others, isGood)
		if len(one.unconfirmed) != 0 {
			one.goneOnceConfirmed = commonBackups(one.unconfirmed, notKept(rule, backups, isGood))
		}
		judged = append(judged, one)
	}
	return judged, nil
}

// goodAfterLongGap reports whether a good backup that PMM saw first after it judged the rule's backups came after a gap longer
// than the days the rule keeps, with two due times missed, as it then lets go of all the older ones at once.
func goodAfterLongGap(rule *models.OmBackupPolicyRule, backups []ruleBackup, judgedAt time.Time) bool {
	if rule.KeepDays == nil {
		return false
	}
	oldestFirst := slices.Clone(backups)
	slices.SortFunc(oldestFirst, func(a, b ruleBackup) int { return backupTime(a.OmBackup).Compare(backupTime(b.OmBackup)) })
	// The gap begins at the last good backup or, when none is good any more, at the oldest that may go.
	var from *time.Time
	for _, backup := range oldestFirst {
		at := backupTime(backup.OmBackup)
		switch backup.worth() {
		case backupUncertain:
			if from == nil {
				from = &at
			}
		case backupGood:
			if from != nil && backup.FirstSeenAt.After(judgedAt) {
				// Judging marked what the rule would let go then; what it still kept can go unasked.
				since := laterOf(*from, judgedAt)
				if at.Sub(since) > time.Duration(*rule.KeepDays)*24*time.Hour && missedDueTimes(rule, since, at) {
					return true
				}
			}
			from = &at
		case backupUnsettled, backupWorthless:
		}
	}
	return false
}

// missedDueTimes reports whether a rule was due at least three times from a time to a backup, the backup's own included; it
// assumes so when the schedule cannot be read.
func missedDueTimes(rule *models.OmBackupPolicyRule, from, to time.Time) bool {
	schedule, err := duetime.Parse(rule.Cron, rule.TimeZone)
	if err != nil {
		return true
	}
	for range 3 {
		from = schedule.Next(from)
		if from.IsZero() || from.After(to) {
			return false
		}
	}
	return true
}

// commonBackups returns the backups that are among the expired ones.
func commonBackups(backups []*models.OmBackup, expired []expiredBackup) []*models.OmBackup {
	return slices.DeleteFunc(slices.Clone(backups), func(backup *models.OmBackup) bool {
		return !slices.ContainsFunc(expired, func(other expiredBackup) bool { return other.ID == backup.ID })
	})
}

// backupsOfRules returns the backups on a cluster by the rule that keeps them.
func backupsOfRules(
	q *reform.Querier, clusterID string, rules []*models.OmBackupPolicyRule, seen func(*models.OmBackup) bool,
) (map[string][]ruleBackup, error) {
	ruleIDs := make([]string, len(rules))
	for i, rule := range rules {
		ruleIDs[i] = rule.ID
	}
	backups, err := models.ListOmBackupsOfRules(q, clusterID, ruleIDs)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(backups))
	for i, backup := range backups {
		ids[i] = backup.ID
	}
	manifests, err := models.OmBackupsWithManifest(q, ids)
	if err != nil {
		return nil, err
	}
	ofRule := make(map[string][]ruleBackup, len(rules))
	for _, backup := range backups {
		warnings, err := backup.WarningCodes()
		if err != nil {
			return nil, err
		}
		ofRule[*backup.RuleID] = append(ofRule[*backup.RuleID], ruleBackup{
			OmBackup: backup, manifest: manifests[backup.ID], seen: seen(backup), warnings: warnings,
		})
	}
	return ofRule, nil
}

// toDelete returns the backups that go without a question.
func toDelete(judged []judgedRule) []expiredBackup {
	var gone []expiredBackup
	for _, rule := range judged {
		if !rule.first {
			gone = append(gone, rule.expired...)
		}
	}
	return gone
}

// markFirstChoice marks what the rules that begin to apply to a cluster would not keep after their next good backup, and takes
// the mark from what a rule keeps again; read is the latest list of PBM.
func markFirstChoice(tx *reform.TX, clusterID string, read *scannedBackups, now time.Time) error {
	err := lockBackupRecords(tx, clusterID)
	if err != nil {
		return err
	}
	err = shareAppliedPolicy(tx, clusterID)
	if err != nil {
		return err
	}
	configuredAt, err := pbmConfiguredAt(tx.Querier, clusterID)
	if err != nil || configuredAt == nil || !read.at.After(*configuredAt) {
		return err
	}
	judged, err := judgeBackups(tx.Querier, clusterID, read, now)
	if err != nil {
		return err
	}
	var marked, unmarked []string
	for _, rule := range judged {
		for _, backup := range rule.keptAgain {
			unmarked = append(unmarked, backup.ID)
		}
		if !rule.first {
			continue
		}
		for _, backup := range rule.notAfterNext {
			marked = append(marked, backup.ID)
		}
		// The rule may not keep one of these either once it is back; the mark goes then if it does.
		for _, backup := range rule.unsettled {
			marked = append(marked, backup.ID)
		}
		rule.schedule.JudgedAt = &now
		err = tx.Update(rule.schedule)
		if errors.Is(err, reform.ErrNoRows) {
			// The rule stopped applying meanwhile.
			return errCleanupOver
		}
		if err != nil {
			return fmt.Errorf("failed to store that the backups of rule %s were judged: %w", rule.ID, err)
		}
	}
	err = models.SetOmBackupsUnconfirmed(tx, unmarked, false)
	if err != nil {
		return err
	}
	return models.SetOmBackupsUnconfirmed(tx, marked, true)
}

// shareAppliedPolicy keeps the policy whose rules apply to a cluster as it is until the transaction ends.
func shareAppliedPolicy(tx *reform.TX, clusterID string) error {
	rules, err := models.ListOmBackupPolicyRulesOn(tx.Querier, clusterID)
	if err != nil || len(rules) == 0 {
		return err
	}
	_, err = models.ShareOmBackupPolicy(tx.Querier, rules[0].PolicyID)
	return err
}

// backupsDigest names an exact set of backups by their ids; it is empty for none.
func backupsDigest(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(slices.Sorted(slices.Values(ids)), "\n"))))
}

// watchPolicy returns what tells, after a change to a policy with these rules, which backups go because of it.
func (s *Service) watchPolicy(
	q *reform.Querier, policyID string, rules []*models.OmBackupPolicyRule,
) (func(*reform.TX) (*omv1.PreviewBackupPolicyUpdateResponse, error), error) {
	clusters, err := s.clustersByPolicy(q)
	if err != nil {
		return nil, err
	}
	before, err := policyBackups(q, clusters[policyID])
	if err != nil {
		return nil, err
	}
	old := make(map[string]*models.OmBackupPolicyRule, len(rules))
	for _, rule := range rules {
		old[rule.ID] = new(*rule)
	}
	return func(tx *reform.TX) (*omv1.PreviewBackupPolicyUpdateResponse, error) {
		return policyDeletions(tx, clusters[policyID], before, func(rule *models.OmBackupPolicyRule) bool {
			return old[rule.ID] != nil && keepsLess(rule, old[rule.ID])
		})
	}, nil
}

// keepsLess reports whether a rule may delete a backup that it kept as it was before.
func keepsLess(rule, before *models.OmBackupPolicyRule) bool {
	// The newest good backup stays even when the rule only has days.
	return max(1, pointer.Get(rule.KeepLast)) < max(1, pointer.Get(before.KeepLast)) ||
		pointer.Get(rule.KeepDays) < pointer.Get(before.KeepDays)
}

// policyBackups returns the ids of the backups that go without a question on every cluster a policy applies to, by cluster id.
func policyBackups(q *reform.Querier, clusters []models.OmClusterSetting) (map[string][]string, error) {
	out := make(map[string][]string, len(clusters))
	for _, cluster := range clusters {
		judged, err := judgeBackups(q, cluster.ClusterID, nil, models.Now())
		if err != nil {
			return nil, err
		}
		for _, backup := range toDelete(judged) {
			out[cluster.ClusterID] = append(out[cluster.ClusterID], backup.ID)
		}
	}
	return out, nil
}

// policyDeletions returns the backups that go, now or after the next good one, as rules keep less and that did not go before;
// where PMM cannot judge some that may be good, it has the first choice made again instead.
func policyDeletions(
	tx *reform.TX, clusters []models.OmClusterSetting, before map[string][]string, less func(*models.OmBackupPolicyRule) bool,
) (*omv1.PreviewBackupPolicyUpdateResponse, error) {
	resp := &omv1.PreviewBackupPolicyUpdateResponse{}
	var all []string
	for _, cluster := range clusters {
		judged, err := judgeBackups(tx.Querier, cluster.ClusterID, nil, models.Now())
		if err != nil {
			return nil, err
		}
		var gone, now []*models.OmBackup
		for _, rule := range judged {
			if rule.first || !less(rule.OmBackupPolicyRule) {
				continue
			}
			if slices.ContainsFunc(rule.unsettled, ruleBackup.mayBeGood) {
				rule.schedule.JudgedAt = nil
				err = tx.Update(rule.schedule)
				if err != nil {
					return nil, fmt.Errorf("failed to have the backups of rule %s judged again: %w", rule.ID, err)
				}
				continue
			}
			var ofRule []*models.OmBackup
			for _, backup := range rule.notAfterNext {
				if !backup.CleanupUnconfirmed && !slices.Contains(before[cluster.ClusterID], backup.ID) {
					ofRule = append(ofRule, backup.OmBackup)
				}
			}
			gone = append(gone, ofRule...)
			now = append(now, commonBackups(ofRule, rule.expired)...)
		}
		if len(gone) == 0 {
			continue
		}
		checked, err := justChecked(tx.Querier, cluster.ClusterID, models.Now())
		if err != nil {
			return nil, err
		}
		all = append(all, backupIDs(gone)...)
		deletions := &omv1.BackupPolicyDeletions{
			ClusterId: cluster.ClusterID, ClusterName: cluster.ClusterName,
			Backups: int32(len(gone)), BackupsNow: int32(len(now)), //nolint:gosec
			BackupsChecked: int32(countChecked(now, checked)), //nolint:gosec
		}
		deletions.OldestAt, deletions.NewestAt = backupsSpan(gone)
		resp.Clusters = append(resp.Clusters, deletions)
	}
	resp.TotalBackups, resp.Digest = int32(len(all)), backupsDigest(all) //nolint:gosec
	return resp, nil
}

func backupIDs(backups []*models.OmBackup) []string {
	ids := make([]string, len(backups))
	for i, backup := range backups {
		ids[i] = backup.ID
	}
	return ids
}

// backupsSpan returns when the oldest and the newest of some backups began, or nil for none.
func backupsSpan(backups []*models.OmBackup) (*timestamppb.Timestamp, *timestamppb.Timestamp) {
	if len(backups) == 0 {
		return nil, nil
	}
	byTime := func(a, b *models.OmBackup) int { return backupTime(a).Compare(backupTime(b)) }
	return timestamppb.New(backupTime(slices.MinFunc(backups, byTime))), timestamppb.New(backupTime(slices.MaxFunc(backups, byTime)))
}

// backupsWaiting is what waits for a person on a cluster.
type backupsWaiting struct {
	// unconfirmed are the backups that go once a person confirms it, goneOnceConfirmed how many of them before another good one.
	unconfirmed       []*models.OmBackup
	goneOnceConfirmed int
	// checked is how many of goneOnceConfirmed stay for now, as they were just checked for a restore.
	checked int
	// comparing says that a rule began to apply and PMM did not mark yet what it does not keep.
	comparing bool
	// unjudged are the ids of the ended backups in its storage that PMM cannot judge, which only a person deletes.
	unjudged []string
}

// waitingBackups returns the backups on a cluster that wait for a person.
func waitingBackups(q *reform.Querier, clusterID string) (*backupsWaiting, error) {
	judged, err := judgeBackups(q, clusterID, nil, models.Now())
	if err != nil {
		return nil, err
	}
	waiting := &backupsWaiting{}
	if len(judged) == 0 {
		return waiting, nil
	}
	checked, err := justChecked(q, clusterID, models.Now())
	if err != nil {
		return nil, err
	}
	for _, rule := range judged {
		waiting.checked += countChecked(rule.goneOnceConfirmed, checked)
		waiting.comparing = waiting.comparing || (rule.first && len(rule.notAfterNext)+len(rule.unsettled) > 0)
		waiting.unconfirmed = append(waiting.unconfirmed, rule.unconfirmed...)
		waiting.goneOnceConfirmed += len(rule.goneOnceConfirmed)
		for _, backup := range rule.unsettled {
			// The next read of PBM tells more of one that was not seen since PBM was configured.
			if backup.seen && backup.Status != models.OmBackupMissing {
				waiting.unjudged = append(waiting.unjudged, backup.ID)
			}
		}
	}
	return waiting, nil
}

// undeletableBackups counts the backups on a cluster that its rules do not keep and that PMM shows as ones it cannot delete.
func undeletableBackups(q *reform.Querier, clusterID string) (int32, error) {
	tries, err := backupCleanupTries(q, clusterID)
	if err != nil {
		return 0, err
	}
	maps.DeleteFunc(tries, func(_ string, tried backupTries) bool { return tried.count < backupCleanupTriesShown })
	if len(tries) == 0 {
		return 0, nil
	}
	judged, err := judgeBackups(q, clusterID, nil, models.Now())
	if err != nil {
		return 0, err
	}
	var n int32
	for _, backup := range toDelete(judged) {
		if tries[backup.ID].count > 0 {
			n++
		}
	}
	return n, nil
}

// ConfirmBackupDeletions lets the clock delete the backups on a cluster that wait for it; it is admin-only.
func (s *Service) ConfirmBackupDeletions(
	ctx context.Context, req *omv1.ConfirmBackupDeletionsRequest,
) (*omv1.ConfirmBackupDeletionsResponse, error) {
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		cluster, err := findPbmCluster(tx, req.GetClusterId())
		if err != nil {
			return err
		}
		waiting, err := waitingBackups(tx.Querier, cluster.ID)
		if err != nil {
			return err
		}
		ids := backupIDs(waiting.unconfirmed)
		if backupsDigest(ids) != req.GetDigest() {
			return status.Error(codes.FailedPrecondition, "the backups that wait for a confirmation changed; read them again")
		}
		return models.SetOmBackupsUnconfirmed(tx, ids, false)
	})
	if err != nil {
		return nil, enactError(err)
	}
	return &omv1.ConfirmBackupDeletionsResponse{}, nil
}

// backupTries are the clock's failed deletes of a backup.
type backupTries struct {
	count int
	// lastAt is when the last of them, operationID, began.
	lastAt      time.Time
	operationID string
}

// backupCleanupTries returns the failed deletes the clock made of the backups that are still in a cluster's storage, by
// backup id; one that ended as the backup is kept after all is none.
func backupCleanupTries(q *reform.Querier, clusterID string) (map[string]backupTries, error) {
	rows, err := q.Query("SELECT b.id, count(*), max(o.created_at), (array_agg(o.id ORDER BY o.created_at DESC))[1] "+
		"FROM om_operations o JOIN om_backups b ON b.id::text = o.params->'delete'->>'backup_id' AND b.cluster_id = o.cluster_id "+
		"WHERE o.cluster_id = $1 AND o.kind = $2 AND o.trigger = $3 AND o.status IN ($4, $5, $6) AND b.deleted_at IS NULL AND b.status <> $7 "+
		"AND NOT EXISTS (SELECT 1 FROM om_operation_steps p WHERE p.operation_id = o.id AND p.result->>'reason' = $8) GROUP BY b.id",
		clusterID, backupDeleteKind, models.OmTriggerPolicy,
		models.OmOperationFailed, models.OmOperationAbandoned, models.OmOperationCancelled, models.OmBackupMissing, backupReasonKept)
	if err != nil {
		return nil, fmt.Errorf("failed to count the failed deletes of cluster %s: %w", clusterID, err)
	}
	defer rows.Close() //nolint:errcheck
	tries := make(map[string]backupTries)
	for rows.Next() {
		var id string
		var tried backupTries
		err = rows.Scan(&id, &tried.count, &tried.lastAt, &tried.operationID)
		if err != nil {
			return nil, fmt.Errorf("failed to scan the failed deletes of a backup: %w", err)
		}
		tries[id] = tried
	}
	return tries, rows.Err()
}

// cleanupFailure says why the clock's delete of a backup ended without deleting it.
func (s *Service) cleanupFailure(operationID string) string {
	op, _, err := getOperation(s.db.Querier, operationID)
	if err != nil {
		return "PMM could not read why"
	}
	if op.ErrorCode == nil {
		return "the delete was cancelled"
	}
	// The clock abandons what failed, and only a failed operation tells its cause.
	op.Status = models.OmOperationFailed
	cause := pbmFailureOf(s.db.Querier, s.l, op)
	if cause.detail != nil {
		return *cause.detail
	}
	return cause.reason
}

// justChecked returns the ids of a cluster's backups that a restore can still start from without another check; the clock keeps
// them, as a person may be about to restore one.
func justChecked(q *reform.Querier, clusterID string, now time.Time) (map[string]bool, error) {
	checks, err := q.SelectAllFrom(models.OmRestoreCheckTable, "WHERE cluster_id = $1 AND captured_at > $2", clusterID, now.Add(-restoreCheckMaxAge))
	if err != nil {
		return nil, fmt.Errorf("failed to read the restore checks of cluster %s: %w", clusterID, err)
	}
	checked := make(map[string]bool, len(checks))
	for _, check := range checks {
		checked[check.(*models.OmRestoreCheck).BackupID] = true //nolint:forcetypeassert
	}
	return checked, nil
}

func countChecked(backups []*models.OmBackup, checked map[string]bool) int {
	n := 0
	for _, backup := range backups {
		if checked[backup.ID] {
			n++
		}
	}
	return n
}

// nextCleanup returns the backup to delete from a cluster now, or nil; read is the latest list of PBM.
func nextCleanup(q *reform.Querier, clusterID string, read *scannedBackups, now time.Time) (*expiredBackup, error) {
	judged, err := judgeBackups(q, clusterID, read, now)
	if err != nil {
		return nil, err
	}
	candidates := toDelete(judged)
	if len(candidates) == 0 {
		return nil, nil //nolint:nilnil
	}
	configuredAt, err := pbmConfiguredAt(q, clusterID)
	if err != nil || configuredAt == nil || !read.at.After(*configuredAt) {
		return nil, err
	}
	waiting, err := q.Count(models.OmBackupScheduleRunTable, "WHERE cluster_id = $1 AND state = $2", clusterID, models.OmBackupRunWaiting)
	if err != nil {
		return nil, fmt.Errorf("failed to count the waiting backups of cluster %s: %w", clusterID, err)
	}
	damaged, err := findClusterAttention(q, clusterID, AttentionRestoreIncomplete)
	if err != nil || waiting > 0 || (damaged != nil && damaged.until == nil) {
		return nil, err
	}
	tries, err := backupCleanupTries(q, clusterID)
	if err != nil {
		return nil, err
	}
	checked, err := justChecked(q, clusterID, now)
	if err != nil {
		return nil, err
	}
	stuck := func(backup expiredBackup) int {
		if tries[backup.ID].count >= backupCleanupTriesShown {
			return 1
		}
		return 0
	}
	candidates = slices.DeleteFunc(candidates, func(backup expiredBackup) bool {
		wait := backupCleanupRetryAfter
		if stuck(backup) > 0 {
			wait = backupCleanupPause
		}
		return checked[backup.ID] || backup.DeleteOperationID != nil || now.Before(tries[backup.ID].lastAt.Add(wait))
	})
	if len(candidates) == 0 {
		return nil, nil //nolint:nilnil
	}
	return new(slices.MinFunc(candidates, func(a, b expiredBackup) int {
		return cmp.Or(stuck(a)-stuck(b), backupTime(a.OmBackup).Compare(backupTime(b.OmBackup)), cmp.Compare(a.Name, b.Name))
	})), nil
}

// clustersToClean returns the clusters that have a rule that applies or a failed delete of the clock's.
func clustersToClean(q *reform.Querier) ([]string, error) {
	rows, err := q.Query("SELECT cluster_id::text FROM om_backup_schedules "+
		"UNION SELECT cluster_id::text FROM om_operations WHERE kind = $1 AND trigger = $2 AND status = $3 ORDER BY 1",
		backupDeleteKind, models.OmTriggerPolicy, models.OmOperationFailed)
	if err != nil {
		return nil, fmt.Errorf("failed to list the clusters to delete old backups of: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	var clusters []string
	for rows.Next() {
		var id string
		err = rows.Scan(&id)
		if err != nil {
			return nil, fmt.Errorf("failed to scan a cluster to delete old backups of: %w", err)
		}
		clusters = append(clusters, id)
	}
	return clusters, rows.Err()
}

// cleanUp begins to delete the oldest backup that no rule keeps on each cluster that is free, until enough deletes began, the
// step ran for long enough or PMM Extensions gave no answer.
func (c *backupClock) cleanUp(ctx context.Context) error {
	clusters, err := clustersToClean(c.svc.db.WithContext(ctx))
	if err != nil {
		return err
	}
	longestUntriedFirst(clusters, c.cleaned)
	maps.DeleteFunc(c.notCleaned, func(clusterID, _ string) bool { return !slices.Contains(clusters, clusterID) })
	stops, err := c.cleanupStops(ctx, clusters)
	if err != nil {
		return err
	}
	limited, cancel := context.WithTimeout(ctx, c.startsFor)
	defer cancel()
	begun := 0
	var errs []error
	for _, clusterID := range clusters {
		if begun == backupCleanupsPerPass || limited.Err() != nil || !c.leads() {
			break
		}
		result, err := c.cleanUpCluster(limited, clusterID)
		if ctx.Err() != nil {
			break
		}
		if result == cleanupBegan {
			begun++
		}
		c.cleaned[clusterID] = c.now()
		if status.Code(err) == codes.FailedPrecondition {
			errs = append(errs, c.recordCleanupStop(ctx, stops[clusterID], clusterID, err))
			continue
		}
		if stops[clusterID] != nil && result != cleanupWaits {
			errs = append(errs, models.DeleteOmBackupCleanupStop(c.svc.db.WithContext(ctx), clusterID))
		}
		if err == nil {
			delete(c.notCleaned, clusterID)
			continue
		}
		if c.notCleaned[clusterID] != err.Error() {
			c.notCleaned[clusterID] = err.Error()
			errs = append(errs, fmt.Errorf("cluster %s: %w", clusterID, err))
		}
		reason, _ := backupRunRefusal(err)
		if limited.Err() != nil || reason == backupRunUnavailable {
			break
		}
	}
	return errors.Join(errs...)
}

// cleanupStops returns why the clean-up of clusters is refused, by cluster id, and forgets the clusters that need none.
func (c *backupClock) cleanupStops(ctx context.Context, clusters []string) (map[string]*models.OmBackupCleanupStop, error) {
	q := c.svc.db.WithContext(ctx)
	stops, err := models.ListOmBackupCleanupStops(q, "")
	if err != nil {
		return nil, err
	}
	for clusterID := range stops {
		if slices.Contains(clusters, clusterID) {
			continue
		}
		err = models.DeleteOmBackupCleanupStop(q, clusterID)
		if err != nil {
			return nil, err
		}
	}
	return stops, nil
}

// recordCleanupStop stores why the clean-up of a cluster is refused when that changed, and returns once an error for one that
// has been refused for the same reason for long.
func (c *backupClock) recordCleanupStop(ctx context.Context, stop *models.OmBackupCleanupStop, clusterID string, refusal error) error {
	_, detail := backupRunRefusal(refusal)
	if stop == nil || stop.Detail != detail {
		return models.SaveOmBackupCleanupStop(c.svc.db.WithContext(ctx),
			&models.OmBackupCleanupStop{ClusterID: clusterID, Detail: detail, Since: c.now()})
	}
	if c.stopsLogged[clusterID].Equal(stop.Since) || !cleanupStopLasts(stop, c.now()) {
		return nil
	}
	c.stopsLogged[clusterID] = stop.Since
	return fmt.Errorf("cluster %s: old backups have not been deleted for an hour: %w", clusterID, refusal)
}

// cleanupStopLasts reports whether the clean-up of a cluster has been refused for so long that a person should know.
func cleanupStopLasts(stop *models.OmBackupCleanupStop, now time.Time) bool {
	return stop != nil && now.Sub(stop.Since) >= backupCleanupRetryAfter
}

// cleanupResult is what the clock did for a cluster's old backups.
type cleanupResult int

const (
	// The clock cannot tell now, or tries again later.
	cleanupWaits cleanupResult = iota
	// No backup is to be deleted.
	cleanupDone
	cleanupBegan
)

// cleanupHeldUp reports whether PBM is busy, and refuses the clean-up while an operation that stalled holds it up.
func cleanupHeldUp(q *reform.Querier, clusterID string, facts map[string]any) (bool, error) {
	running, err := pbmHeldUpBy(q, clusterID, facts)
	if err != nil || running == nil {
		return false, err
	}
	if running.Stalled {
		return false, status.Errorf(codes.FailedPrecondition, "cluster %s: %s", clusterID, pbmStalledText(pbmStalledReason(running.Type), ""))
	}
	return true, nil
}

// cleanUpCluster ends the clock's delete that failed, once PBM was seen idle since, marks what a rule that begins to apply
// does not keep, and begins to delete the next backup.
func (c *backupClock) cleanUpCluster(ctx context.Context, clusterID string) (cleanupResult, error) {
	q := c.svc.db.WithContext(ctx)
	now := c.now()
	judged, err := judgeBackups(q, clusterID, nil, now)
	if err != nil {
		return cleanupWaits, err
	}
	toMark := slices.ContainsFunc(judged, func(rule judgedRule) bool { return rule.first || len(rule.keptAgain) > 0 })
	failed, err := failedCleanup(q, clusterID)
	if err != nil {
		return cleanupWaits, err
	}
	if failed == "" && !toMark && len(toDelete(judged)) == 0 {
		return cleanupDone, nil
	}
	facts, _, err := c.svc.pbmFactReader.Observation(ctx, subjectKindCluster, clusterID, scanProfileManaged)
	if err != nil {
		return cleanupWaits, err
	}
	read, _, err := scannedBackupsOf(facts)
	if err != nil || read == nil || now.Sub(read.at) > pbmStaleAfter {
		return cleanupWaits, err
	}
	busy, err := cleanupHeldUp(q, clusterID, facts)
	if err != nil || busy {
		return cleanupWaits, err
	}
	if failed != "" {
		err = c.svc.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
			err := lockBackupRecords(tx, clusterID)
			if err != nil {
				return err
			}
			return c.svc.abandonFailed(tx, failed, read.at)
		})
		if errors.Is(err, errPbmNotRead) || status.Code(err) == codes.FailedPrecondition {
			// The next read of PBM is awaited, or a person resumed or abandoned it meanwhile.
			return cleanupWaits, nil
		}
		if err != nil {
			return cleanupWaits, err
		}
	}
	if !read.complete {
		return cleanupWaits, nil
	}
	if toMark {
		err = c.svc.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error { return markFirstChoice(tx, clusterID, read, now) })
		if errors.Is(err, errCleanupOver) {
			return cleanupWaits, nil
		}
		if err != nil {
			return cleanupWaits, err
		}
	}
	backup, err := nextCleanup(q, clusterID, read, now)
	if err != nil || backup == nil {
		return cleanupWaits, err
	}
	_, err = c.svc.startDelete(asService(ctx), backup.ID, models.OmTriggerPolicy, func(tx *reform.TX) ([]string, error) {
		return stillToDelete(tx, backup.OmBackup, read, now)
	})
	if errors.Is(err, errCleanupOver) {
		return cleanupWaits, nil
	}
	if err != nil {
		return cleanupWaits, err
	}
	return cleanupBegan, nil
}

// failedCleanup returns the clock's delete on a cluster that failed and is still open, or empty.
func failedCleanup(q *reform.Querier, clusterID string) (string, error) {
	var id string
	err := q.QueryRow("SELECT id FROM om_operations WHERE cluster_id = $1 AND kind = $2 AND trigger = $3 AND status = $4",
		clusterID, backupDeleteKind, models.OmTriggerPolicy, models.OmOperationFailed).Scan(&id)
	if err != nil && !errors.Is(err, reform.ErrNoRows) {
		return "", fmt.Errorf("failed to look for a failed delete on cluster %s: %w", clusterID, err)
	}
	return id, nil
}

// stillToDelete returns the names of the good backups for which a backup goes that was chosen before the cluster was locked,
// refuses with errCleanupOver when it stays, and keeps its rule as it is until the transaction ends.
func stillToDelete(tx *reform.TX, backup *models.OmBackup, read *scannedBackups, now time.Time) ([]string, error) {
	err := lockRetention(tx, backup)
	if err != nil {
		return nil, err
	}
	next, err := nextCleanup(tx.Querier, backup.ClusterID, read, now)
	if err != nil {
		return nil, err
	}
	if next == nil || next.ID != backup.ID {
		return nil, errCleanupOver
	}
	return next.reliesOn, nil
}

// lockRetention keeps the rule of a backup, and that it applies to the cluster, as they are until the transaction ends, and
// refuses when it does not apply, with errCleanupOver, or when another cluster has the storage path too.
func lockRetention(tx *reform.TX, backup *models.OmBackup) error {
	if backup.RuleID == nil {
		return errCleanupOver
	}
	rules, err := models.FindOmBackupPolicyRules(tx.Querier, []string{*backup.RuleID})
	if err != nil {
		return err
	}
	_, err = models.ShareOmBackupPolicy(tx.Querier, rules[*backup.RuleID].PolicyID)
	if err != nil {
		return err
	}
	_, err = models.ShareOmBackupSchedule(tx, backup.ClusterID, *backup.RuleID)
	if errors.Is(err, models.ErrNotFound) {
		return errCleanupOver
	}
	if err != nil {
		return err
	}
	err = lockBackupLocations(tx.Querier)
	if err != nil {
		return err
	}
	return refuseSharedLocations(tx.Querier, backup.ClusterID)
}

// refuseKeptBackup refuses, with a pbmRefusalError, to send the clock's delete of a backup that is to stay by now.
func refuseKeptBackup(tx *reform.TX, backup *models.OmBackup) error {
	kept := &pbmRefusalError{reason: backupReasonKept, text: "backup " + backup.Name + " is kept now"}
	err := lockRetention(tx, backup)
	if errors.Is(err, errCleanupOver) {
		return kept
	}
	if err != nil {
		return err
	}
	judged, err := judgeBackups(tx.Querier, backup.ClusterID, nil, models.Now())
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(toDelete(judged), func(other expiredBackup) bool { return other.ID == backup.ID }) {
		return kept
	}
	return nil
}
