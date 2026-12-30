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
	"fmt"
	"slices"
	"unicode/utf8"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	assistantv1beta1 "github.com/percona/pmm/api/assistant/v1beta1"
	"github.com/percona/pmm/managed/models"
)

// Limits of the content of a page.
const (
	maxPageBytes  = 64 << 10
	maxPageBlocks = 12
)

// pageTextType is the type of the blocks of a page that are texts.
const pageTextType = "text"

// ListPages returns the caller's pages without their content.
func (s *Service) ListPages(ctx context.Context, _ *assistantv1beta1.ListPagesRequest) (*assistantv1beta1.ListPagesResponse, error) {
	userID, err := s.callerID(ctx)
	if err != nil {
		return nil, err
	}
	pages, err := models.FindAssistantPages(s.db.WithContext(ctx), userID)
	if err != nil {
		return nil, err
	}

	res := &assistantv1beta1.ListPagesResponse{Pages: make([]*assistantv1beta1.Page, 0, len(pages))}
	for _, p := range pages {
		res.Pages = append(res.Pages, convertPage(p))
	}
	return res, nil
}

// GetPage returns one of the caller's pages with its content.
func (s *Service) GetPage(ctx context.Context, req *assistantv1beta1.GetPageRequest) (*assistantv1beta1.GetPageResponse, error) {
	user, _, err := s.user(ctx)
	if err != nil {
		return nil, err
	}
	page, err := models.FindAssistantPage(s.db.WithContext(ctx), user.ID, req.PageId)
	if err != nil {
		return nil, convertPageError(err)
	}
	res := convertPage(page)
	res.BeyondAccess = page.IsBeyondAccessOf(user)
	return &assistantv1beta1.GetPageResponse{Page: res}, nil
}

// CreatePage saves a new page of the caller, with what the caller can read now.
func (s *Service) CreatePage(ctx context.Context, req *assistantv1beta1.CreatePageRequest) (*assistantv1beta1.CreatePageResponse, error) {
	user, _, err := s.user(ctx)
	if err != nil {
		return nil, err
	}
	title, err := parseTitle(req.Title)
	if err != nil {
		return nil, err
	}
	err = checkPageContent(req.Content)
	if err != nil {
		return nil, err
	}

	var page *models.AssistantPage
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		page, err = models.CreateAssistantPage(tx, user, &models.CreateAssistantPageParams{
			Title: title, Content: models.AssistantText(req.Content), ConversationID: req.ConversationId, ShareID: req.ShareId,
		})
		return err
	})
	if err != nil {
		return nil, convertPageError(err)
	}
	return &assistantv1beta1.CreatePageResponse{Page: convertPage(page)}, nil
}

// UpdatePage changes the title and the content of one of the caller's pages if they are set in the request.
func (s *Service) UpdatePage(ctx context.Context, req *assistantv1beta1.UpdatePageRequest) (*assistantv1beta1.UpdatePageResponse, error) {
	user, _, err := s.user(ctx)
	if err != nil {
		return nil, err
	}
	params := &models.UpdateAssistantPageParams{Revision: req.Revision, ConversationID: req.ConversationId}
	if req.Title != nil {
		title, err := parseTitle(*req.Title)
		if err != nil {
			return nil, err
		}
		params.Title = &title
	}
	if req.Content != nil {
		err = checkPageContent(*req.Content)
		if err != nil {
			return nil, err
		}
		params.Content = new(models.AssistantText(*req.Content))
	}

	var page *models.AssistantPage
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		page, err = models.UpdateAssistantPage(tx, user, req.PageId, params)
		return err
	})
	if err != nil {
		return nil, convertPageError(err)
	}
	return &assistantv1beta1.UpdatePageResponse{Page: convertPage(page)}, nil
}

