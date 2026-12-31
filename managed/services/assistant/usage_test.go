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

package assistant

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	assistantv1beta1 "github.com/percona/pmm/api/assistant/v1beta1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/grafana"
	"github.com/percona/pmm/managed/utils/tests"
)

// recordUsage makes the service send the usage that it saves to the returned channel.
func recordUsage(t *testing.T, s *Service) <-chan *models.AssistantUsage {
	t.Helper()

	saved := make(chan *models.AssistantUsage, 10)
	s.addUsage = func(ctx context.Context, usage *models.AssistantUsage) error {
		_, hasDeadline := ctx.Deadline()
		assert.True(t, hasDeadline)
		err := ctx.Err()
		if err == nil {
			saved <- usage
		}
		return err
	}
	return saved
}

// assertUsage checks the usage of the only request that was saved.
func assertUsage(t *testing.T, saved <-chan *models.AssistantUsage, want models.AssistantUsage) {
	t.Helper()

	want.UserID, want.Login, want.Model, want.Requests = userID, "alice", "m1", 1
	select {
	case usage := <-saved:
		assert.WithinDuration(t, time.Now(), usage.Day, 25*time.Hour)
		assert.Equal(t, usage.Day.Truncate(24*time.Hour), usage.Day)
		want.Day = usage.Day
		assert.Equal(t, &want, usage)
	case <-time.After(5 * time.Second):
		require.Fail(t, "no usage was saved")
	}
	assert.Empty(t, saved)
}

