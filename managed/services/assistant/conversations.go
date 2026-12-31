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
	"context"
	"encoding/json"
	"errors"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	assistantv1beta1 "github.com/percona/pmm/api/assistant/v1beta1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/grafana"
)

// maxMessageBytes is the size of the parts and of the API messages of one message together.
const maxMessageBytes = 1 << 20

// ListConversations returns a page of the caller's conversations.
func (s *Service) ListConversations(
	ctx context.Context, req *assistantv1beta1.ListConversationsRequest,
) (*assistantv1beta1.ListConversationsResponse, error) {
	userID, err := s.callerID(ctx)
	if err != nil {
		return nil, err
	}

	q := s.db.WithContext(ctx)
	search := cleanText(strings.TrimSpace(req.Search))
	total, err := models.CountAssistantConversations(q, userID, search)
	if err != nil {
		return nil, err
	}
	pageSize := int(req.GetPageSize())
	conversations, err := models.FindAssistantConversations(q, userID, search, int(req.GetPageIndex()), pageSize)
	if err != nil {
		return nil, err
	}

	totalPages := 1
	if pageSize > 0 {
		totalPages = (total + pageSize - 1) / pageSize
	}
	res := &assistantv1beta1.ListConversationsResponse{
		TotalItems:    int32(total), //nolint:gosec // bounded by MaxAssistantConversations
		TotalPages:    int32(totalPages),
		Conversations: make([]*assistantv1beta1.Conversation, 0, len(conversations)),
	}
	for _, c := range conversations {
		res.Conversations = append(res.Conversations, convertConversation(c))
	}
	return res, nil
}

// GetConversation returns one of the caller's conversations with its messages.
func (s *Service) GetConversation(
	ctx context.Context, req *assistantv1beta1.GetConversationRequest,
) (*assistantv1beta1.GetConversationResponse, error) {
	userID, err := s.callerID(ctx)
	if err != nil {
		return nil, err
	}

	q := s.db.WithContext(ctx)
	conversation, err := models.FindAssistantConversation(q, userID, req.ConversationId)
	if err != nil {
		return nil, convertConversationError(err)
	}
	messages, err := models.FindAssistantMessages(q, conversation.ID)
	if err != nil {
		return nil, err
	}

	res := &assistantv1beta1.GetConversationResponse{
		Conversation: convertConversation(conversation),
		Messages:     make([]*assistantv1beta1.ConversationMessage, 0, len(messages)),
	}
	for _, m := range messages {
		res.Messages = append(res.Messages, &assistantv1beta1.ConversationMessage{
			ExchangeId:  m.ExchangeID,
			Role:        string(m.Role),
			Parts:       string(m.Parts),
			ApiMessages: string(m.APIMessages),
			CreatedAt:   timestamppb.New(m.CreatedAt),
		})
	}
	return res, nil
}

// CreateConversation saves a new conversation of the caller.
func (s *Service) CreateConversation(
	ctx context.Context, req *assistantv1beta1.CreateConversationRequest,
) (*assistantv1beta1.CreateConversationResponse, error) {
	user, _, err := s.user(ctx)
	if err != nil {
		return nil, err
	}
	title, err := parseTitle(req.Title)
	if err != nil {
		return nil, err
	}
	messages, err := parseMessages(req.Messages)
	if err != nil {
		return nil, err
	}

	var conversation *models.AssistantConversation
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		conversation, err = models.CreateAssistantConversation(tx, user, req.ConversationId, title, messages)
		return err
	})
	if err != nil {
		return nil, convertConversationError(err)
	}
	return &assistantv1beta1.CreateConversationResponse{Conversation: convertConversation(conversation)}, nil
}

