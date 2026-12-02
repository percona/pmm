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

package grafana

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func incomingHeaders() http.Header {
	h := http.Header{}
	h.Set("Authorization", "Basic dXNlcjpwYXNz")
	h.Set("Cookie", "grafana_session=abc")
	h.Set("X-Other", "1")
	return h
}

func TestCallerUser(t *testing.T) {
	t.Parallel()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/api/user", r.URL.Path)
		assert.Equal(t, "Basic dXNlcjpwYXNz", r.Header.Get("Authorization"))
		assert.Equal(t, "grafana_session=abc", r.Header.Get("Cookie"))
		assert.Empty(t, r.Header.Get("X-Other"))
		_, _ = w.Write([]byte(`{"id":7,"login":"dba"}`))
	}))
	defer ts.Close()

	u, err := NewClient(ts.Listener.Addr().String()).CallerUser(t.Context(), incomingHeaders())
	require.NoError(t, err)
	assert.Equal(t, &User{ID: 7, Login: "dba"}, u)
}

func TestCallerEnsureFolder(t *testing.T) {
	t.Parallel()

	run := func(t *testing.T, getStatus int) (int, string) {
		t.Helper()

		var posts int
		var body string
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet:
				assert.Equal(t, "/api/folders/pmm-personal-homes", r.URL.Path)
				w.WriteHeader(getStatus)
				_, _ = w.Write([]byte(`{}`))
			case http.MethodPost:
				assert.Equal(t, "/api/folders", r.URL.Path)
				b, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				posts++
				body = string(b)
				_, _ = w.Write([]byte(`{}`))
			}
		}))
		defer ts.Close()

		err := NewClient(ts.Listener.Addr().String()).CallerEnsureFolder(t.Context(), incomingHeaders(), "pmm-personal-homes", "Personal homes")
		require.NoError(t, err)
		return posts, body
	}

	posts, body := run(t, http.StatusNotFound)
	assert.Equal(t, 1, posts)
	assert.JSONEq(t, `{"uid":"pmm-personal-homes","title":"Personal homes"}`, body)

	posts, _ = run(t, http.StatusOK)
	assert.Equal(t, 0, posts)
}

func TestCallerDashboard(t *testing.T) {
	t.Parallel()

	t.Run("NotFound", func(t *testing.T) {
		t.Parallel()

		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Dashboard not found"}`))
		}))
		defer ts.Close()

		d, err := NewClient(ts.Listener.Addr().String()).CallerDashboard(t.Context(), incomingHeaders(), "pmm-home-u7")
		require.NoError(t, err)
		assert.Nil(t, d)
	})

	t.Run("Found", func(t *testing.T) {
		t.Parallel()

		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/api/dashboards/uid/pmm-home-u7", r.URL.Path)
			_, _ = w.Write([]byte(`{"dashboard":{"uid":"pmm-home-u7","version":3,"panels":[]},"meta":{"folderUid":"pmm-personal-homes"}}`))
		}))
		defer ts.Close()

		d, err := NewClient(ts.Listener.Addr().String()).CallerDashboard(t.Context(), incomingHeaders(), "pmm-home-u7")
		require.NoError(t, err)
		require.NotNil(t, d)
		assert.Equal(t, 3, d.Version)
		assert.Equal(t, "pmm-personal-homes", d.FolderUID)
		assert.Equal(t, "pmm-home-u7", d.Model["uid"])
		assert.Contains(t, d.Model, "panels")
	})
}

func TestCallerSaveDashboard(t *testing.T) {
	t.Parallel()

	d := &Dashboard{
		Model:     map[string]any{"uid": "pmm-home-u7", "version": 3},
		FolderUID: "pmm-personal-homes",
		Version:   3,
	}

	t.Run("Body", func(t *testing.T) {
		t.Parallel()

		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodPost, r.Method)
			assert.Equal(t, "/api/dashboards/db", r.URL.Path)
			b, err := io.ReadAll(r.Body)
			assert.NoError(t, err)
			assert.JSONEq(t, `{"dashboard":{"uid":"pmm-home-u7","version":3},"folderUid":"pmm-personal-homes","overwrite":false}`, string(b))
			_, _ = w.Write([]byte(`{}`))
		}))
		defer ts.Close()

		require.NoError(t, NewClient(ts.Listener.Addr().String()).CallerSaveDashboard(t.Context(), incomingHeaders(), d, false))
	})

	t.Run("Changed", func(t *testing.T) {
		t.Parallel()

		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusPreconditionFailed)
			_, _ = w.Write([]byte(`{"message":"version-mismatch"}`))
		}))
		defer ts.Close()

		err := NewClient(ts.Listener.Addr().String()).CallerSaveDashboard(t.Context(), incomingHeaders(), d, false)
		assert.ErrorIs(t, err, ErrDashboardChanged)
	})
}

func TestCallerSetHomeDashboard(t *testing.T) {
	t.Parallel()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPatch, r.Method)
		assert.Equal(t, "/api/user/preferences", r.URL.Path)
		b, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.JSONEq(t, `{"homeDashboardUID":"pmm-home-u7"}`, string(b))
		_, _ = w.Write([]byte(`{}`))
	}))
	defer ts.Close()

	require.NoError(t, NewClient(ts.Listener.Addr().String()).CallerSetHomeDashboard(t.Context(), incomingHeaders(), "pmm-home-u7"))
}

func TestErrorStatus(t *testing.T) {
	t.Parallel()

	assert.Equal(t, 403, ErrorStatus(&clientError{Code: 403}))
	assert.Equal(t, 0, ErrorStatus(errors.New("x")))
}

func TestErrorStatusMessage(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "Access denied", ErrorMessage(fmt.Errorf("get: %w", &clientError{Code: 403, URL: "http://127.0.0.1:3000/api/x", ErrorMessage: "Access denied"})))
	assert.Equal(t, "Not Found", ErrorMessage(&clientError{Code: 404, Body: "<html>"}))
	assert.Empty(t, ErrorMessage(errors.New("x")))
}
