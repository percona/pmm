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
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	assistantv1beta1 "github.com/percona/pmm/api/assistant/v1beta1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/grafana"
)

const (
	// The most that a provider can report for one request, far above what one takes. A higher number counts as unknown.
	maxRequestTokens = 100_000_000
	maxRequestCost   = 10_000
	// For an estimate. Text has about four, but the JSON of tools and their results has two to three.
	bytesPerToken = 3
	// Time to save the usage of a request; its connection stays open that long.
	saveUsageTimeout = 5 * time.Second
	// Days that GetUsage returns by default.
	defaultUsageDays = 30
)

// GetMyUsage returns how many tokens the caller used on the present UTC day.
func (s *Service) GetMyUsage(ctx context.Context, _ *assistantv1beta1.GetMyUsageRequest) (*assistantv1beta1.GetMyUsageResponse, error) {
	caller, err := s.callerOrServiceAccount(ctx)
	if err != nil {
		return nil, err
	}
	settings, err := s.settings()
	if err != nil {
		return nil, err
	}
	tokens, err := s.countTokens(ctx, caller.ID, today())
	if err != nil {
		return nil, err
	}
	return &assistantv1beta1.GetMyUsageResponse{
		TokensToday: tokens, DailyTokenLimit: settings.DailyTokenLimit, Enforced: settings.EnforceDailyTokenLimit,
	}, nil
}

// GetUsage returns how much all users used the model provider in a range of UTC days.
func (s *Service) GetUsage(ctx context.Context, req *assistantv1beta1.GetUsageRequest) (*assistantv1beta1.GetUsageResponse, error) {
	to, err := parseDay(req.To, today())
	if err != nil {
		return nil, err
	}
	from, err := parseDay(req.From, to.AddDate(0, 0, 1-defaultUsageDays))
	if err != nil {
		return nil, err
	}
	if from.After(to) {
		return nil, status.Error(codes.InvalidArgument, "The first day can't be after the last one.")
	}
	rows, err := models.FindAssistantUsage(s.db.WithContext(ctx), from, to)
	if err != nil {
		return nil, err
	}

	res := &assistantv1beta1.GetUsageResponse{Total: &assistantv1beta1.Usage{}}
	byUser, byModel, byDay := map[int]*assistantv1beta1.UserUsage{}, map[string]*assistantv1beta1.ModelUsage{}, map[string]*assistantv1beta1.DayUsage{}
	for _, row := range rows {
		user := byUser[row.UserID]
		if user == nil {
			user = &assistantv1beta1.UserUsage{UserId: uint32(row.UserID), Usage: &assistantv1beta1.Usage{}} //nolint:gosec // Grafana's IDs are positive
			byUser[row.UserID] = user
			res.ByUser = append(res.ByUser, user)
		}
		// The rows are in the order of their days, so the last login stays.
		user.Login = row.Login

		model := byModel[row.Model]
		if model == nil {
			model = &assistantv1beta1.ModelUsage{Model: row.Model, Usage: &assistantv1beta1.Usage{}}
			byModel[row.Model] = model
			res.ByModel = append(res.ByModel, model)
		}

		date := row.Day.Format(time.DateOnly)
		day := byDay[date]
		if day == nil {
			day = &assistantv1beta1.DayUsage{Day: date, Usage: &assistantv1beta1.Usage{}}
			byDay[date] = day
			res.ByDay = append(res.ByDay, day)
		}

		for _, usage := range []*assistantv1beta1.Usage{res.Total, user.Usage, model.Usage, day.Usage} {
			addUsage(usage, row)
		}
	}
	slices.SortStableFunc(res.ByUser, func(a, b *assistantv1beta1.UserUsage) int { return compareTokens(b.Usage, a.Usage) })
	slices.SortStableFunc(res.ByModel, func(a, b *assistantv1beta1.ModelUsage) int { return compareTokens(b.Usage, a.Usage) })
	return res, nil
}

// today returns the start of the present UTC day.
func today() time.Time {
	year, month, day := models.Now().UTC().Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func parseDay(day string, unset time.Time) (time.Time, error) {
	if day == "" {
		return unset, nil
	}
	res, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return time.Time{}, status.Error(codes.InvalidArgument, "A day must be a date such as 2026-12-30.")
	}
	return res, nil
}

func addUsage(sum *assistantv1beta1.Usage, row *models.AssistantUsage) {
	sum.Requests += row.Requests
	sum.RequestsWithoutCost += row.RequestsWithoutCost
	sum.InputTokens += row.InputTokens
	sum.CachedTokens += row.CachedTokens
	sum.OutputTokens += row.OutputTokens
	if row.Cost != nil {
		sum.Cost = new(sum.GetCost() + *row.Cost)
	}
}