// AppendMessages saves messages of one of the caller's conversations.
func (s *Service) AppendMessages(
	ctx context.Context, req *assistantv1beta1.AppendMessagesRequest,
) (*assistantv1beta1.AppendMessagesResponse, error) {
	user, _, err := s.user(ctx)
	if err != nil {
		return nil, err
	}
	messages, err := parseMessages(req.Messages)
	if err != nil {
		return nil, err
	}

	var conversation *models.AssistantConversation
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		conversation, err = models.AppendAssistantMessages(tx, user, req.ConversationId, int(req.Position), messages)
		return err
	})
	if err != nil {
		return nil, convertConversationError(err)
	}
	return &assistantv1beta1.AppendMessagesResponse{Conversation: convertConversation(conversation)}, nil
}

// RenameConversation changes the title of one of the caller's conversations.
func (s *Service) RenameConversation(
	ctx context.Context, req *assistantv1beta1.RenameConversationRequest,
) (*assistantv1beta1.RenameConversationResponse, error) {
	userID, err := s.callerID(ctx)
	if err != nil {
		return nil, err
	}
	title, err := parseTitle(req.Title)
	if err != nil {
		return nil, err
	}

	var conversation *models.AssistantConversation
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		conversation, err = models.RenameAssistantConversation(tx, userID, req.ConversationId, title)
		return err
	})
	if err != nil {
		return nil, convertConversationError(err)
	}
	return &assistantv1beta1.RenameConversationResponse{Conversation: convertConversation(conversation)}, nil
}

// DeleteConversation deletes one of the caller's conversations.
func (s *Service) DeleteConversation(
	ctx context.Context, req *assistantv1beta1.DeleteConversationRequest,
) (*assistantv1beta1.DeleteConversationResponse, error) {
	userID, err := s.callerID(ctx)
	if err != nil {
		return nil, err
	}
	err = models.DeleteAssistantConversation(s.db.WithContext(ctx), userID, req.ConversationId)
	if err != nil {
		return nil, convertConversationError(err)
	}
	return &assistantv1beta1.DeleteConversationResponse{}, nil
}

// DeleteAllConversations deletes the caller's conversations.
func (s *Service) DeleteAllConversations(
	ctx context.Context, _ *assistantv1beta1.DeleteAllConversationsRequest,
) (*assistantv1beta1.DeleteAllConversationsResponse, error) {
	userID, err := s.callerID(ctx)
	if err != nil {
		return nil, err
	}
	err = models.DeleteAssistantConversations(s.db.WithContext(ctx), userID)
	if err != nil {
		return nil, err
	}
	return &assistantv1beta1.DeleteAllConversationsResponse{}, nil
}

// callerID returns the ID of the Grafana user who sent the request.
func (s *Service) callerID(ctx context.Context) (int, error) {
	caller, err := s.caller(ctx)
	return caller.ID, err
}

func (s *Service) caller(ctx context.Context) (grafana.User, error) {
	caller, err := s.callerOrServiceAccount(ctx)
	if err != nil {
		return grafana.User{}, err
	}
	// Service accounts all have the ID 0.
	if caller.ID == 0 {
		return grafana.User{}, status.Error(codes.PermissionDenied, "PMM Assistant saves data only for PMM users, not for service accounts.")
	}
	return caller, nil
}

func (s *Service) callerOrServiceAccount(ctx context.Context) (grafana.User, error) {
	caller, err := s.grafana.GetUser(ctx)
	if status.Code(err) == codes.Unauthenticated {
		return grafana.User{}, err
	}
	if err != nil {
		s.l.WithError(err).Error("Failed to look up the caller.")
		return grafana.User{}, status.Error(codes.Internal, "Failed to look up your PMM user.")
	}
	return caller, nil
}

// user returns the user who sent the request with what the user can read, and the user's login.
func (s *Service) user(ctx context.Context) (models.AssistantUser, string, error) {
	caller, err := s.caller(ctx)
	if err != nil {
		return models.AssistantUser{}, "", err
	}
	selectors, err := s.roles.UserLBACFilters(ctx, caller.ID)
	if err != nil {
		s.l.WithError(err).Error("Failed to look up the Access Roles of the caller.")
		return models.AssistantUser{}, "", status.Error(codes.Internal, "Failed to look up your Access Roles.")
	}
	filters, err := models.NewAssistantFilters(selectors)
	if err != nil {
		return models.AssistantUser{}, "", err
	}
	return models.AssistantUser{ID: caller.ID, Filters: filters, Role: assistantRole(caller.Role)}, caller.Login, nil
}

