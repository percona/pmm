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
	"testing"

	"github.com/prometheus/common/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/percona/pmm/managed/models"
)

func configSample(serviceID, memberIdx, memberState string) *model.Sample {
	return &model.Sample{
		Metric: model.Metric{
			model.MetricNameLabel: model.LabelValue(metricRSConfigVersion),
			"service_id":          model.LabelValue(serviceID),
			labelMemberIdx:        model.LabelValue(memberIdx),
			labelMemberState:      model.LabelValue(memberState),
		},
		Value: 1,
	}
}

func upArbiterSample(serviceID string) *model.Sample {
	return &model.Sample{
		Metric: model.Metric{
			model.MetricNameLabel: model.LabelValue(metricUp),
			"service_id":          model.LabelValue(serviceID),
			"cluster_role":        model.LabelValue(nodeTypeArbiter),
		},
		Value: 1,
	}
}

func TestConfigArbiterHosts(t *testing.T) {
	t.Parallel()

	// A PSA set: node00 and node01 each report the whole config, so the arbiter node02 appears twice and
	// the data members are never arbiters.
	vector := model.Vector{
		configSample("svc-0", "rs-node00:27017", "PRIMARY"),
		configSample("svc-0", "rs-node01:27017", "SECONDARY"),
		configSample("svc-0", "rs-node02:27017", "ARBITER"),
		configSample("svc-1", "rs-node00:27017", "PRIMARY"),
		configSample("svc-1", "rs-node01:27017", "SECONDARY"),
		configSample("svc-1", "rs-node02:27017", "ARBITER"),
	}

	assert.Equal(t, []string{"rs-node02:27017"}, configArbiterHosts(vector))
	assert.Empty(t, configArbiterHosts(model.Vector{}))
}

func TestMonitoredArbiterCount(t *testing.T) {
	t.Parallel()

	assert.Equal(t, 0, monitoredArbiterCount(model.Vector{}))
	assert.Equal(t, 1, monitoredArbiterCount(model.Vector{upArbiterSample("svc-a"), upArbiterSample("svc-a")}))
	assert.Equal(t, 2, monitoredArbiterCount(model.Vector{upArbiterSample("svc-a"), upArbiterSample("svc-b")}))
}

func TestUnmonitoredArbiterMembers(t *testing.T) {
	t.Parallel()

	t.Run("an unmonitored arbiter is added", func(t *testing.T) {
		t.Parallel()

		covered := map[string]struct{}{"rs-node00:27017": {}, "rs-node00": {}, "rs-node01:27017": {}, "rs-node01": {}}
		members := unmonitoredArbiterMembers([]string{"rs-node02:27017"}, covered, 0)
		require.Len(t, members, 1)
		assert.Equal(t, "rs-node02", members[0].Host)
		assert.True(t, members[0].IsArbiter)
		assert.Nil(t, members[0].ServiceID)
		assert.Nil(t, members[0].NodeID)
		assert.NotEmpty(t, members[0].MemberID)
	})

	t.Run("a monitored arbiter matched by host is not added", func(t *testing.T) {
		t.Parallel()

		covered := map[string]struct{}{"rs-node02:27017": {}, "rs-node02": {}}
		assert.Empty(t, unmonitoredArbiterMembers([]string{"rs-node02:27017"}, covered, 1))
	})

	t.Run("a monitored arbiter whose host did not match is capped out by count", func(t *testing.T) {
		t.Parallel()

		// The one arbiter the config reports is monitored (M=1) but its node address differs from the
		// replica set's member_idx, so the host match misses; the count cap keeps it out.
		assert.Empty(t, unmonitoredArbiterMembers([]string{"rs-node02:27017"}, map[string]struct{}{}, 1))
	})

	t.Run("one unmonitored among a monitored arbiter adds exactly one", func(t *testing.T) {
		t.Parallel()

		covered := map[string]struct{}{"rs-node02": {}, "rs-node02:27017": {}}
		members := unmonitoredArbiterMembers([]string{"rs-node02:27017", "rs-node03:27017"}, covered, 1)
		require.Len(t, members, 1)
		assert.Equal(t, "rs-node03", members[0].Host)
	})

	t.Run("no arbiters means none", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, unmonitoredArbiterMembers(nil, map[string]struct{}{}, 0))
	})
}

func TestImportSubjectsSkipsServicelessArbiter(t *testing.T) {
	t.Parallel()

	dataService := "svc-0"
	params := importParams{
		SeedHost: "rs-node00",
		Members: []importMember{
			{MemberID: "m0", Host: "rs-node00", ServiceID: &dataService},
			{MemberID: "m2", Host: "rs-node02", IsArbiter: true},
		},
	}
	raw, err := json.Marshal(params)
	require.NoError(t, err)

	subjects := importSubjects(&models.OmOperation{Params: raw})
	require.Len(t, subjects, 1)
	assert.Equal(t, "rs-node00", subjects[0].Key)
}

func TestReleaseCandidateMembersSkipsArbiter(t *testing.T) {
	t.Parallel()

	candidates := releaseCandidateMembers(releaseParams{Members: []releaseMember{
		{MemberID: "m0", Host: "rs-node00"},
		{MemberID: "m1", Host: "rs-node01"},
		{MemberID: "m2", Host: "rs-node02", IsArbiter: true},
		{MemberID: "m3", Host: ""},
	}})
	require.Len(t, candidates, 2)
	assert.Equal(t, "m0", candidates[0].MemberID)
	assert.Equal(t, "m1", candidates[1].MemberID)
}