func TestReadUsage(t *testing.T) {
	t.Parallel()

	type usage = models.AssistantUsage
	unknown := usage{RequestsWithoutCost: 1}
	for name, tt := range map[string]struct {
		lines []string
		want  usage
	}{
		"OpenAI": {
			[]string{
				`data: {"choices":[{"delta":{"content":"a"}}],"usage":null}`,
				`data: {"choices":[],"usage":{"prompt_tokens":20,"completion_tokens":3,"total_tokens":23,"prompt_tokens_details":{"cached_tokens":8}}}`,
				`data: [DONE]`,
			},
			usage{RequestsWithoutCost: 1, InputTokens: 20, CachedTokens: 8, OutputTokens: 3},
		},
		"OpenRouter": {
			[]string{`data:{"usage":{"prompt_tokens":20,"completion_tokens":3,"cost":0.00125,"cost_details":{"upstream_inference_cost":null}}}`},
			usage{InputTokens: 20, OutputTokens: 3, Cost: new(0.00125)},
		},
		"Free":        {[]string{`data: {"usage":{"prompt_tokens":1,"completion_tokens":1,"cost":0}}`}, usage{InputTokens: 1, OutputTokens: 1, Cost: new(0.0)}},
		"NumbersText": {[]string{`data: {"usage":{"prompt_tokens":"20","completion_tokens":3.0,"cost":"0.5"}}`}, usage{InputTokens: 20, OutputTokens: 3, Cost: new(0.5)}},
		// Each chunk has the usage so far.
		"LastCounts": {
			[]string{
				`data: {"usage":{"prompt_tokens":20,"completion_tokens":1,"cost":0.1}}`,
				`data: {"usage":{"prompt_tokens":20,"completion_tokens":2,"cost":0.2}}`,
				`data: {"usage":null}`,
			},
			usage{InputTokens: 20, OutputTokens: 2, Cost: new(0.2)},
		},
		"LastWithoutCost": {
			[]string{`data: {"usage":{"prompt_tokens":20,"cost":0.1}}`, `data: {"usage":{"prompt_tokens":21}}`},
			usage{RequestsWithoutCost: 1, InputTokens: 21},
		},
		"Negative": {[]string{`data: {"usage":{"prompt_tokens":-5,"completion_tokens":3,"cost":-1}}`}, usage{RequestsWithoutCost: 1, OutputTokens: 3}},
		"Huge": {
			[]string{`data: {"usage":{"prompt_tokens":100000001,"completion_tokens":99999999999999999999999,"cost":10000.1}}`}, unknown,
		},
		"NotFinite": {[]string{`data: {"usage":{"prompt_tokens":1e999,"completion_tokens":2,"cost":1e999}}`}, usage{RequestsWithoutCost: 1, OutputTokens: 2}},
		"NaN":       {[]string{`data: {"usage":{"prompt_tokens":"NaN","completion_tokens":2,"cost":"Inf"}}`}, usage{RequestsWithoutCost: 1, OutputTokens: 2}},
		"MoreCachedThanInput": {
			[]string{`data: {"usage":{"prompt_tokens":5,"prompt_tokens_details":{"cached_tokens":6}}}`},
			usage{RequestsWithoutCost: 1, InputTokens: 5, CachedTokens: 5},
		},
		"OtherTypes": {
			[]string{`data: {"usage":{"prompt_tokens":[1],"completion_tokens":2,"prompt_tokens_details":null,"cost":{"total_cost":1}}}`},
			usage{RequestsWithoutCost: 1, OutputTokens: 2},
		},
		"NotAnObject": {[]string{`data: {"usage":5}`, `data: {"usage":`, `data: ["usage"]`}, unknown},
		"InAnAnswer":  {[]string{`data: {"choices":[{"delta":{"content":"{\"usage\":{\"prompt_tokens\":5}}","usage":{"prompt_tokens":5}}}]}`}, unknown},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := unknown
			for _, line := range tt.lines {
				readUsage([]byte(strings.TrimPrefix(line, "data:")+"\r\n"), &got)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUsageMeter(t *testing.T) {
	t.Parallel()

	const (
		answer = `data: {"choices":[{"delta":{"content":"a"}}],"usage":null}`
		report = `data: {"choices":[],"usage":{"prompt_tokens":20,"completion_tokens":3}}`
	)
	for name, tt := range map[string]struct {
		lines []string
		want  models.AssistantUsage
	}{
		"NoAnswer":    {[]string{`: "choices"`, `data: {"error":{"message":"busy"}}`, `data: [DONE]`, ""}, models.AssistantUsage{}},
		"NotReported": {[]string{answer, "", answer}, models.AssistantUsage{InputTokens: 50, OutputTokens: 2}},
		"Reported":    {[]string{answer, answer, report, answer}, models.AssistantUsage{InputTokens: 20, OutputTokens: 3, RequestsWithoutCost: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			meter := &usageMeter{usage: &models.AssistantUsage{}, requestTokens: 50}
			for _, line := range tt.lines {
				meter.read([]byte(line + "\n"))
			}
			assert.Equal(t, &tt.want, meter.usage)
		})
	}
}

func TestRelayUsage(t *testing.T) {
	t.Parallel()

	const report = "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":20,\"completion_tokens\":3,\"cost\":0.5}}\n\n"

	t.Run("Answer", func(t *testing.T) {
		t.Parallel()

		const events = "data: {\"choices\":[{\"delta\":{\"content\":\"a\"}}]}\n\n" + report + "data: [DONE]\n\n"
		relay, s, _ := startRelay(t, streamOf(events))
		saved := recordUsage(t, s)
		body, err := io.ReadAll(post(t.Context(), t, relay.URL, requestBody).Body) //nolint:bodyclose
		require.NoError(t, err)
		assert.Equal(t, events, string(body))
		assertUsage(t, saved, models.AssistantUsage{InputTokens: 20, OutputTokens: 3, Cost: new(0.5)})
	})

	// Providers report the usage after the answer, so one that is stopped has none.
	t.Run("Canceled", func(t *testing.T) {
		t.Parallel()

		relay, s, hook := startRelay(t, func(rw http.ResponseWriter, req *http.Request) {
			streamOf("data: {\"choices\":[{\"finish_reason\":\"stop\"}]}\n\n")(rw, req)
			assert.NoError(t, http.NewResponseController(rw).Flush())
			<-req.Context().Done()
		})
		saved := recordUsage(t, s)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		_, err := bufio.NewReader(post(ctx, t, relay.URL, requestBody).Body).ReadString('\n') //nolint:bodyclose
		require.NoError(t, err)
		assert.Empty(t, saved)
		cancel()
		var sent struct {
			Messages []json.RawMessage `json:"messages"`
			Tools    []json.RawMessage `json:"tools"`
		}
		require.NoError(t, json.Unmarshal([]byte(requestBody), &sent))
		inputTokens := estimateTokens(sent.Messages, sent.Tools)
		assert.Positive(t, inputTokens)
		assertUsage(t, saved, models.AssistantUsage{InputTokens: inputTokens, OutputTokens: 1, RequestsWithoutCost: 1})
		require.Eventually(t, func() bool { return len(hook.AllEntries()) == 1 }, time.Second, time.Millisecond)
		assert.Equal(t, "An assistant request was canceled by its client.", hook.LastEntry().Message)
	})

	t.Run("ProviderError", func(t *testing.T) {
		t.Parallel()

		relay, s, _ := startRelay(t, func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(http.StatusTooManyRequests) })
		saved := recordUsage(t, s)
		assert.Equal(t, http.StatusBadGateway, post(t.Context(), t, relay.URL, requestBody).StatusCode) //nolint:bodyclose
		assertUsage(t, saved, models.AssistantUsage{RequestsWithoutCost: 1})
	})

	t.Run("SlowSave", func(t *testing.T) {
		t.Parallel()

		relay, s, _ := startRelay(t, streamOf("data: [DONE]\n\n"))
		isSlow := make(chan struct{})
		defer close(isSlow)
		s.addUsage = func(context.Context, *models.AssistantUsage) error {
			<-isSlow
			return nil
		}
		for range maxInFlight + 1 {
			resp := post(t.Context(), t, relay.URL, requestBody) //nolint:bodyclose
			assert.Equal(t, http.StatusOK, resp.StatusCode)
			_, err := bufio.NewReader(resp.Body).ReadString('\n')
			require.NoError(t, err)
		}
	})

	t.Run("NotSaved", func(t *testing.T) {
		t.Parallel()

		relay, s, hook := startRelay(t, streamOf(report))
		s.addUsage = func(context.Context, *models.AssistantUsage) error { return errors.New("database is down") }
		resp := post(t.Context(), t, relay.URL, requestBody) //nolint:bodyclose
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, report, string(body))
		require.Eventually(t, func() bool { return len(hook.AllEntries()) == 2 }, time.Second, time.Millisecond)
		assert.Equal(t, "Failed to save the usage of an assistant request.", hook.AllEntries()[0].Message)
		assert.Equal(t, "Answered an assistant request.", hook.AllEntries()[1].Message)
	})
}

// TestRelayWithoutStreamOptions checks what a provider gets that refuses the field that asks for the usage.
func TestRelayWithoutStreamOptions(t *testing.T) {
	t.Parallel()

	for _, code := range []int{http.StatusBadRequest, http.StatusUnprocessableEntity} {
		for name, refusesAll := range map[string]bool{"Answer": false, "Refusal": true} {
			t.Run(fmt.Sprint(name, code), func(t *testing.T) {
				t.Parallel()

				requests := make(chan map[string]any, 10)
				relay, s, _ := startRelay(t, func(rw http.ResponseWriter, req *http.Request) {
					var body map[string]any
					assert.NoError(t, json.NewDecoder(req.Body).Decode(&body))
					requests <- body
					if body["stream_options"] == nil && !refusesAll {
						streamOf("data: 1\n\n")(rw, req)
						return
					}
					rw.WriteHeader(code)
					_, _ = fmt.Fprintf(rw, `{"error":{"message":"refusal %d"}}`, len(requests))
				})
				saved := recordUsage(t, s)
				resp := post(t.Context(), t, relay.URL, requestBody) //nolint:bodyclose
				if refusesAll {
					assert.Equal(t, http.StatusBadGateway, resp.StatusCode)
					assert.Equal(t, fmt.Sprintf("The model provider answered with HTTP %d: refusal 2", code), readError(t, resp))
				} else {
					assert.Equal(t, http.StatusOK, resp.StatusCode)
				}

				require.Len(t, requests, 2)
				first, second := <-requests, <-requests
				assert.Equal(t, map[string]any{"include_usage": true}, first["stream_options"])
				delete(first, "stream_options")
				assert.Equal(t, first, second)
				assertUsage(t, saved, models.AssistantUsage{RequestsWithoutCost: 1})

				// Only a provider that answered without the field is not asked again.
				post(t.Context(), t, relay.URL, requestBody) //nolint:bodyclose
				if refusesAll {
					assert.Len(t, requests, 2)
				} else {
					require.Len(t, requests, 1)
					assert.Equal(t, second, <-requests)
				}
			})
		}
	}
}

func TestRelayTokenLimit(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		limit, used int64
		enforced    bool
		countErr    error
		wantStatus  int
	}{
		"Below":       {limit: 100, used: 99, enforced: true, wantStatus: http.StatusOK},
		"Reached":     {limit: 100, used: 100, enforced: true, wantStatus: http.StatusTooManyRequests},
		"NotEnforced": {limit: 100, used: 200, wantStatus: http.StatusOK},
		"NoLimit":     {used: 200, enforced: true, wantStatus: http.StatusOK},
		"Unknown":     {limit: 100, enforced: true, countErr: errors.New("database is down"), wantStatus: http.StatusInternalServerError},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			relay, s, _ := startRelay(t, func(rw http.ResponseWriter, req *http.Request) {
				assert.Equal(t, http.StatusOK, tt.wantStatus, "the provider was called")
				streamOf("data: 1\n\n")(rw, req)
			})
			settings, err := s.settings()
			require.NoError(t, err)
			settings.DailyTokenLimit, settings.EnforceDailyTokenLimit = tt.limit, tt.enforced
			saved := recordUsage(t, s)
			var day time.Time
			s.countTokens = func(_ context.Context, id int, d time.Time) (int64, error) {
				assert.Equal(t, userID, id)
				day = d
				return tt.used, tt.countErr
			}

			resp := post(t.Context(), t, relay.URL, requestBody) //nolint:bodyclose
			assert.Equal(t, tt.wantStatus, resp.StatusCode)
			if tt.wantStatus == http.StatusOK {
				assertUsage(t, saved, models.AssistantUsage{RequestsWithoutCost: 1})
				return
			}
			assert.Empty(t, saved)
			if tt.countErr != nil {
				assert.Equal(t, "Failed to look up how many tokens you used today.", readError(t, resp))
				return
			}
			restart := day.AddDate(0, 0, 1)
			assert.Equal(t, "You reached the limit of 100 tokens per day. The count restarts on "+restart.Format("2006-01-02")+" at 00:00 UTC.", readError(t, resp))
			retryAfter, err := strconv.Atoi(resp.Header.Get("Retry-After"))
			require.NoError(t, err)
			assert.WithinDuration(t, restart, time.Now().Add(time.Duration(retryAfter)*time.Second), time.Minute)
		})
	}
}

