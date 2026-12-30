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
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	assistantv1beta1 "github.com/percona/pmm/api/assistant/v1beta1"
	"github.com/percona/pmm/managed/models"
)

// CreateShare makes a link to one of the caller's pages as it is now.
func (s *Service) CreateShare(ctx context.Context, req *assistantv1beta1.CreateShareRequest) (*assistantv1beta1.CreateShareResponse, error) {
	caller, err := s.caller(ctx)
	if err != nil {
		return nil, err
	}

	var share *models.AssistantShare
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		share, err = models.CreateAssistantShare(tx, caller.ID, caller.Login, req.PageId, req.Revision)
		return err
	})
	if errors.Is(err, models.ErrAssistantSharesFull) {
		return nil, status.Errorf(codes.FailedPrecondition, "You can have %d links to pages. Delete one first.", models.MaxAssistantShares)
	}
	if err != nil {
		return nil, convertPageError(err)
	}
	return &assistantv1beta1.CreateShareResponse{Share: convertShare(share, models.AssistantUser{ID: caller.ID})}, nil
}

// ListShares returns the links to one of the caller's pages without their content.
func (s *Service) ListShares(ctx context.Context, req *assistantv1beta1.ListSharesRequest) (*assistantv1beta1.ListSharesResponse, error) {
	userID, err := s.callerID(ctx)
	if err != nil {
		return nil, err
	}
	q := s.db.WithContext(ctx)
	page, err := models.FindAssistantPage(q, userID, req.PageId)
	if err != nil {
		return nil, convertPageError(err)
	}
	shares, err := models.FindAssistantShares(q, page.ID)
	if err != nil {
		return nil, err
	}

	res := &assistantv1beta1.ListSharesResponse{Shares: make([]*assistantv1beta1.Share, 0, len(shares))}
	for _, share := range shares {
		res.Shares = append(res.Shares, convertShare(share, models.AssistantUser{ID: userID}))
	}
	return res, nil
}

// GetShare returns the copy of a page that a link shows, without the texts that the caller may not read.
func (s *Service) GetShare(ctx context.Context, req *assistantv1beta1.GetShareRequest) (*assistantv1beta1.GetShareResponse, error) {
	user, _, err := s.user(ctx)
	if err != nil {
		return nil, err
	}
	share, err := models.FindAssistantShare(s.db.WithContext(ctx), user, req.ShareId)
	if err != nil {
		return nil, convertShareError(err)
	}

	res := convertShare(share, user)
	if !share.TextsReadable {
		res.Content, res.TextsHidden, err = withoutTexts(res.Content)
		if err != nil {
			return nil, err
		}
	}
	return &assistantv1beta1.GetShareResponse{Share: res}, nil
}

// DeleteShare deletes a link that the caller can delete.
func (s *Service) DeleteShare(ctx context.Context, req *assistantv1beta1.DeleteShareRequest) (*assistantv1beta1.DeleteShareResponse, error) {
	user, _, err := s.user(ctx)
	if err != nil {
		return nil, err
	}
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		return models.DeleteAssistantShare(tx, user, req.ShareId)
	})
	if err != nil {
		return nil, convertShareError(err)
	}
	return &assistantv1beta1.DeleteShareResponse{}, nil
}

func convertShare(s *models.AssistantShare, user models.AssistantUser) *assistantv1beta1.Share {
	return &assistantv1beta1.Share{
		ShareId:   s.ID,
		Title:     string(s.Title),
		Content:   string(s.Content),
		Author:    s.Author,
		IsAuthor:  s.UserID == user.ID,
		CanDelete: s.CanBeDeletedBy(user),
		CreatedAt: timestamppb.New(s.CreatedAt),
	}
}

func convertShareError(err error) error {
	if errors.Is(err, models.ErrNotFound) {
		return status.Error(codes.NotFound, "Link not found.")
	}
	return err
}
