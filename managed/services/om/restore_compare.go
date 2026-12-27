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
	"maps"
	"reflect"
	"slices"
	"strings"
)

// What a comparison of a backup with a cluster did not compare.
const (
	compareBackupUnknown     = "backup_contents_unknown"
	compareBackupNotRead     = "backup_not_read"
	compareBackupNamesCut    = "backup_namespaces_cut"
	compareClusterNamesCut   = "cluster_namespaces_cut"
	compareDatabasesCut      = "cluster_databases_cut"
	compareOptionsAndIndexes = "options_and_indexes"
	compareSomeOptions       = "some_options_and_indexes"
	compareCollations        = "collations"
	comparePartialFilters    = "partial_filters"
	compareValidators        = "validators"
	compareViews             = "view_definitions"
	compareUsersNotRecorded  = "users_not_recorded"
	compareRolesNotRecorded  = "roles_not_recorded"
	compareClusterUsersCut   = "cluster_users_cut"
	compareClusterRolesCut   = "cluster_roles_cut"
	compareDDLDuringBackup   = backupWarningDDL
	compareDDLUnknown        = backupWarningDDLUnknown
	compareStructureChanged  = "structure_changes_after"
	compareStructureUnknown  = "structure_changes_unknown"
	compareAccountsChanged   = "account_changes_after"
	compareAccountsUnknown   = "account_changes_unknown"
	compareClusterChanged    = "cluster_changed_during_read"
	compareOtherOptions      = "other_options"
	compareOtherNotRecorded  = "other_options_not_recorded"
	compareKeyOrder          = "index_key_order"
	compareAccountDetails    = "account_details"
	compareNamesFromCluster  = "names_from_cluster"
	compareUnsettled         = "namespaces_unsettled"
	compareDuringUnknown     = "namespaces_during_unknown"
)

// compareNeverCodes are what PMM never compares though both sides have it, which leaves no part of either unread.
var compareNeverCodes = []string{
	compareCollations, comparePartialFilters, compareValidators, compareViews, compareOtherOptions, compareAccountDetails,
	compareNamesFromCluster,
}

// uncertainKey is the name the host step gives, among an index's other options, a key whose fields it may show in another
// order.
const uncertainKey = "key"

// Options the host step names among those it does not describe whole though their presence is compared by a field of their
// own, and those whose content has a code of its own.
var (
	comparedByField = []string{uncertainKey, "validator", "collation", "capped", "clusteredIndex", "partialFilterExpression"}
	comparedByCode  = []string{uncertainKey, "validator", "collation", "partialFilterExpression", "viewOn", "pipeline"}
)

// backupNamespaceView is the type of a view, and backupAdminDatabase the database a restore does not drop.
const (
	backupNamespaceView = "view"
	backupAdminDatabase = "admin"
)

// backupContents is what PMM knows a backup holds.
type backupContents struct {
	Namespaces []backupNamespace `json:"namespaces"`
	// NamesCut says that some namespaces are not listed, and NamesOnly that no options and indexes are known.
	NamesCut  bool `json:"names_cut"`
	NamesOnly bool `json:"names_only"`
	// NotRead says that the names are the cluster's from after the backup, and may not be those at its last write.
	NotRead bool `json:"not_read"`
	// FromCluster says that the names are the cluster's at the backup's last write, not read from the backup's files.
	FromCluster bool `json:"from_cluster"`
	// DDL is the warning that collections or indexes were changed while the backup ran, or that this is not known.
	DDL string `json:"ddl"`
	// ChangesAfter are the codes of what may have changed between the backup and its record, so that a difference of that
	// kind may come from the record.
	ChangesAfter []string `json:"changes_after"`
	// Users and Roles are nil when they were not recorded.
	Users *[]string `json:"users"`
	Roles *[]string `json:"roles"`
	// During names the namespaces that came or went while the backup ran, nil when that is not known.
	During *namespacesDuring `json:"during"`
}

// namespacesDuring are the namespaces that came or went while a backup ran, which a restore replays.
type namespacesDuring struct {
	// Created are not among those the backup's files hold, and a restore brings them back.
	Created []string `json:"created"`
	// Removed are among them, and a restore does not leave them.
	Removed []string `json:"removed"`
	// Unsettled may be either.
	Unsettled []string `json:"unsettled"`
}