func compareTokens(a, b *assistantv1beta1.Usage) int {
	return cmp.Compare(a.InputTokens+a.OutputTokens, b.InputTokens+b.OutputTokens)
}

// checkTokenLimit refuses a request of a user who used all tokens of the present UTC day. The answers in progress don't count yet.
func (s *Service) checkTokenLimit(ctx context.Context, userID int, limit int64) *failure {
	day := today()
	tokens, err := s.countTokens(ctx, userID, day)
	if err != nil {
		return &failure{status: http.StatusInternalServerError, message: "Failed to look up how many tokens you used today.", cause: err}
	}
	if tokens < limit {
		return nil
	}
	restart := day.AddDate(0, 0, 1)
	return &failure{
		status:     http.StatusTooManyRequests,
		message:    fmt.Sprintf("You reached the limit of %d tokens per day. The count restarts on %s at 00:00 UTC.", limit, restart.Format(time.DateOnly)),
		retryAfter: time.Until(restart),
	}
}

// newUsage returns the usage of a request to the provider that nothing is known of yet.
func newUsage(caller grafana.User, model string) *models.AssistantUsage {
	return &models.AssistantUsage{UserID: caller.ID, Login: caller.Login, Day: today(), Model: model, Requests: 1, RequestsWithoutCost: 1}
}

// saveUsage adds the usage of a request to that of its user, also if ctx is canceled. A failure is only logged.
func (s *Service) saveUsage(ctx context.Context, usage *models.AssistantUsage) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveUsageTimeout)
	defer cancel()
	err := s.addUsage(ctx, usage)
	if err != nil {
		s.l.WithError(err).WithField("user_id", usage.UserID).Error("Failed to save the usage of an assistant request.")
	}
}

// usageMeter measures a request from the lines of its event stream.
type usageMeter struct {
	usage *models.AssistantUsage
	// requestTokens is an estimate.
	requestTokens int64
	isReported    bool
}

// read takes the usage from a line that reports it for the answer so far, and estimates the tokens as long as none did, as in an answer
// that is stopped: an event has about one.
func (m *usageMeter) read(line []byte) {
	data, ok := bytes.CutPrefix(line, []byte("data:"))
	switch {
	case !ok:
	case readUsage(data, m.usage):
		m.isReported = true
	case !m.isReported && bytes.Contains(data, []byte(`"choices"`)):
		m.usage.InputTokens = m.requestTokens
		m.usage.OutputTokens++
	}
}

// estimateTokens returns about how many tokens JSON values have.
func estimateTokens(values ...[]json.RawMessage) int64 {
	size := 0
	for _, value := range slices.Concat(values...) {
		size += len(value)
	}
	return int64(size / bytesPerToken)
}

// readUsage replaces the tokens and the cost in usage if the data of an event reports them, and returns whether it does.
func readUsage(data []byte, usage *models.AssistantUsage) bool {
	if !bytes.Contains(data, []byte(`"usage"`)) {
		return false
	}
	var chunk struct {
		Usage *struct {
			PromptTokens     json.Number `json:"prompt_tokens"`
			CompletionTokens json.Number `json:"completion_tokens"`
			Cost             json.Number `json:"cost"`
			Details          struct {
				CachedTokens json.Number `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	// A field of another type stays empty, and the others are decoded in spite of the error.
	_ = json.Unmarshal(data, &chunk)
	if chunk.Usage == nil {
		return false
	}

	usage.InputTokens = tokenCount(chunk.Usage.PromptTokens)
	usage.CachedTokens = min(tokenCount(chunk.Usage.Details.CachedTokens), usage.InputTokens)
	usage.OutputTokens = tokenCount(chunk.Usage.CompletionTokens)
	usage.Cost, usage.RequestsWithoutCost = nil, 1
	cost, ok := boundedNumber(chunk.Usage.Cost, maxRequestCost)
	if ok {
		usage.Cost, usage.RequestsWithoutCost = &cost, 0
	}
	return true
}

func tokenCount(n json.Number) int64 {
	count, _ := boundedNumber(n, maxRequestTokens)
	return int64(count)
}

// boundedNumber returns a number that is not negative and not above limit, or 0 and false.
func boundedNumber(n json.Number, limit float64) (float64, bool) {
	f, err := n.Float64()
	if err != nil || f < 0 || f > limit {
		return 0, false
	}
	return f, true
}
