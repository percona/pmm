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
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// comparedNamespaces is a set of namespaces as both a manifest and an inventory describe them.
const comparedNamespaces = `[
	{"ns": "admin.notes", "type": "collection", "options": {"other_options": [], "capped": false}, "indexes": [{"name": "_id_", "other_options": [], "key": [{"field": "_id", "order": 1}]}]},
	{"ns": "shop.metrics", "type": "timeseries", "options": {"other_options": [], "timeseries": {"time_field": "ts", "meta_field": "host",
		"granularity": "seconds", "bucket_max_span_seconds": 3600}, "expire_after_seconds": 86400}, "indexes": []},
	{"ns": "shop.orders", "type": "collection", "options": {"other_options": [], "capped": false}, "indexes": [
		{"name": "_id_", "other_options": [], "key": [{"field": "_id", "order": 1}]},
		{"name": "customer_1_at_-1", "other_options": [], "key": [{"field": "customer", "order": 1}, {"field": "at", "order": -1}]}]},
	{"ns": "zażółć.a.b.c", "type": "collection", "options": {"other_options": [], "capped": false}, "indexes": [{"name": "loc", "other_options": [], "key": [{"field": "loc", "order": "2dsphere"}]}]}
]`

func decodeNamespaces(t *testing.T, text string) []backupNamespace {
	t.Helper()
	var namespaces []backupNamespace
	require.NoError(t, json.Unmarshal([]byte(text), &namespaces))
	return namespaces
}

// comparedPair returns a backup and the cluster it was taken from, unchanged since.
func comparedPair(t *testing.T) (*backupContents, *clusterInventory) {
	t.Helper()
	backup := &backupContents{
		Namespaces: decodeNamespaces(t, comparedNamespaces),
		Users:      &[]string{"admin.pmm", "shop.app.rw"}, Roles: &[]string{"shop.clerk"}, During: &namespacesDuring{},
	}
	cluster := &clusterInventory{
		Databases:     []inventoryDatabase{{Name: "shop"}, {Name: "zażółć"}},
		DatabaseCount: 2, Namespaces: decodeNamespaces(t, comparedNamespaces), NamespaceCount: 4,
		Users: []string{"admin.pmm", "shop.app.rw"}, Roles: []string{"shop.clerk"},
	}
	return backup, cluster
}

// orders returns the namespace the tests change.
func orders(t *testing.T, namespaces []backupNamespace) *backupNamespace {
	t.Helper()
	i := slices.IndexFunc(namespaces, func(ns backupNamespace) bool { return ns.Namespace == "shop.orders" })
	require.GreaterOrEqual(t, i, 0)
	return &namespaces[i]
}

// open returns what a comparison left open for everything.
func open(codes ...string) []notCompared {
	out := make([]notCompared, 0, len(codes))
	for _, code := range codes {
		out = append(out, notCompared{Code: code})
	}
	return out
}

// openForOrders returns what a comparison left open for the namespace the tests change.
func openForOrders(code string) []notCompared {
	return []notCompared{{Code: code, Names: []namespaceIndex{{Namespace: "shop.orders"}}}}
}