// restored returns by name the namespaces a restore is to leave; of one created while the backup ran only the name is known.
func (b backupContents) restored() map[string]backupNamespace {
	if b.During == nil {
		return namespacesByName(b.Namespaces)
	}
	byName := make(map[string]backupNamespace, len(b.Namespaces)+len(b.During.Created))
	for _, name := range b.During.Created {
		byName[name] = backupNamespace{Namespace: name}
	}
	maps.Copy(byName, namespacesByName(b.Namespaces))
	for _, name := range slices.Concat(b.During.Removed, b.During.Unsettled) {
		delete(byName, name)
	}
	return byName
}

// clusterInventory is what the cluster_inventory host step read from a replica set's primary.
type clusterInventory struct {
	Member         string `json:"member"`
	ReplicaSet     string `json:"replica_set"`
	ReadStartedAt  int64  `json:"read_started_at"`
	ReadEndedAt    int64  `json:"read_ended_at"`
	MongodbVersion string `json:"mongodb_version"`
	FCV            string `json:"fcv"`
	// FCVTarget is the version a change in progress or one that stopped halfway leads to, which may be FCV itself.
	FCVTarget *string `json:"fcv_target"`

	Databases           []inventoryDatabase `json:"databases"`
	DatabaseCount       int32               `json:"database_count"`
	DatabasesTruncated  bool                `json:"databases_truncated"`
	Namespaces          []backupNamespace   `json:"namespaces"`
	NamespaceCount      int32               `json:"namespace_count"`
	IndexCount          int32               `json:"index_count"`
	NamespacesTruncated bool                `json:"namespaces_truncated"`
	Truncated           bool                `json:"truncated"`
	// ChangedDuringRead counts the namespaces that came or went during the read, one of which the list may miss.
	ChangedDuringRead int32    `json:"changed_during_read"`
	Users             []string `json:"users"`
	UsersTruncated    bool     `json:"users_truncated"`
	Roles             []string `json:"roles"`
	RolesTruncated    bool     `json:"roles_truncated"`

	Clients           []inventoryClient `json:"clients"`
	ClientsTruncated  bool              `json:"clients_truncated"`
	ClientConnections int32             `json:"client_connections"`
	Members           []inventoryMember `json:"members"`
	LastWrite         *int64            `json:"last_write"`
}

// readable reports whether a reading has every list a comparison counts on; a list that is absent is not an empty one.
func (i *clusterInventory) readable() bool {
	return i != nil && i.ReplicaSet != "" && i.Databases != nil && i.Namespaces != nil && i.Users != nil && i.Roles != nil &&
		i.Members != nil
}

// inventoryDatabase is one database of a cluster and its size on disk, when that is known.
type inventoryDatabase struct {
	Name string `json:"name"`
	Size *int64 `json:"size"`
}

// inventoryClient is the connections one application holds as one user; both names are what the client gave.
type inventoryClient struct {
	Application string `json:"application"`
	User        string `json:"user"`
	Connections int32  `json:"connections"`
	Active      int32  `json:"active"`
	NameCut     bool   `json:"name_cut"`
}

// inventoryMember is a replica set's member as its primary sees it.
type inventoryMember struct {
	Host    string `json:"host"`
	State   string `json:"state"`
	Arbiter bool   `json:"arbiter"`
	Healthy bool   `json:"healthy"`
}

