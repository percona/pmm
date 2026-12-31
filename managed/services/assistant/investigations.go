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
	"slices"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	assistantv1beta1 "github.com/percona/pmm/api/assistant/v1beta1"
	"github.com/percona/pmm/managed/models"
)

// Limits of the evidence of an investigation.
const (
	maxEvidenceBytes = 2 << 20
	maxEvidenceItems = 200
)

// ListInvestigations returns a page of the investigations that the caller can read.
func (s *Service) ListInvestigations(
	ctx context.Context, req *assistantv1beta1.ListInvestigationsRequest,
) (*assistantv1beta1.ListInvestigationsResponse, error) {
	user, _, err := s.user(ctx)
	if err != nil {
		return nil, err
	}

	q := s.db.WithContext(ctx)
	params := models.FindAssistantInvestigationsParams{
		Scope:          models.AssistantInvestigationScope(req.Scope),
		Status:         models.AssistantInvestigationStatus(req.Status),
		ServiceName:    string(cleanText(req.ServiceName)),
		Search:         cleanText(strings.TrimSpace(req.Search)),
		ConversationID: req.ConversationId,
		AlertRuleUIDs:  req.AlertRuleUids,
	}
	total, err := models.CountAssistantInvestigations(q, user, params)
	if err != nil {
		return nil, err
	}
	pageSize := int(req.GetPageSize())
	investigations, err := models.FindAssistantInvestigations(q, user, params, int(req.GetPageIndex()), pageSize)
	if err != nil {
		return nil, err
	}

	totalPages := 1
	if pageSize > 0 {
		totalPages = (total + pageSize - 1) / pageSize
	}
	res := &assistantv1beta1.ListInvestigationsResponse{
		TotalItems:     int32(total), //nolint:gosec // bounded by MaxAssistantInvestigations of each user
		TotalPages:     int32(totalPages),
		Investigations: make([]*assistantv1beta1.Investigation, 0, len(investigations)),
	}
	for _, i := range investigations {
		res.Investigations = append(res.Investigations, convertInvestigation(i, user))
	}
	return res, nil
}

// GetInvestigation returns an investigation that the caller can read, with its evidence.
func (s *Service) GetInvestigation(
	ctx context.Context, req *assistantv1beta1.GetInvestigationRequest,
) (*assistantv1beta1.GetInvestigationResponse, error) {
	user, _, err := s.user(ctx)
	if err != nil {
		return nil, err
	}
	investigation, err := models.FindAssistantInvestigation(s.db.WithContext(ctx), user, req.InvestigationId)
	if err != nil {
		return nil, convertInvestigationError(err)
	}
	return &assistantv1beta1.GetInvestigationResponse{
		Investigation: convertInvestigation(investigation, user),
		Evidence:      string(investigation.Evidence),
	}, nil
}

// ListSimilarInvestigations returns investigations that the caller can read and that are like one that the caller can read.
func (s *Service) ListSimilarInvestigations(
	ctx context.Context, req *assistantv1beta1.ListSimilarInvestigationsRequest,
) (*assistantv1beta1.ListSimilarInvestigationsResponse, error) {
	user, _, err := s.user(ctx)
	if err != nil {
		return nil, err
	}
	q := s.db.WithContext(ctx)
	investigation, err := models.FindAssistantInvestigation(q, user, req.InvestigationId)
	if err != nil {
		return nil, convertInvestigationError(err)
	}
	similar, err := models.FindSimilarAssistantInvestigations(q, user, investigation.ID)
	if err != nil {
		return nil, err
	}

	res := &assistantv1beta1.ListSimilarInvestigationsResponse{Investigations: make([]*assistantv1beta1.Investigation, 0, len(similar))}
	for _, i := range similar {
		res.Investigations = append(res.Investigations, convertInvestigation(i, user))
	}
	return res, nil
}