func TestCompareWithBackup(t *testing.T) {
	dropped := []string{"shop", "zażółć"}

	t.Run("an unchanged cluster is equal, and all its databases are dropped", func(t *testing.T) {
		backup, cluster := comparedPair(t)
		result := compareWithBackup(backup, *cluster)
		assert.Equal(t, backupComparison{DatabasesDropped: dropped, NotCompared: open("account_details")}, result)
		assert.Equal(t, comparisonMatchesCompared, result.result())
	})

	t.Run("the order of the lists does not count", func(t *testing.T) {
		backup, cluster := comparedPair(t)
		slices.Reverse(cluster.Namespaces)
		slices.Reverse(cluster.Users)
		slices.Reverse(orders(t, cluster.Namespaces).Indexes)
		result := compareWithBackup(backup, *cluster)
		assert.Equal(t, comparisonMatchesCompared, result.result())
	})

	t.Run("an empty backup and an empty cluster are equal", func(t *testing.T) {
		result := compareWithBackup(&backupContents{Users: &[]string{}, Roles: &[]string{}, During: &namespacesDuring{}}, clusterInventory{})
		assert.Equal(t, backupComparison{NotCompared: open("account_details")}, result)
		assert.Equal(t, comparisonMatchesCompared, result.result())
	})

	view := func(ns string) backupNamespace {
		return backupNamespace{Namespace: ns, Type: "view", Options: &backupOptions{OtherOptions: &[]string{"pipeline", "viewOn"}}}
	}
	addDatabase := func(cluster *clusterInventory, name, ns string) {
		cluster.Databases, cluster.DatabaseCount = append(cluster.Databases, inventoryDatabase{Name: name}), cluster.DatabaseCount+1
		cluster.Namespaces, cluster.NamespaceCount = append(cluster.Namespaces, view(ns)), cluster.NamespaceCount+1
	}
	unsettled := []notCompared{{Code: "namespaces_unsettled", Names: []namespaceIndex{{Namespace: "edge.a"}}}}
	for name, tc := range map[string]struct {
		change func(backup *backupContents, cluster *clusterInventory)
		want   backupComparison
		// differs says that a restore would change what was found.
		differs bool
		result  comparisonResult
	}{
		"a database and its collections made since the backup are gone after a restore": {
			change: func(_ *backupContents, cluster *clusterInventory) {
				cluster.Databases = append(cluster.Databases, inventoryDatabase{Name: "late"})
				cluster.DatabaseCount++
				cluster.Namespaces = append(cluster.Namespaces, view("late.docs"))
				cluster.NamespaceCount++
			},
			want: backupComparison{
				DatabasesDropped: append(slices.Clone(dropped), "late"), DatabasesNotInBackup: []string{"late"}, NamespacesExtra: []string{"late.docs"},
			},
			differs: true,
		},
		"a database the namespaces do not know yet counts": {
			change: func(_ *backupContents, cluster *clusterInventory) {
				cluster.Databases = append(cluster.Databases, inventoryDatabase{Name: "new"})
				cluster.DatabaseCount++
			},
			want: backupComparison{DatabasesDropped: append(slices.Clone(dropped), "new"), DatabasesNotInBackup: []string{"new"}}, differs: true,
		},
		"database names compare by case and whole": {
			change: func(backup *backupContents, _ *clusterInventory) {
				backup.Namespaces = slices.DeleteFunc(backup.Namespaces, func(ns backupNamespace) bool { return ns.Namespace != "admin.notes" })
				backup.Namespaces = append(backup.Namespaces, view("Shop.x"), view("shopping.x"), view("zażółć2.x"))
			},
			want: backupComparison{
				DatabasesDropped: dropped, DatabasesNotInBackup: dropped,
				NamespacesMissing: []string{"Shop.x", "shopping.x", "zażółć2.x"},
				NamespacesExtra:   []string{"shop.metrics", "shop.orders", "zażółć.a.b.c"},
			},
			differs: true,
		},
		"a renamed collection is missing by its old name and extra by its new one": {
			change: func(_ *backupContents, cluster *clusterInventory) {
				for i := range cluster.Namespaces {
					if cluster.Namespaces[i].Namespace == "zażółć.a.b.c" {
						cluster.Namespaces[i].Namespace = "zażółć.a.b"
					}
				}
			},
			want: backupComparison{
				DatabasesDropped: dropped, NamespacesMissing: []string{"zażółć.a.b.c"}, NamespacesExtra: []string{"zażółć.a.b"},
			},
			differs: true,
		},
		"a collection of the admin database that the backup lacks stays": {
			change: func(_ *backupContents, cluster *clusterInventory) {
				cluster.Namespaces = append(cluster.Namespaces, view("admin.late"))
				cluster.NamespaceCount++
			},
			want:   backupComparison{DatabasesDropped: dropped, NamespacesKept: []string{"admin.late"}},
			result: comparisonMatchesCompared,
		},
		"a dropped database comes back": {
			change: func(_ *backupContents, cluster *clusterInventory) {
				cluster.Databases, cluster.DatabaseCount = cluster.Databases[:1], 1
				cluster.Namespaces, cluster.NamespaceCount = cluster.Namespaces[:3], 3
			},
			want: backupComparison{DatabasesDropped: []string{"shop"}, NamespacesMissing: []string{"zażółć.a.b.c"}}, differs: true,
		},
		"users and roles are compared by name": {
			change: func(backup *backupContents, cluster *clusterInventory) {
				backup.Users, backup.Roles = &[]string{"admin.pmm", "shop.app.rw"}, &[]string{"shop.old"}
				cluster.Users, cluster.Roles = []string{"admin.pmm", "admin.late"}, []string{"shop.clerk"}
			},
			want: backupComparison{
				DatabasesDropped: dropped, UsersRemoved: []string{"admin.late"}, UsersReturning: []string{"shop.app.rw"},
				RolesRemoved: []string{"shop.clerk"}, RolesReturning: []string{"shop.old"},
			},
			differs: true,
		},
		"a backup taken with no users recorded says so": {
			change: func(backup *backupContents, _ *clusterInventory) { backup.Users, backup.Roles = nil, nil },
			want:   backupComparison{DatabasesDropped: dropped, NotCompared: open("users_not_recorded", "roles_not_recorded")},
			result: comparisonIncomplete,
		},
		"a cut list of the cluster's users proves none returning": {
			change: func(_ *backupContents, cluster *clusterInventory) {
				cluster.Users, cluster.UsersTruncated = []string{"admin.late"}, true
				cluster.Roles, cluster.RolesTruncated = []string{"shop.late"}, true
			},
			want: backupComparison{
				DatabasesDropped: dropped, UsersRemoved: []string{"admin.late"}, RolesRemoved: []string{"shop.late"},
				NotCompared: open("cluster_users_cut", "cluster_roles_cut"),
			},
			differs: true,
		},
		"a cut list of the backup's namespaces proves none extra": {
			change: func(backup *backupContents, _ *clusterInventory) {
				backup.Namespaces, backup.NamesCut, backup.NamesOnly = append(backup.Namespaces[:1:1], view("shop.gone")), true, true
			},
			want: backupComparison{
				DatabasesDropped: dropped, NamespacesMissing: []string{"shop.gone"},
				NotCompared: open("backup_namespaces_cut", "options_and_indexes"),
			},
			differs: true,
		},
		"a cut list of the cluster's namespaces proves none missing": {
			change: func(_ *backupContents, cluster *clusterInventory) {
				cluster.Namespaces, cluster.NamespacesTruncated, cluster.Truncated = []backupNamespace{view("shop.late")}, true, true
			},
			want: backupComparison{
				DatabasesDropped: dropped, NamespacesExtra: []string{"shop.late"},
				NotCompared: open("cluster_namespaces_cut", "options_and_indexes"),
			},
			differs: true,
		},
		"a count above the listed namespaces is a cut list": {
			change: func(_ *backupContents, cluster *clusterInventory) {
				cluster.NamespaceCount, cluster.DatabaseCount = 9, 9
			},
			want: backupComparison{
				DatabasesDropped: dropped, NotCompared: open("cluster_databases_cut", "cluster_namespaces_cut"),
			},
			result: comparisonIncomplete,
		},
		"a cluster that changed during the read proves nothing missing": {
			change: func(_ *backupContents, cluster *clusterInventory) {
				cluster.ChangedDuringRead = 2
				cluster.Namespaces, cluster.NamespaceCount = cluster.Namespaces[:3], 3
			},
			want: backupComparison{DatabasesDropped: dropped, NotCompared: open("cluster_changed_during_read")}, result: comparisonIncomplete,
		},
		"a backup during which collections changed may hold others than its record": {
			change: func(backup *backupContents, _ *clusterInventory) { backup.DDL = "ddl_during_backup" },
			want:   backupComparison{DatabasesDropped: dropped, NotCompared: open("ddl_during_backup")}, result: comparisonIncomplete,
		},
		"changes after the backup stay beside a difference they may explain": {
			change: func(backup *backupContents, cluster *clusterInventory) {
				backup.ChangesAfter = []string{"structure_changes_after"}
				cluster.Namespaces[2].Indexes = cluster.Namespaces[2].Indexes[:1]
			},
			want: backupComparison{
				DatabasesDropped: dropped, NotCompared: open("structure_changes_after"),
				IndexesMissing: []namespaceIndex{{Namespace: "shop.orders", Index: "customer_1_at_-1"}},
			},
			differs: true,
		},
		"a cut list of the databases is said": {
			change: func(_ *backupContents, cluster *clusterInventory) { cluster.DatabasesTruncated = true },
			want:   backupComparison{DatabasesDropped: dropped, NotCompared: open("cluster_databases_cut")},
			result: comparisonIncomplete,
		},
		"with options left out on the backup's side only names are compared": {
			change: func(backup *backupContents, cluster *clusterInventory) {
				backup.NamesOnly = true
				cluster.Namespaces[2].Options.Capped = true
				cluster.Namespaces[2].Indexes = nil
			},
			want:   backupComparison{DatabasesDropped: dropped, NotCompared: open("options_and_indexes")},
			result: comparisonIncomplete,
		},
		"with options left out on the cluster's side only names are compared": {
			change: func(_ *backupContents, cluster *clusterInventory) {
				cluster.Truncated = true
				for i := range cluster.Namespaces {
					cluster.Namespaces[i].Options, cluster.Namespaces[i].Indexes = nil, nil
				}
			},
			want:   backupComparison{DatabasesDropped: dropped, NotCompared: open("options_and_indexes")},
			result: comparisonIncomplete,
		},
		"a namespace the backup's record has no details of is named": {
			change: func(backup *backupContents, _ *clusterInventory) {
				backup.Namespaces[2] = backupNamespace{Namespace: "shop.orders"}
			},
			want: backupComparison{
				DatabasesDropped: dropped, NotCompared: openForOrders("some_options_and_indexes"),
			},
			result: comparisonIncomplete,
		},
		"a namespace whose indexes are absent is not one without indexes": {
			change: func(_ *backupContents, cluster *clusterInventory) { cluster.Namespaces[1].Indexes = nil },
			want: backupComparison{DatabasesDropped: dropped, NotCompared: []notCompared{
				{Code: "some_options_and_indexes", Names: []namespaceIndex{{Namespace: "shop.metrics"}}},
			}},
			result: comparisonIncomplete,
		},
		"an index without its key is not compared": {
			change: func(backup *backupContents, _ *clusterInventory) { backup.Namespaces[2].Indexes[1].Key = nil },
			want:   backupComparison{DatabasesDropped: dropped, NotCompared: openForOrders("some_options_and_indexes")},
			result: comparisonIncomplete,
		},
		"a key whose order is not certain is never equal": {
			change: func(backup *backupContents, cluster *clusterInventory) {
				for _, namespaces := range [][]backupNamespace{backup.Namespaces, cluster.Namespaces} {
					namespaces[2].Indexes[1].OtherOptions = &[]string{"key"}
				}
			},
			want: backupComparison{DatabasesDropped: dropped, NotCompared: []notCompared{
				{Code: "index_key_order", Names: []namespaceIndex{{Namespace: "shop.orders", Index: "customer_1_at_-1"}}},
			}},
			result: comparisonIncomplete,
		},
		"names that come from the cluster are not the backup's": {
			change: func(backup *backupContents, _ *clusterInventory) { backup.NotRead = true },
			want:   backupComparison{DatabasesDropped: dropped, NotCompared: open("backup_not_read")},
			result: comparisonIncomplete,
		},
		"a collection that became a view differs in its type only": {
			change: func(_ *backupContents, cluster *clusterInventory) { cluster.Namespaces[2] = view("shop.orders") },
			want: backupComparison{
				DatabasesDropped: dropped, OptionsDiffer: []namespaceDifference{{Namespace: "shop.orders", Fields: []string{"type"}}},
			},
			differs: true,
		},
		"a view's definition is not compared": {
			change: func(backup *backupContents, cluster *clusterInventory) {
				backup.Namespaces[2], cluster.Namespaces[2] = view("shop.orders"), view("shop.orders")
			},
			want:   backupComparison{DatabasesDropped: dropped, NotCompared: openForOrders("view_definitions")},
			result: comparisonMatchesCompared,
		},
		"validators and collations are compared by presence only": {
			change: func(backup *backupContents, cluster *clusterInventory) {
				for _, options := range []*backupOptions{backup.Namespaces[2].Options, cluster.Namespaces[2].Options} {
					options.HasValidator, options.HasCollation, options.OtherOptions = true, true, &[]string{"collation", "validator"}
				}
			},
			want:   backupComparison{DatabasesDropped: dropped, NotCompared: append(openForOrders("validators"), openForOrders("collations")...)},
			result: comparisonMatchesCompared,
		},
		"options that are set but not described are named, not compared": {
			change: func(backup *backupContents, cluster *clusterInventory) {
				for _, namespaces := range [][]backupNamespace{backup.Namespaces, cluster.Namespaces} {
					namespaces[2].Options.Capped, namespaces[2].Options.OtherOptions = true, &[]string{"max", "size"}
					namespaces[2].Indexes[1].OtherOptions = &[]string{"weights"}
				}
			},
			want: backupComparison{DatabasesDropped: dropped, NotCompared: []notCompared{{Code: "other_options", Names: []namespaceIndex{
				{Namespace: "shop.orders", Fields: []string{"max", "size"}},
				{Namespace: "shop.orders", Index: "customer_1_at_-1", Fields: []string{"weights"}},
			}}}},
			result: comparisonMatchesCompared,
		},
		"an option only one side sets differs, whatever its value": {
			change: func(backup *backupContents, cluster *clusterInventory) {
				backup.Namespaces[2].Options.OtherOptions = &[]string{"storageEngine", "validationLevel"}
				cluster.Namespaces[2].Options.OtherOptions = &[]string{"changeStreamPreAndPostImages", "validationLevel"}
			},
			want: backupComparison{
				DatabasesDropped: dropped, OptionsDiffer: []namespaceDifference{
					{Namespace: "shop.orders", Fields: []string{"changeStreamPreAndPostImages", "storageEngine"}},
				},
				NotCompared: []notCompared{
					{Code: "other_options", Names: []namespaceIndex{{Namespace: "shop.orders", Fields: []string{"validationLevel"}}}},
				},
			},
			differs: true,
		},
		"a record without the names of such options says so": {
			change: func(backup *backupContents, _ *clusterInventory) {
				backup.Namespaces[2].Options.OtherOptions = nil
				backup.Namespaces[3].Indexes[0].OtherOptions = nil
			},
			want: backupComparison{DatabasesDropped: dropped, NotCompared: []notCompared{{Code: "other_options_not_recorded", Names: []namespaceIndex{
				{Namespace: "shop.orders"}, {Namespace: "zażółć.a.b.c", Index: "loc"},
			}}}},
			result: comparisonIncomplete,
		},
		"every option that differs is named": {
			change: func(_ *backupContents, cluster *clusterInventory) {
				cluster.Namespaces[2].Options = &backupOptions{
					ExpireAfterSeconds: new(int64(60)), Capped: true, Clustered: true, HasValidator: true, HasCollation: true,
					OtherOptions: &[]string{"clusteredIndex", "collation", "max", "size", "validator"},
				}
			},
			want: backupComparison{DatabasesDropped: dropped, OptionsDiffer: []namespaceDifference{
				{Namespace: "shop.orders", Fields: []string{"expire_after_seconds", "capped", "clustered", "validator", "collation", "max", "size"}},
			}},
			differs: true,
		},
		"a time series collection's buckets are compared": {
			change: func(_ *backupContents, cluster *clusterInventory) {
				cluster.Namespaces[1].Options.Timeseries.BucketMaxSpanSeconds = new(int64(86400))
				cluster.Namespaces[1].Options.ExpireAfterSeconds = nil
			},
			want: backupComparison{DatabasesDropped: dropped, OptionsDiffer: []namespaceDifference{
				{Namespace: "shop.metrics", Fields: []string{"timeseries", "expire_after_seconds"}},
			}},
			differs: true,
		},
		"a collection created while the backup ran belongs to it, and only its name is known": {
			change: func(backup *backupContents, cluster *clusterInventory) {
				backup.During = &namespacesDuring{Created: []string{"during.a"}}
				addDatabase(cluster, "during", "during.a")
			},
			want: backupComparison{
				DatabasesDropped: append(slices.Clone(dropped), "during"),
				NotCompared:      []notCompared{{Code: "some_options_and_indexes", Names: []namespaceIndex{{Namespace: "during.a"}}}},
			},
			result: comparisonIncomplete,
		},
		"a collection created while the backup ran that the cluster lost comes back": {
			change: func(backup *backupContents, _ *clusterInventory) {
				backup.During = &namespacesDuring{Created: []string{"during.a"}}
			},
			want:    backupComparison{DatabasesDropped: dropped, NamespacesMissing: []string{"during.a"}},
			differs: true,
		},
		"a collection dropped while the backup ran does not come back": {
			change: func(backup *backupContents, _ *clusterInventory) {
				backup.Namespaces = append(backup.Namespaces, view("old.a"))
				backup.During = &namespacesDuring{Removed: []string{"old.a"}}
			},
			want:   backupComparison{DatabasesDropped: dropped},
			result: comparisonMatchesCompared,
		},
		"a collection dropped while the backup ran that the cluster has again is dropped for good": {
			change: func(backup *backupContents, cluster *clusterInventory) {
				backup.Namespaces = append(backup.Namespaces, view("old.a"))
				backup.During = &namespacesDuring{Removed: []string{"old.a"}}
				addDatabase(cluster, "old", "old.a")
			},
			want: backupComparison{
				DatabasesDropped: append(slices.Clone(dropped), "old"), DatabasesNotInBackup: []string{"old"}, NamespacesExtra: []string{"old.a"},
			},
			differs: true,
		},
		"a rename while the backup ran": {
			change: func(backup *backupContents, cluster *clusterInventory) {
				backup.During = &namespacesDuring{Created: []string{"shop.sales"}, Removed: []string{"shop.orders"}}
				orders(t, cluster.Namespaces).Namespace = "shop.sales"
			},
			want: backupComparison{
				DatabasesDropped: dropped,
				NotCompared:      []notCompared{{Code: "some_options_and_indexes", Names: []namespaceIndex{{Namespace: "shop.sales"}}}},
			},
			result: comparisonIncomplete,
		},
		"an unsettled collection only the backup's files have is no difference": {
			change: func(backup *backupContents, _ *clusterInventory) {
				backup.Namespaces = append(backup.Namespaces, view("edge.a"))
				backup.During = &namespacesDuring{Unsettled: []string{"edge.a"}}
			},
			want:   backupComparison{DatabasesDropped: dropped, NotCompared: unsettled},
			result: comparisonIncomplete,
		},
		"an unsettled collection only the cluster has is no difference, nor is its database": {
			change: func(backup *backupContents, cluster *clusterInventory) {
				backup.During = &namespacesDuring{Unsettled: []string{"edge.a"}}
				addDatabase(cluster, "edge", "edge.a")
			},
			want:   backupComparison{DatabasesDropped: append(slices.Clone(dropped), "edge"), NotCompared: unsettled},
			result: comparisonIncomplete,
		},
		"an unsettled collection both sides have is not compared": {
			change: func(backup *backupContents, cluster *clusterInventory) {
				backup.Namespaces = append(backup.Namespaces, view("edge.a"))
				backup.During = &namespacesDuring{Unsettled: []string{"edge.a"}}
				addDatabase(cluster, "edge", "edge.a")
				cluster.Namespaces[len(cluster.Namespaces)-1].Type = "collection"
			},
			want:   backupComparison{DatabasesDropped: append(slices.Clone(dropped), "edge"), NotCompared: unsettled},
			result: comparisonIncomplete,
		},
		"dropped and new indexes": {
			change: func(_ *backupContents, cluster *clusterInventory) { cluster.Namespaces[2].Indexes[1].Name = "late_idx" },
			want: backupComparison{
				DatabasesDropped: dropped,
				IndexesMissing:   []namespaceIndex{{Namespace: "shop.orders", Index: "customer_1_at_-1"}},
				IndexesExtra:     []namespaceIndex{{Namespace: "shop.orders", Index: "late_idx"}},
			},
			differs: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			backup, cluster := comparedPair(t)
			tc.change(backup, cluster)
			result := compareWithBackup(backup, *cluster)
			tc.want.NotCompared = append(tc.want.NotCompared, open("account_details")...)
			assert.Equal(t, tc.want, result)
			assert.Equal(t, tc.differs, result.differs())
			want := tc.result
			if tc.differs {
				want = comparisonDiffers
			}
			assert.Equal(t, want, result.result())
		})
	}

	t.Run("a backup PMM has no record of leaves only what is dropped", func(t *testing.T) {
		_, cluster := comparedPair(t)
		result := compareWithBackup(nil, *cluster)
		assert.Equal(t, backupComparison{DatabasesDropped: dropped, NotCompared: open("backup_contents_unknown", "account_details")}, result)
		assert.Equal(t, comparisonIncomplete, result.result())
	})
}