// backupComparison is how a cluster differs from a backup, and what of the two was not compared.
type backupComparison struct {
	// DatabasesDropped are the databases a restore of the backup drops, whether the backup holds them or not.
	DatabasesDropped     []string `json:"databases_dropped"`
	DatabasesNotInBackup []string `json:"databases_not_in_backup"`
	// NamespacesMissing are in the backup only, NamespacesExtra in the cluster only, and NamespacesKept in the cluster's
	// admin database only, which a restore does not drop.
	NamespacesMissing []string              `json:"namespaces_missing"`
	NamespacesExtra   []string              `json:"namespaces_extra"`
	NamespacesKept    []string              `json:"namespaces_kept"`
	OptionsDiffer     []namespaceDifference `json:"options_differ"`
	IndexesMissing    []namespaceIndex      `json:"indexes_missing"`
	IndexesExtra      []namespaceIndex      `json:"indexes_extra"`
	IndexesDiffer     []namespaceIndex      `json:"indexes_differ"`
	// UsersRemoved and RolesRemoved are in the cluster only, UsersReturning and RolesReturning in the backup only.
	UsersRemoved   []string      `json:"users_removed"`
	UsersReturning []string      `json:"users_returning"`
	RolesRemoved   []string      `json:"roles_removed"`
	RolesReturning []string      `json:"roles_returning"`
	NotCompared    []notCompared `json:"not_compared"`
}

// notCompared is something a comparison left open, and the namespaces and indexes it left open for when those are known.
type notCompared struct {
	Code  string           `json:"code"`
	Names []namespaceIndex `json:"names,omitempty"`
}

// comparisonResult is what a comparison says in one word.
type comparisonResult int

const (
	// Something a restore changes differs.
	comparisonDiffers comparisonResult = iota
	// Nothing compared differs, but a part of either side was not known.
	comparisonIncomplete
	// Nothing PMM compares differs, which says nothing of what it never compares.
	comparisonMatchesCompared
)

// namespaceDifference names the options in which a namespace differs.
type namespaceDifference struct {
	Namespace string   `json:"namespace"`
	Fields    []string `json:"fields"`
}

// namespaceIndex is a namespace or one of its indexes and, when both sides have it, the properties that differ or were
// not compared.
type namespaceIndex struct {
	Namespace string   `json:"namespace"`
	Index     string   `json:"index,omitempty"`
	Fields    []string `json:"fields,omitempty"`
}

// databasesCut reports whether the cluster has databases that the inventory does not list.
func (i *clusterInventory) databasesCut() bool {
	return i.DatabasesTruncated || len(i.Databases) < int(i.DatabaseCount)
}

// compareWithBackup returns how a cluster differs from a backup, nil when PMM knows nothing of what it holds; a name one
// side does not list counts as absent there only when that side's list is complete.
func compareWithBackup(backup *backupContents, cluster clusterInventory) backupComparison {
	out := backupComparison{}
	for _, database := range cluster.Databases {
		out.DatabasesDropped = append(out.DatabasesDropped, database.Name)
	}
	if cluster.databasesCut() {
		out.skip(compareDatabasesCut)
	}
	if backup == nil {
		out.skip(compareBackupUnknown)
		out.skip(compareAccountDetails)
		return out
	}
	switch {
	case backup.NotRead:
		out.skip(compareBackupNotRead)
	case backup.FromCluster:
		out.skip(compareNamesFromCluster)
	case backup.During == nil:
		out.skip(compareDuringUnknown)
	}
	if backup.DDL != "" {
		out.skip(backup.DDL)
	}
	for _, code := range backup.ChangesAfter {
		out.skip(code)
	}
	out.compareNamespaces(*backup, cluster)
	out.UsersRemoved, out.UsersReturning = out.compareNames(backup.Users, cluster.Users, cluster.UsersTruncated,
		compareUsersNotRecorded, compareClusterUsersCut)
	out.RolesRemoved, out.RolesReturning = out.compareNames(backup.Roles, cluster.Roles, cluster.RolesTruncated,
		compareRolesNotRecorded, compareClusterRolesCut)
	out.skip(compareAccountDetails)
	return out
}

// differs reports whether the comparison found a difference that a restore of the backup would undo.
func (c *backupComparison) differs() bool {
	return len(c.DatabasesNotInBackup)+len(c.NamespacesMissing)+len(c.NamespacesExtra)+len(c.OptionsDiffer)+
		len(c.IndexesMissing)+len(c.IndexesExtra)+len(c.IndexesDiffer)+
		len(c.UsersRemoved)+len(c.UsersReturning)+len(c.RolesRemoved)+len(c.RolesReturning) > 0
}

