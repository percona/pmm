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

// Package assistant holds the model provider of the PMM Assistant, relays its requests and counts what they take. It also stores what
// users save: chats, pages with their links, pins and investigations. The chat itself, with its tools, runs in PMM's UI.
package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/reform.v1"

	assistantv1beta1 "github.com/percona/pmm/api/assistant/v1beta1"
	"github.com/percona/pmm/managed/models"
)

// testTimeout bounds TestConnection; nginx waits 60 seconds for the REST API.
const testTimeout = 30 * time.Second

// Service implements the PMM Assistant API and the relay to its model provider.
type Service struct {
	assistantv1beta1.UnimplementedAssistantServiceServer

	db       *reform.DB
	settings func() (*models.AssistantSettings, error)
	// addUsage and countTokens change and read the usage of a user on a day.
	addUsage    func(ctx context.Context, usage *models.AssistantUsage) error
	countTokens func(ctx context.Context, userID int, day time.Time) (int64, error)

	grafana  grafanaClient
	roles    accessRoles
	provider *http.Client
	// withoutUsage is the base URL and the model that last refused to report the usage.
	withoutUsage atomic.Pointer[string]
	limits       *limits
	l            *logrus.Entry
}

// New creates the PMM Assistant service.
func New(db *reform.DB, grafana grafanaClient, roles accessRoles) *Service {
	return &Service{
		db:       db,
		settings: func() (*models.AssistantSettings, error) { return models.FindAssistantSettings(db.Querier) },
		addUsage: func(ctx context.Context, usage *models.AssistantUsage) error {
			return models.AddAssistantUsage(db.WithContext(ctx), usage)
		},
		countTokens: func(ctx context.Context, userID int, day time.Time) (int64, error) {
			return models.CountAssistantTokens(db.WithContext(ctx), userID, day)
		},
		grafana:  grafana,
		roles:    roles,
		provider: newProviderClient(),
		limits:   newLimits(),
		l:        logrus.WithField("component", "assistant"),
	}
}

// GetSettings returns the settings, reduced to what PMM's UI needs for a caller who is not an administrator.
func (s *Service) GetSettings(ctx context.Context, _ *assistantv1beta1.GetSettingsRequest) (*assistantv1beta1.GetSettingsResponse, error) {
	settings, err := s.settings()
	if err != nil {
		return nil, err
	}
	user, err := s.grafana.GetUser(ctx)
	if err != nil {
		s.l.WithError(err).Error("Failed to get the user's role.")
		return nil, status.Error(codes.Internal, "Failed to get the user's role")
	}

	res := convertSettings(settings)
	if assistantRole(user.Role) < models.AssistantRoleAdmin {
		res = &assistantv1beta1.Settings{
			Enabled:                res.Enabled,
			Model:                  res.Model,
			TicketUrlTemplate:      res.TicketUrlTemplate,
			DailyTokenLimit:        res.DailyTokenLimit,
			EnforceDailyTokenLimit: res.EnforceDailyTokenLimit,
		}
	}
	return &assistantv1beta1.GetSettingsResponse{Settings: res}, nil
}

// ChangeSettings changes the settings that are set in the request.
func (s *Service) ChangeSettings(ctx context.Context, req *assistantv1beta1.ChangeSettingsRequest) (*assistantv1beta1.ChangeSettingsResponse, error) {
	var settings *models.AssistantSettings
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		settings, err = models.ChangeAssistantSettings(tx, &models.ChangeAssistantSettingsParams{
			Enabled:                req.Enabled,
			BaseURL:                req.BaseUrl,
			Model:                  req.Model,
			ReasoningEffort:        req.ReasoningEffort,
			APIKey:                 req.ApiKey,
			TicketURLTemplate:      req.TicketUrlTemplate,
			DailyTokenLimit:        req.DailyTokenLimit,
			EnforceDailyTokenLimit: req.EnforceDailyTokenLimit,
		})
		return err
	})
	if e, ok := errors.AsType[*models.InvalidArgumentError](err); ok {
		return nil, status.Errorf(codes.InvalidArgument, "Invalid argument: %s.", e.Details)
	}
	if err != nil {
		return nil, err
	}
	return &assistantv1beta1.ChangeSettingsResponse{Settings: convertSettings(settings)}, nil
}

// TestConnection asks the model for one short answer. The request has a tool, because the assistant can't work with a model
// that refuses them.
func (s *Service) TestConnection(ctx context.Context, _ *assistantv1beta1.TestConnectionRequest) (*assistantv1beta1.TestConnectionResponse, error) {
	settings, err := s.settings()
	if err != nil {
		return nil, err
	}
	if !settings.IsConfigured() {
		return &assistantv1beta1.TestConnectionResponse{Reason: "Set a base URL and a model first."}, nil
	}
	caller, err := s.callerOrServiceAccount(ctx)
	if err != nil {
		return nil, err
	}
	// The few tokens don't count: the test ends at the first event, before the provider reports them.
	defer s.saveUsage(ctx, newUsage(caller, settings.Model))

	ctx, cancel := context.WithTimeout(ctx, testTimeout)
	defer cancel()
	events, f := s.complete(ctx, settings,
		[]json.RawMessage{json.RawMessage(`{"role":"user","content":"Reply with OK."}`)},
		[]json.RawMessage{json.RawMessage(`{"type":"function","function":{"name":"noop","description":"Does nothing.",` +
			`"parameters":{"type":"object","properties":{}}}}`)})
	if f != nil {
		reason := f.message
		e, ok := errors.AsType[*url.Error](f.cause)
		if ok && !e.Timeout() {
			reason = fmt.Sprintf("Could not reach the model provider: %s.", e.Err)
		}
		return &assistantv1beta1.TestConnectionResponse{Reason: reason}, nil
	}
	defer events.Close() //nolint:errcheck

	message, err := firstEventError(events)
	if err != nil {
		return &assistantv1beta1.TestConnectionResponse{Reason: "The model provider sent an empty answer."}, nil
	}
	if message != "" {
		return &assistantv1beta1.TestConnectionResponse{Reason: "The model provider answered: " + cleanMessage(message, settings.APIKey.Reveal())}, nil
	}
	return &assistantv1beta1.TestConnectionResponse{Ok: true}, nil
}

func convertSettings(settings *models.AssistantSettings) *assistantv1beta1.Settings {
	return &assistantv1beta1.Settings{
		Enabled:                settings.Enabled,
		BaseUrl:                settings.BaseURL,
		Model:                  settings.Model,
		ReasoningEffort:        settings.ReasoningEffort,
		ApiKeySet:              settings.APIKey.Reveal() != "",
		TicketUrlTemplate:      settings.TicketURLTemplate,
		DailyTokenLimit:        settings.DailyTokenLimit,
		EnforceDailyTokenLimit: settings.EnforceDailyTokenLimit,
	}
}