func TestCompareIndexes(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(index *backupIndex)
		fields []string
	}{
		"the order of the key's fields": {func(index *backupIndex) { slices.Reverse(index.Key) }, []string{"key"}},
		"a direction":                   {func(index *backupIndex) { index.Key[1].Order = float64(1) }, []string{"key"}},
		"a type for a direction":        {func(index *backupIndex) { index.Key[1].Order = "hashed" }, []string{"key"}},
		"a field less":                  {func(index *backupIndex) { index.Key = index.Key[:1] }, []string{"key"}},
		"unique":                        {func(index *backupIndex) { index.Unique = true }, []string{"unique"}},
		"sparse":                        {func(index *backupIndex) { index.Sparse = true }, []string{"sparse"}},
		"hidden":                        {func(index *backupIndex) { index.Hidden = true }, []string{"hidden"}},
		"partial": {func(index *backupIndex) {
			index.Partial, index.PartialFilterFields = true, []string{"open"}
		}, []string{"partial", "partial_filter_fields"}},
		"an option that is not described":  {func(index *backupIndex) { index.OtherOptions = &[]string{"2dsphereIndexVersion"} }, []string{"2dsphereIndexVersion"}},
		"a TTL":                            {func(index *backupIndex) { index.ExpireAfterSeconds = new(int64(0)) }, []string{"expire_after_seconds"}},
		"a collation as a record has it":   {func(index *backupIndex) { index.HasCollation = true }, []string{"collation"}},
		"a collation as a host step sends": {func(index *backupIndex) { index.Collation = map[string]any{"locale": "pl"} }, []string{"collation"}},
	} {
		for _, side := range []string{"backup", "cluster"} {
			t.Run(name+" on the "+side, func(t *testing.T) {
				backup, cluster := comparedPair(t)
				changed := cluster.Namespaces
				if side == "backup" {
					changed = backup.Namespaces
				}
				tc.change(&orders(t, changed).Indexes[1])
				result := compareWithBackup(backup, *cluster)
				assert.Equal(t, backupComparison{
					DatabasesDropped: []string{"shop", "zażółć"},
					IndexesDiffer:    []namespaceIndex{{Namespace: "shop.orders", Index: "customer_1_at_-1", Fields: tc.fields}},
					NotCompared:      open("account_details"),
				}, result)
			})
		}
	}

	t.Run("the filter and the collation both have are not compared further", func(t *testing.T) {
		backup, cluster := comparedPair(t)
		was, is := &orders(t, backup.Namespaces).Indexes[1], &orders(t, cluster.Namespaces).Indexes[1]
		was.Partial, was.PartialFilterFields, was.HasCollation = true, []string{"open", "note"}, true
		is.Partial, is.PartialFilterFields, is.Collation = true, []string{"note", "open"}, map[string]any{"locale": "pl"}
		result := compareWithBackup(backup, *cluster)
		index := []namespaceIndex{{Namespace: "shop.orders", Index: "customer_1_at_-1"}}
		assert.Equal(t, []notCompared{{Code: "partial_filters", Names: index}, {Code: "collations", Names: index}, {Code: "account_details"}}, result.NotCompared)
		assert.Equal(t, comparisonMatchesCompared, result.result())
	})
}