// CreateInvestigation saves a new investigation of the caller, with what the caller can read now.
func (s *Service) CreateInvestigation(
	ctx context.Context, req *assistantv1beta1.CreateInvestigationRequest,
) (*assistantv1beta1.CreateInvestigationResponse, error) {
	user, login, err := s.user(ctx)
	if err != nil {
		return nil, err
	}
	title, err := parseTitle(req.Title)
	if err != nil {
		return nil, err
	}
	evidence, err := parseEvidence(req.Evidence)
	if err != nil {
		return nil, err
	}
	timeline, err := parseTimeline(req.Timeline)
	if err != nil {
		return nil, err
	}

	investigation := &models.AssistantInvestigation{
		Author:           login,
		Title:            title,
		Status:           models.AssistantInvestigationStatus(req.Status),
		Summary:          cleanText(req.Summary),
		RootCause:        cleanText(req.RootCause),
		Fix:              cleanText(req.Fix),
		Timeline:         timeline,
		Confidence:       models.AssistantConfidence(req.Confidence),
		ConfidenceReason: cleanText(req.ConfidenceReason),
		Evidence:         evidence,
		ServiceNames:     make([]string, 0, len(req.ServiceNames)),
		AlertRuleUIDs:    append([]string{}, req.AlertRuleUids...),
		Shared:           req.Shared,
		Drafted:          req.Drafted,
	}
	for _, name := range req.ServiceNames {
		investigation.ServiceNames = append(investigation.ServiceNames, string(cleanText(name)))
	}
	slices.Sort(investigation.AlertRuleUIDs)
	investigation.AlertRuleUIDs = slices.Compact(investigation.AlertRuleUIDs)
	if req.ConversationId != "" {
		investigation.ConversationID = &req.ConversationId
	}
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		return models.CreateAssistantInvestigation(tx, user, investigation)
	})
	if err != nil {
		return nil, convertInvestigationError(err)
	}
	return &assistantv1beta1.CreateInvestigationResponse{Investigation: convertInvestigation(investigation, user)}, nil
}

// UpdateInvestigation changes the fields of one of the caller's investigations that are set in the request.
func (s *Service) UpdateInvestigation(
	ctx context.Context, req *assistantv1beta1.UpdateInvestigationRequest,
) (*assistantv1beta1.UpdateInvestigationResponse, error) {
	user, _, err := s.user(ctx)
	if err != nil {
		return nil, err
	}
	params := &models.UpdateAssistantInvestigationParams{
		Summary:          cleanOptionalText(req.Summary),
		RootCause:        cleanOptionalText(req.RootCause),
		Fix:              cleanOptionalText(req.Fix),
		ConfidenceReason: cleanOptionalText(req.ConfidenceReason),
		TicketID:         cleanOptionalText(req.TicketId),
		TicketURL:        cleanOptionalText(req.TicketUrl),
		Shared:           req.Shared,
		FromConversation: req.FromConversation,
	}
	if req.Title != nil {
		title, err := parseTitle(*req.Title)
		if err != nil {
			return nil, err
		}
		params.Title = &title
	}
	if req.Status != nil {
		params.Status = new(models.AssistantInvestigationStatus(*req.Status))
	}
	if req.Confidence != nil {
		params.Confidence = new(models.AssistantConfidence(*req.Confidence))
	}
	if req.Timeline != nil {
		timeline, err := parseTimeline(req.Timeline.Events)
		if err != nil {
			return nil, err
		}
		params.Timeline = &timeline
	}
	if req.Evidence != nil {
		if !req.FromConversation {
			return nil, status.Error(codes.InvalidArgument, "New evidence has to come from the chat of the investigation.")
		}
		evidence, err := parseEvidence(*req.Evidence)
		if err != nil {
			return nil, err
		}
		params.Evidence = &evidence
	}

	var investigation *models.AssistantInvestigation
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		investigation, err = models.UpdateAssistantInvestigation(tx, user, req.InvestigationId, params)
		return err
	})
	if err != nil {
		return nil, convertInvestigationError(err)
	}
	return &assistantv1beta1.UpdateInvestigationResponse{Investigation: convertInvestigation(investigation, user)}, nil
}

// DeleteInvestigation deletes an investigation that the caller can delete.
func (s *Service) DeleteInvestigation(
	ctx context.Context, req *assistantv1beta1.DeleteInvestigationRequest,
) (*assistantv1beta1.DeleteInvestigationResponse, error) {
	user, _, err := s.user(ctx)
	if err != nil {
		return nil, err
	}
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		return models.DeleteAssistantInvestigation(tx, user, req.InvestigationId)
	})
	if err != nil {
		return nil, convertInvestigationError(err)
	}
	return &assistantv1beta1.DeleteInvestigationResponse{}, nil
}