func TestGetMyUsage(t *testing.T) {
	t.Parallel()

	for name, caller := range map[string]grafana.User{"User": {ID: userID, Login: "alice", Role: "Viewer"}, "ServiceAccount": {Role: "Viewer"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, gc, _ := newTestService(t, &models.AssistantSettings{ID: 1, DailyTokenLimit: 1000, EnforceDailyTokenLimit: true})
			gc.On("GetUser", mock.Anything).Return(caller, nil).Once()
			s.countTokens = func(_ context.Context, id int, day time.Time) (int64, error) {
				assert.Equal(t, caller.ID, id)
				assert.Equal(t, today(), day)
				return 23, nil
			}
			res, err := s.GetMyUsage(t.Context(), &assistantv1beta1.GetMyUsageRequest{})
			require.NoError(t, err)
			assert.Equal(t, &assistantv1beta1.GetMyUsageResponse{TokensToday: 23, DailyTokenLimit: 1000, Enforced: true}, res)
		})
	}
}

func TestGetUsage(t *testing.T) {
	t.Parallel()

	day := func(n int) time.Time { return time.Date(2026, time.December, n, 0, 0, 0, 0, time.UTC) }
	newService := func(t *testing.T) (*Service, sqlmock.Sqlmock) {
		t.Helper()

		sqlDB, sqlMock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() {
			assert.NoError(t, sqlMock.ExpectationsWereMet())
			sqlDB.Close()
		})
		return New(reform.NewDB(sqlDB, postgresql.Dialect, nil), newMockGrafanaClient(t), nil), sqlMock
	}
	query := regexp.QuoteMeta(`WHERE day BETWEEN $1 AND $2 ORDER BY day, user_id, model`)

	t.Run("Sums", func(t *testing.T) {
		t.Parallel()

		s, sqlMock := newService(t)
		sqlMock.ExpectQuery(`SELECT .* FROM "assistant_usage" `+query).WithArgs(day(1), day(30)).
			WillReturnRows(sqlmock.NewRows(models.AssistantUsageView.Columns()).
				AddRow(7, "al", day(29), "m1", 2, 1, 10, 4, 1, 0.25).
				AddRow(8, "bob", day(29), "m2", 1, 1, 100, 0, 5, nil).
				AddRow(7, "alice", day(30), "m1", 1, 0, 20, 0, 2, 0.5).
				AddRow(9, "carol", day(30), "m3", 1, 1, 100, 0, 5, nil))

		res, err := s.GetUsage(t.Context(), &assistantv1beta1.GetUsageRequest{From: "2026-12-01", To: "2026-12-30"})
		require.NoError(t, err)
		usage := func(requests, withoutCost, input, cached, output int64, cost *float64) *assistantv1beta1.Usage {
			return &assistantv1beta1.Usage{
				Requests: requests, RequestsWithoutCost: withoutCost, InputTokens: input, CachedTokens: cached, OutputTokens: output, Cost: cost,
			}
		}
		want := &assistantv1beta1.GetUsageResponse{
			Total: usage(5, 3, 230, 4, 13, new(0.75)),
			ByUser: []*assistantv1beta1.UserUsage{
				{UserId: 8, Login: "bob", Usage: usage(1, 1, 100, 0, 5, nil)},
				{UserId: 9, Login: "carol", Usage: usage(1, 1, 100, 0, 5, nil)},
				{UserId: 7, Login: "alice", Usage: usage(3, 1, 30, 4, 3, new(0.75))},
			},
			ByModel: []*assistantv1beta1.ModelUsage{
				{Model: "m2", Usage: usage(1, 1, 100, 0, 5, nil)},
				{Model: "m3", Usage: usage(1, 1, 100, 0, 5, nil)},
				{Model: "m1", Usage: usage(3, 1, 30, 4, 3, new(0.75))},
			},
			ByDay: []*assistantv1beta1.DayUsage{
				{Day: "2026-12-29", Usage: usage(3, 2, 110, 4, 6, new(0.25))},
				{Day: "2026-12-30", Usage: usage(2, 1, 120, 0, 7, new(0.5))},
			},
		}
		assert.True(t, proto.Equal(want, res), "got %s", res)
	})

	for name, tt := range map[string]struct {
		req      *assistantv1beta1.GetUsageRequest
		from, to time.Time
	}{
		"Default":  {&assistantv1beta1.GetUsageRequest{}, today().AddDate(0, 0, -29), today()},
		"OnlyTo":   {&assistantv1beta1.GetUsageRequest{To: "2026-12-30"}, day(1), day(30)},
		"OnlyFrom": {&assistantv1beta1.GetUsageRequest{From: "2026-12-01"}, day(1), today()},
		"OneDay":   {&assistantv1beta1.GetUsageRequest{From: "2026-12-01", To: "2026-12-01"}, day(1), day(1)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s, sqlMock := newService(t)
			sqlMock.ExpectQuery(query).WithArgs(tt.from, tt.to).WillReturnRows(sqlmock.NewRows(models.AssistantUsageView.Columns()))
			res, err := s.GetUsage(t.Context(), tt.req)
			require.NoError(t, err)
			assert.True(t, proto.Equal(&assistantv1beta1.GetUsageResponse{Total: &assistantv1beta1.Usage{}}, res), "got %s", res)
		})
	}

	const notADay = "A day must be a date such as 2026-12-30."
	for name, tt := range map[string]struct {
		req  *assistantv1beta1.GetUsageRequest
		want string
	}{
		"From":  {&assistantv1beta1.GetUsageRequest{From: "2026-12-1"}, notADay},
		"To":    {&assistantv1beta1.GetUsageRequest{To: "2026-12-30T00:00:00Z"}, notADay},
		"Order": {&assistantv1beta1.GetUsageRequest{From: "2026-12-02", To: "2026-12-01"}, "The first day can't be after the last one."},
	} {
		t.Run("Invalid"+name, func(t *testing.T) {
			t.Parallel()

			s, _ := newService(t)
			_, err := s.GetUsage(t.Context(), tt.req)
			tests.AssertGRPCError(t, status.New(codes.InvalidArgument, tt.want), err)
		})
	}
}