func TestUnexplainedDifferences(t *testing.T) {
	index := []namespaceIndex{{Namespace: "shop.orders", Index: "a_1"}}
	differences := map[string]backupComparison{
		"databases":         {DatabasesNotInBackup: []string{"old"}},
		"missing namespace": {NamespacesMissing: []string{"shop.orders"}},
		"extra namespace":   {NamespacesExtra: []string{"shop.old"}},
		"options":           {OptionsDiffer: []namespaceDifference{{Namespace: "shop.orders", Fields: []string{"capped"}}}},
		"missing index":     {IndexesMissing: index},
		"extra index":       {IndexesExtra: index},
		"index":             {IndexesDiffer: index},
		"extra user":        {UsersRemoved: []string{"admin.a"}},
		"missing user":      {UsersReturning: []string{"admin.a"}},
		"extra role":        {RolesRemoved: []string{"admin.r"}},
		"missing role":      {RolesReturning: []string{"admin.r"}},
	}
	names := []string{"databases", "extra namespace"}
	details := []string{"options", "missing index", "extra index", "index"}
	accounts := []string{"extra user", "missing user", "extra role", "missing role"}
	structure := slices.Concat(names, details)
	for name, tc := range map[string]struct {
		codes    []string
		explains []string
	}{
		"nothing is uncertain":          {},
		"what is never compared":        {codes: compareNeverCodes},
		"structure_changes_after":       {codes: []string{compareStructureChanged}, explains: structure},
		"structure_changes_unknown":     {codes: []string{compareStructureUnknown}, explains: structure},
		"account_changes_after":         {codes: []string{compareAccountsChanged}, explains: accounts},
		"account_changes_unknown":       {codes: []string{compareAccountsUnknown}, explains: accounts},
		"ddl_during_backup":             {codes: []string{compareDDLDuringBackup}, explains: details},
		"ddl_unknown":                   {codes: []string{compareDDLUnknown}, explains: details},
		"namespaces_during_unknown":     {codes: []string{compareDuringUnknown}},
		"ddl_during_backup, no lists":   {codes: []string{compareDDLDuringBackup, compareDuringUnknown}, explains: structure},
		"ddl_unknown, no lists":         {codes: []string{compareDDLUnknown, compareDuringUnknown}, explains: structure},
		"backup_not_read":               {codes: []string{compareBackupNotRead}, explains: slices.Concat(structure, accounts, []string{"missing namespace"})},
		"both the structure and others": {codes: []string{compareStructureChanged, compareAccountsUnknown}, explains: slices.Concat(structure, accounts)},
	} {
		t.Run(name, func(t *testing.T) {
			for kind, comparison := range differences {
				for _, code := range tc.codes {
					comparison.skip(code)
				}
				left := comparison.unexplained()
				assert.Equal(t, !slices.Contains(tc.explains, kind), left.differs(), kind)
				assert.True(t, comparison.differs(), "the comparison itself still shows it")
			}
		})
	}
}