// parseEvidence checks what PMM Server has to know of evidence. The rest is only known to PMM's UI.
func parseEvidence(evidence string) (models.AssistantText, error) {
	if len(evidence) > maxEvidenceBytes {
		return "", status.Errorf(codes.InvalidArgument, "The evidence can't be larger than %d bytes.", maxEvidenceBytes)
	}
	var items []map[string]json.RawMessage
	err := json.Unmarshal([]byte(evidence), &items)
	if err != nil || items == nil {
		return "", status.Error(codes.InvalidArgument, "The evidence must be a JSON array of objects.")
	}
	if len(items) > maxEvidenceItems {
		return "", status.Errorf(codes.InvalidArgument, "The evidence can't have more than %d items.", maxEvidenceItems)
	}
	return models.AssistantText(evidence), nil
}

// parseTimeline returns the events in the order of their times.
func parseTimeline(events []*assistantv1beta1.TimelineEvent) (models.AssistantTimeline, error) {
	timeline := make(models.AssistantTimeline, 0, len(events))
	for _, event := range events {
		if !event.Time.IsValid() {
			return nil, status.Error(codes.InvalidArgument, "Each event of the timeline needs a valid time.")
		}
		timeline = append(timeline, models.AssistantEvent{Time: event.Time.AsTime(), Text: cleanText(event.Text)})
	}
	slices.SortStableFunc(timeline, func(a, b models.AssistantEvent) int { return a.Time.Compare(b.Time) })
	return timeline, nil
}

func cleanOptionalText(text *string) *models.AssistantText {
	if text == nil {
		return nil
	}
	return new(cleanText(*text))
}

func convertInvestigation(i *models.AssistantInvestigation, user models.AssistantUser) *assistantv1beta1.Investigation {
	res := &assistantv1beta1.Investigation{
		InvestigationId:  i.ID,
		Title:            string(i.Title),
		Status:           string(i.Status),
		Summary:          string(i.Summary),
		RootCause:        string(i.RootCause),
		Fix:              string(i.Fix),
		Timeline:         make([]*assistantv1beta1.TimelineEvent, 0, len(i.Timeline)),
		Confidence:       string(i.Confidence),
		ConfidenceReason: string(i.ConfidenceReason),
		ServiceNames:     i.ServiceNames,
		AlertRuleUids:    i.AlertRuleUIDs,
		TicketId:         string(i.TicketID),
		TicketUrl:        string(i.TicketURL),
		Author:           i.Author,
		IsAuthor:         i.UserID == user.ID,
		Shared:           i.Shared,
		Shareable:        i.Shareable,
		CanDelete:        i.CanBeDeletedBy(user),
		BeyondAccess:     i.IsBeyondAccessOf(user),
		Drafted:          i.Drafted,
		CreatedAt:        timestamppb.New(i.CreatedAt),
		UpdatedAt:        timestamppb.New(i.UpdatedAt),
	}
	for _, event := range i.Timeline {
		res.Timeline = append(res.Timeline, &assistantv1beta1.TimelineEvent{Time: timestamppb.New(event.Time), Text: string(event.Text)})
	}
	if res.IsAuthor && i.ConversationID != nil {
		res.ConversationId = *i.ConversationID
	}
	return res
}

func convertInvestigationError(err error) error {
	if e, ok := errors.AsType[*models.InvalidArgumentError](err); ok {
		return status.Errorf(codes.InvalidArgument, "Invalid argument: %s.", e.Details)
	}
	switch {
	case errors.Is(err, models.ErrNotFound):
		return status.Error(codes.NotFound, "Investigation not found.")
	case errors.Is(err, models.ErrAssistantChatUnknown):
		return status.Error(codes.FailedPrecondition, "Only an investigation from a saved chat can be shared.")
	case errors.Is(err, models.ErrAssistantChatGone):
		return status.Error(codes.FailedPrecondition, "This investigation has no saved chat to take newer answers from.")
	case errors.Is(err, models.ErrAssistantNotShareable):
		return status.Error(codes.FailedPrecondition, "This chat holds data that you read with other permissions, so it can't be shared.")
	case errors.Is(err, models.ErrAssistantInvestigationsFull):
		return status.Errorf(codes.FailedPrecondition, "You can have %d investigations. Delete one first.", models.MaxAssistantInvestigations)
	default:
		return err
	}
}