// unexplained returns the differences that are left when each code of what PMM is not sure of explains only its own kind; a
// namespace the cluster lacks is explained only when the names were not the backup's.
func (c *backupComparison) unexplained() backupComparison {
	has := func(codes ...string) bool {
		return slices.ContainsFunc(c.NotCompared, func(n notCompared) bool { return slices.Contains(codes, n.Code) })
	}
	if has(compareBackupNotRead) {
		return backupComparison{}
	}
	left := *c
	structure, ddl := has(compareStructureChanged, compareStructureUnknown), has(compareDDLDuringBackup, compareDDLUnknown)
	if structure || (ddl && has(compareDuringUnknown)) {
		left.DatabasesNotInBackup, left.NamespacesExtra = nil, nil
	}
	if structure || ddl {
		left.OptionsDiffer, left.IndexesMissing, left.IndexesExtra, left.IndexesDiffer = nil, nil, nil, nil
	}
	if has(compareAccountsChanged, compareAccountsUnknown) {
		left.UsersRemoved, left.UsersReturning, left.RolesRemoved, left.RolesReturning = nil, nil, nil, nil
	}
	return left
}

// result says whether the cluster is what a restore of the backup makes of it, as far as PMM can tell; what a restore
// leaves as it is does not count.
func (c *backupComparison) result() comparisonResult {
	switch {
	case c.differs():
		return comparisonDiffers
	case slices.ContainsFunc(c.NotCompared, notCompared.unknown):
		return comparisonIncomplete
	}
	return comparisonMatchesCompared
}

// unknown reports whether a part of the backup or the cluster was not known, rather than of a kind PMM never compares.
func (n notCompared) unknown() bool {
	return !slices.Contains(compareNeverCodes, n.Code)
}

// skip records that something was not compared, and for which namespace or index.
func (c *backupComparison) skip(code string, names ...namespaceIndex) {
	i := slices.IndexFunc(c.NotCompared, func(n notCompared) bool { return n.Code == code })
	if i < 0 {
		c.NotCompared = append(c.NotCompared, notCompared{Code: code, Names: names})
		return
	}
	c.NotCompared[i].Names = append(c.NotCompared[i].Names, names...)
}

// compareNamespaces compares the names of the namespaces, then the options and indexes of those both sides have.
func (c *backupComparison) compareNamespaces(backup backupContents, cluster clusterInventory) {
	held, live := backup.restored(), namespacesByName(cluster.Namespaces)
	var unsettled []string
	if backup.During != nil {
		unsettled = backup.During.Unsettled
	}
	for _, name := range unsettled {
		delete(live, name)
		c.skip(compareUnsettled, namespaceIndex{Namespace: name})
	}
	clusterCut := cluster.NamespacesTruncated || len(cluster.Namespaces) < int(cluster.NamespaceCount)
	if backup.NamesCut {
		c.skip(compareBackupNamesCut)
	} else {
		c.findExtra(held, live, unsettled, cluster.Databases)
	}
	if cluster.ChangedDuringRead > 0 {
		c.skip(compareClusterChanged)
	}
	if clusterCut {
		c.skip(compareClusterNamesCut)
	}
	if !clusterCut && cluster.ChangedDuringRead == 0 {
		for _, name := range slices.Sorted(maps.Keys(held)) {
			if _, ok := live[name]; !ok {
				c.NamespacesMissing = append(c.NamespacesMissing, name)
			}
		}
	}
	if backup.NamesOnly || cluster.Truncated {
		c.skip(compareOptionsAndIndexes)
		return
	}
	for _, name := range slices.Sorted(maps.Keys(held)) {
		now, ok := live[name]
		if !ok {
			continue
		}
		if !held[name].described() || !now.described() {
			c.skip(compareSomeOptions, namespaceIndex{Namespace: name})
			continue
		}
		c.compareNamespace(held[name], now)
	}
}