// DeletePage deletes one of the caller's pages with its pin and its links.
func (s *Service) DeletePage(ctx context.Context, req *assistantv1beta1.DeletePageRequest) (*assistantv1beta1.DeletePageResponse, error) {
	userID, err := s.callerID(ctx)
	if err != nil {
		return nil, err
	}
	err = models.DeleteAssistantPage(s.db.WithContext(ctx), userID, req.PageId)
	if err != nil {
		return nil, convertPageError(err)
	}
	return &assistantv1beta1.DeletePageResponse{}, nil
}

// decodePage returns the fields of a page's content, and those of its blocks. The rest is only known to PMM's UI.
func decodePage(content string) (map[string]json.RawMessage, []map[string]json.RawMessage, error) {
	var page map[string]json.RawMessage
	err := json.Unmarshal([]byte(content), &page)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to decode a page: %w", err)
	}
	var blocks []map[string]json.RawMessage
	err = json.Unmarshal(page["blocks"], &blocks)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to decode the blocks of a page: %w", err)
	}
	if blocks == nil {
		return nil, nil, errors.New("page has no blocks")
	}
	return page, blocks, nil
}

// stringField returns a field of a block, and false if it is not a string.
func stringField(block map[string]json.RawMessage, name string) (string, bool) {
	var value *string
	err := json.Unmarshal(block[name], &value)
	if err != nil || value == nil {
		return "", false
	}
	return *value, true
}

// checkPageContent checks what PMM Server has to know of a page's content.
func checkPageContent(content string) error {
	if len(content) > maxPageBytes {
		return status.Errorf(codes.FailedPrecondition, "A page can have %d bytes. Shorten a text or remove a block first.", maxPageBytes)
	}
	_, blocks, err := decodePage(content)
	if err != nil || !utf8.ValidString(content) {
		return status.Error(codes.InvalidArgument, "The content must be a JSON object with an array of blocks.")
	}
	if len(blocks) > maxPageBlocks {
		return status.Errorf(codes.FailedPrecondition, "A page can have %d blocks. Remove one first.", maxPageBlocks)
	}
	for _, block := range blocks {
		_, hasID := stringField(block, "id")
		_, hasType := stringField(block, "type")
		if !hasID || !hasType {
			return status.Error(codes.InvalidArgument, "Each block of a page must be a JSON object with an ID and a type.")
		}
	}
	return nil
}

// withoutTexts returns a page's content without the blocks that are texts, and whether it had any.
func withoutTexts(content string) (string, bool, error) {
	page, blocks, err := decodePage(content)
	if err != nil {
		return "", false, err
	}
	kept := slices.DeleteFunc(slices.Clone(blocks), func(block map[string]json.RawMessage) bool {
		blockType, ok := stringField(block, "type")
		return !ok || blockType == pageTextType
	})
	page["blocks"], err = json.Marshal(kept)
	if err != nil {
		return "", false, fmt.Errorf("failed to encode the blocks of a page: %w", err)
	}
	res, err := json.Marshal(page)
	if err != nil {
		return "", false, fmt.Errorf("failed to encode a page: %w", err)
	}
	return string(res), len(kept) < len(blocks), nil
}

func convertPage(p *models.AssistantPage) *assistantv1beta1.Page {
	return &assistantv1beta1.Page{
		PageId:         p.ID,
		Title:          string(p.Title),
		Content:        string(p.Content),
		Revision:       p.Revision,
		PinId:          p.PinID,
		CreatedAt:      timestamppb.New(p.CreatedAt),
		UpdatedAt:      timestamppb.New(p.UpdatedAt),
		TextsShareable: p.TextsShareable(),
	}
}

func convertPageError(err error) error {
	switch {
	case errors.Is(err, models.ErrNotFound):
		return status.Error(codes.NotFound, "Page not found.")
	case errors.Is(err, models.ErrAssistantPagesFull):
		return status.Errorf(codes.FailedPrecondition, "You can have %d pages. Delete one first.", models.MaxAssistantPages)
	case errors.Is(err, models.ErrAssistantPageChanged):
		return status.Error(codes.Aborted, "This page changed in the meantime. Open it again to see the changes.")
	default:
		return err
	}
}
