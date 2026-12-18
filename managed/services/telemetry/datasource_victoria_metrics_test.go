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

package telemetry

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	telemetryv1 "github.com/percona/platform/gen/telemetry/generic"
	"github.com/prometheus/common/model"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func fetchFromFakeVM(t *testing.T, cfg Config, series []model.Metric) []*telemetryv1.GenericReport_Metric {
	t.Helper()

	result := make([]map[string]any, 0, len(series))
	for _, labels := range series {
		result = append(result, map[string]any{
			"metric": labels,
			"value":  []any{float64(time.Now().Unix()), "1"},
		})
	}
	body, err := json.Marshal(map[string]any{
		"status": "success",
		"data":   map[string]any{"resultType": "vector", "result": result},
	})
	require.NoError(t, err)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)

	ds, err := NewDataSourceVictoriaMetrics(DSConfigVM{Enabled: true, Timeout: time.Second, Address: srv.URL}, logrus.NewEntry(logrus.New()))
	require.NoError(t, err)

	metrics, err := ds.FetchMetrics(t.Context(), cfg)
	require.NoError(t, err)
	return metrics
}

func valuesByKey(metrics []*telemetryv1.GenericReport_Metric) map[string][]string {
	result := make(map[string][]string)
	for _, m := range metrics {
		result[m.Key] = append(result[m.Key], m.Value)
	}
	return result
}

func TestFetchMetricsAllowedValues(t *testing.T) {
	t.Parallel()

	restricted := Config{
		ID:     "test",
		Source: string(dsVM),
		Query:  "up",
		Data:   []ConfigData{{MetricName: "x", Label: "node_type", AllowedValues: []string{"generic", "remote_rds"}}},
	}
	unrestricted := Config{
		ID:     "test",
		Source: string(dsVM),
		Query:  "up",
		Data:   []ConfigData{{MetricName: "x", Label: "node_type"}},
	}

	t.Run("value in list", func(t *testing.T) {
		t.Parallel()
		got := valuesByKey(fetchFromFakeVM(t, restricted, []model.Metric{{"node_type": "remote_rds"}}))
		assert.Equal(t, map[string][]string{"x": {"remote_rds"}}, got)
	})

	t.Run("value outside list", func(t *testing.T) {
		t.Parallel()
		got := valuesByKey(fetchFromFakeVM(t, restricted, []model.Metric{{"node_type": "team-a"}}))
		assert.Equal(t, map[string][]string{"x": {"other"}}, got)
	})

	t.Run("missing label", func(t *testing.T) {
		t.Parallel()
		got := valuesByKey(fetchFromFakeVM(t, restricted, []model.Metric{{}}))
		assert.Equal(t, map[string][]string{"x": {"none"}}, got)
	})

	t.Run("no allowed list", func(t *testing.T) {
		t.Parallel()
		got := valuesByKey(fetchFromFakeVM(t, unrestricted, []model.Metric{{"node_type": "team-a"}, {}}))
		assert.Equal(t, map[string][]string{"x": {"team-a", ""}}, got)
	})

	t.Run("sample value item", func(t *testing.T) {
		t.Parallel()
		cfg := Config{
			ID:     "test",
			Source: string(dsVM),
			Query:  "up",
			Data:   []ConfigData{{MetricName: "v", Value: "value"}},
		}
		got := valuesByKey(fetchFromFakeVM(t, cfg, []model.Metric{{"node_type": "generic"}}))
		assert.Equal(t, map[string][]string{"v": {"1"}}, got)
	})
}

func TestValidateConfigAllowedValues(t *testing.T) {
	t.Parallel()

	svc := &ServiceConfig{}
	validate := func(source string, item ConfigData) error {
		return svc.validateConfig([]FileConfig{{Telemetry: []Config{{ID: "a", Source: source, Data: []ConfigData{item}}}}})
	}

	t.Run("VM label with allowed values", func(t *testing.T) {
		t.Parallel()
		err := validate(string(dsVM), ConfigData{MetricName: "x", Label: "node_type", AllowedValues: []string{"generic"}})
		require.NoError(t, err)
	})

	t.Run("non-VM source", func(t *testing.T) {
		t.Parallel()
		err := validate("PMMDB_SELECT", ConfigData{MetricName: "x", Label: "node_type", AllowedValues: []string{"generic"}})
		require.EqualError(t, err, "telemetry config a: allowed_values of x requires a VM source and a label")
	})

	t.Run("VM value item", func(t *testing.T) {
		t.Parallel()
		err := validate(string(dsVM), ConfigData{MetricName: "x", Value: "value", AllowedValues: []string{"generic"}})
		require.EqualError(t, err, "telemetry config a: allowed_values of x requires a VM source and a label")
	})
}

func TestDefaultConfigIsValid(t *testing.T) {
	t.Parallel()

	var fileCfg FileConfig
	err := yaml.Unmarshal([]byte(defaultConfig), &fileCfg) //nolint:musttag
	require.NoError(t, err)

	err = (&ServiceConfig{}).validateConfig([]FileConfig{fileCfg})
	require.NoError(t, err)
}