// findExtra lists the databases and namespaces a restore does not leave, by a complete list; an unsettled namespace says
// nothing of its database.
func (c *backupComparison) findExtra(held, live map[string]backupNamespace, unsettled []string, databases []inventoryDatabase) {
	inBackup := make(map[string]bool, len(held))
	for name := range held {
		inBackup[namespaceDatabase(name)] = true
	}
	for _, name := range unsettled {
		inBackup[namespaceDatabase(name)] = true
	}
	for _, database := range databases {
		if !inBackup[database.Name] {
			c.DatabasesNotInBackup = append(c.DatabasesNotInBackup, database.Name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(live)) {
		if _, ok := held[name]; ok {
			continue
		}
		if namespaceDatabase(name) == backupAdminDatabase {
			c.NamespacesKept = append(c.NamespacesKept, name)
			continue
		}
		c.NamespacesExtra = append(c.NamespacesExtra, name)
	}
}

// compareNamespace compares the type, the options and the indexes of a namespace both sides describe; of one whose type
// differs nothing else is comparable.
func (c *backupComparison) compareNamespace(held, now backupNamespace) {
	if held.Type != now.Type {
		c.OptionsDiffer = append(c.OptionsDiffer, namespaceDifference{Namespace: held.Namespace, Fields: []string{"type"}})
		return
	}
	others := c.compareOthers(held.Options.OtherOptions, now.Options.OtherOptions, namespaceIndex{Namespace: held.Namespace})
	fields := append(optionsDifferences(*held.Options, *now.Options), others...)
	if len(fields) > 0 {
		c.OptionsDiffer = append(c.OptionsDiffer, namespaceDifference{Namespace: held.Namespace, Fields: fields})
	}
	if held.Type == backupNamespaceView {
		c.skip(compareViews, namespaceIndex{Namespace: held.Namespace})
	}
	if held.Options.HasValidator && now.Options.HasValidator {
		c.skip(compareValidators, namespaceIndex{Namespace: held.Namespace})
	}
	if held.Options.HasCollation && now.Options.HasCollation {
		c.skip(compareCollations, namespaceIndex{Namespace: held.Namespace})
	}
	c.compareIndexes(held, now)
}

// compareIndexes compares the indexes of a namespace by name.
func (c *backupComparison) compareIndexes(held, now backupNamespace) {
	was, is := indexesByName(held.Indexes), indexesByName(now.Indexes)
	for _, name := range slices.Sorted(maps.Keys(was)) {
		index, ok := is[name]
		if !ok {
			c.IndexesMissing = append(c.IndexesMissing, namespaceIndex{Namespace: held.Namespace, Index: name})
			continue
		}
		others := c.compareOthers(was[name].OtherOptions, index.OtherOptions, namespaceIndex{Namespace: held.Namespace, Index: name})
		fields := append(indexDifferences(was[name], index), others...)
		if len(fields) > 0 {
			c.IndexesDiffer = append(c.IndexesDiffer, namespaceIndex{Namespace: held.Namespace, Index: name, Fields: fields})
		}
		if keyUncertain(was[name]) || keyUncertain(index) {
			c.skip(compareKeyOrder, namespaceIndex{Namespace: held.Namespace, Index: name})
		}
		if was[name].Partial && index.Partial {
			c.skip(comparePartialFilters, namespaceIndex{Namespace: held.Namespace, Index: name})
		}
		if indexHasCollation(was[name]) && indexHasCollation(index) {
			c.skip(compareCollations, namespaceIndex{Namespace: held.Namespace, Index: name})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(is)) {
		if _, ok := was[name]; !ok {
			c.IndexesExtra = append(c.IndexesExtra, namespaceIndex{Namespace: held.Namespace, Index: name})
		}
	}
}

// compareOthers returns the options only one side sets, and records those both set, whose values are not known.
func (c *backupComparison) compareOthers(was, is *[]string, of namespaceIndex) []string {
	if was == nil || is == nil {
		c.skip(compareOtherNotRecorded, of)
		return nil
	}
	differ := append(missingNames(*was, *is), missingNames(*is, *was)...)
	slices.Sort(differ)
	for _, option := range *was {
		if slices.Contains(*is, option) && !slices.Contains(comparedByCode, option) {
			of.Fields = append(of.Fields, option)
		}
	}
	if len(of.Fields) > 0 {
		c.skip(compareOtherOptions, of)
	}
	return slices.DeleteFunc(differ, func(option string) bool { return slices.Contains(comparedByField, option) })
}

// compareNames returns the names of users or roles only the cluster has and those only the backup has, by a record that is
// complete whenever there is one.
func (c *backupComparison) compareNames(
	recorded *[]string, live []string, liveCut bool, notRecorded, cut string,
) ([]string, []string) {
	if recorded == nil {
		c.skip(notRecorded)
		return nil, nil
	}
	removed := missingNames(live, *recorded)
	if liveCut {
		c.skip(cut)
		return removed, nil
	}
	return removed, missingNames(*recorded, live)
}

// missingNames returns the names of a list that another lacks, sorted.
func missingNames(names, from []string) []string {
	have := make(map[string]bool, len(from))
	for _, name := range from {
		have[name] = true
	}
	var missing []string
	for _, name := range names {
		if !have[name] {
			missing = append(missing, name)
		}
	}
	slices.Sort(missing)
	return missing
}

// optionsDifferences names the options in which two collections differ.
func optionsDifferences(was, is backupOptions) []string {
	return differentFields([]comparedField{
		{"timeseries", was.Timeseries, is.Timeseries},
		{"expire_after_seconds", was.ExpireAfterSeconds, is.ExpireAfterSeconds},
		{"capped", was.Capped, is.Capped},
		{"clustered", was.Clustered, is.Clustered},
		{"validator", was.HasValidator, is.HasValidator},
		{"collation", was.HasCollation, is.HasCollation},
	})
}

// indexDifferences names the properties in which two indexes of one name differ; the order of a key's fields counts.
func indexDifferences(was, is backupIndex) []string {
	return differentFields([]comparedField{
		{"key", append([]backupIndexField{}, was.Key...), append([]backupIndexField{}, is.Key...)},
		{"unique", was.Unique, is.Unique},
		{"sparse", was.Sparse, is.Sparse},
		{"hidden", was.Hidden, is.Hidden},
		{"partial", was.Partial, is.Partial},
		{"partial_filter_fields", slices.Sorted(slices.Values(was.PartialFilterFields)), slices.Sorted(slices.Values(is.PartialFilterFields))},
		{"expire_after_seconds", was.ExpireAfterSeconds, is.ExpireAfterSeconds},
		{"collation", indexHasCollation(was), indexHasCollation(is)},
	})
}

// comparedField is one named property on both sides.
type comparedField struct {
	name    string
	was, is any
}

// differentFields returns the names of the properties whose two values are not the same.
func differentFields(fields []comparedField) []string {
	var differ []string
	for _, field := range fields {
		if !reflect.DeepEqual(field.was, field.is) {
			differ = append(differ, field.name)
		}
	}
	return differ
}

// described reports whether a record or a reading has a namespace's options and each index with its key; a list that is
// absent is not an empty one.
func (n backupNamespace) described() bool {
	if n.Type == "" || n.Options == nil {
		return false
	}
	return n.Type == backupNamespaceView ||
		(n.Indexes != nil && !slices.ContainsFunc(n.Indexes, func(index backupIndex) bool { return len(index.Key) == 0 }))
}

// keyUncertain reports whether the fields of an index's key may be in another order than shown.
func keyUncertain(index backupIndex) bool {
	return index.OtherOptions != nil && slices.Contains(*index.OtherOptions, uncertainKey)
}

// indexHasCollation reports whether an index has a collation, which a record says and a host step describes.
func indexHasCollation(index backupIndex) bool {
	return index.HasCollation || index.Collation != nil
}

// namespacesByName indexes namespaces by name.
func namespacesByName(namespaces []backupNamespace) map[string]backupNamespace {
	byName := make(map[string]backupNamespace, len(namespaces))
	for _, namespace := range namespaces {
		byName[namespace.Namespace] = namespace
	}
	return byName
}

// indexesByName indexes a namespace's indexes by name.
func indexesByName(indexes []backupIndex) map[string]backupIndex {
	byName := make(map[string]backupIndex, len(indexes))
	for _, index := range indexes {
		byName[index.Name] = index
	}
	return byName
}

// namespaceDatabase returns the database of a namespace, whose name holds no dot while a collection's may.
func namespaceDatabase(namespace string) string {
	database, _, _ := strings.Cut(namespace, ".")
	return database
}