// assistantRole converts the role of a Grafana user; one that PMM does not know can read nothing.
func assistantRole(role string) models.AssistantRole {
	switch role {
	case "Viewer":
		return models.AssistantRoleViewer
	case "Editor":
		return models.AssistantRoleEditor
	case "Admin":
		return models.AssistantRoleAdmin
	case "GrafanaAdmin":
		return models.AssistantRoleGrafanaAdmin
	default:
		return 0
	}
}

// cleanText removes the character that PostgreSQL can't store.
func cleanText(text string) models.AssistantText {
	return models.AssistantText(strings.ReplaceAll(text, "\x00", ""))
}

func parseTitle(title string) (models.AssistantText, error) {
	text := cleanText(strings.TrimSpace(title))
	if text == "" {
		return "", status.Error(codes.InvalidArgument, "The title can't be empty.")
	}
	return text, nil
}

func parseMessages(messages []*assistantv1beta1.ConversationMessage) ([]*models.AssistantMessage, error) {
	res := make([]*models.AssistantMessage, 0, len(messages))
	for _, m := range messages {
		if len(m.Parts)+len(m.ApiMessages) > maxMessageBytes {
			return nil, status.Errorf(codes.InvalidArgument, "A message can't be larger than %d bytes.", maxMessageBytes)
		}
		var parts []struct {
			Text string `json:"text"`
		}
		err := json.Unmarshal([]byte(m.Parts), &parts)
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "The parts of a message must be a JSON array of objects.")
		}
		var apiMessages []struct{}
		err = json.Unmarshal([]byte(m.ApiMessages), &apiMessages)
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "The API messages of a message must be a JSON array of objects.")
		}

		message := &models.AssistantMessage{
			ExchangeID:  m.ExchangeId,
			Role:        models.AssistantMessageRole(m.Role),
			Parts:       models.AssistantText(m.Parts),
			APIMessages: models.AssistantText(m.ApiMessages),
		}
		if message.Role == models.AssistantMessageRoleUser {
			texts := make([]string, 0, len(parts))
			for _, part := range parts {
				texts = append(texts, part.Text)
			}
			message.SearchText = cleanText(strings.Join(texts, "\n"))
		}
		res = append(res, message)
	}
	return res, nil
}

func convertConversation(c *models.AssistantConversation) *assistantv1beta1.Conversation {
	return &assistantv1beta1.Conversation{
		ConversationId: c.ID,
		Title:          string(c.Title),
		CreatedAt:      timestamppb.New(c.CreatedAt),
		UpdatedAt:      timestamppb.New(c.UpdatedAt),
	}
}

func convertConversationError(err error) error {
	switch {
	case errors.Is(err, models.ErrNotFound):
		return status.Error(codes.NotFound, "Conversation not found.")
	case errors.Is(err, models.ErrAssistantConversationTaken):
		return status.Error(codes.InvalidArgument, "The conversation can't have this ID. Use a new one.")
	case errors.Is(err, models.ErrAssistantPositionGap):
		return status.Error(codes.InvalidArgument, "The messages before this position are not saved.")
	case errors.Is(err, models.ErrAssistantConversationChanged):
		return status.Error(codes.Aborted, "This conversation went on somewhere else.")
	case errors.Is(err, models.ErrAssistantConversationFull):
		return status.Errorf(codes.FailedPrecondition, "A conversation can't have more than %d messages or %d bytes.",
			models.MaxAssistantMessages, models.MaxAssistantConversationBytes)
	default:
		return err
	}
}
