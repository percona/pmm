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

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	assistantv1beta1 "github.com/percona/pmm/api/assistant/v1beta1"
	"github.com/percona/pmm/managed/models"
)

// ListPins returns the caller's pins in their order.
func (s *Service) ListPins(ctx context.Context, _ *assistantv1beta1.ListPinsRequest) (*assistantv1beta1.ListPinsResponse, error) {
	userID, err := s.callerID(ctx)
	if err != nil {
		return nil, err
	}
	pins, err := models.FindAssistantPins(s.db.WithContext(ctx), userID)
	if err != nil {
		return nil, err
	}
	return &assistantv1beta1.ListPinsResponse{Pins: convertPins(pins)}, nil
}

// CreatePin saves a new pin of the caller: of a block, or of a page.
func (s *Service) CreatePin(ctx context.Context, req *assistantv1beta1.CreatePinRequest) (*assistantv1beta1.CreatePinResponse, error) {
	userID, err := s.callerID(ctx)
	if err != nil {
		return nil, err
	}
	if req.PageId != "" {
		if req.Title != "" || req.Block != "" {
			return nil, status.Error(codes.InvalidArgument, "A pin has either a title and a block, or a page.")
		}
		return s.createPagePin(ctx, userID, req.PageId)
	}
	title, err := parseTitle(req.Title)
	if err != nil {
		return nil, err
	}
	var block map[string]json.RawMessage
	err = json.Unmarshal([]byte(req.Block), &block)
	if err != nil || len(block) == 0 {
		return nil, status.Error(codes.InvalidArgument, "The block must be a JSON object.")
	}

	var pin *models.AssistantPin
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		pin, err = models.CreateAssistantPin(tx, userID, title, models.AssistantText(req.Block))
		return err
	})
	if err != nil {
		return nil, convertPinError(err)
	}
	return &assistantv1beta1.CreatePinResponse{Pin: convertPin(pin)}, nil
}

func (s *Service) createPagePin(ctx context.Context, userID int, pageID string) (*assistantv1beta1.CreatePinResponse, error) {
	var pin *models.AssistantPin
	err := s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		pin, err = models.CreateAssistantPagePin(tx, userID, pageID)
		return err
	})
	if errors.Is(err, models.ErrNotFound) {
		return nil, convertPageError(err)
	}
	if err != nil {
		return nil, convertPinError(err)
	}
	return &assistantv1beta1.CreatePinResponse{Pin: convertPin(pin)}, nil
}

// RenamePin changes the title of one of the caller's pins.
func (s *Service) RenamePin(ctx context.Context, req *assistantv1beta1.RenamePinRequest) (*assistantv1beta1.RenamePinResponse, error) {
	userID, err := s.callerID(ctx)
	if err != nil {
		return nil, err
	}
	title, err := parseTitle(req.Title)
	if err != nil {
		return nil, err
	}

	var pin *models.AssistantPin
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		pin, err = models.RenameAssistantPin(tx, userID, req.PinId, title)
		return err
	})
	if err != nil {
		return nil, convertPinError(err)
	}
	return &assistantv1beta1.RenamePinResponse{Pin: convertPin(pin)}, nil
}

// ReorderPins changes the order of the caller's pins.
func (s *Service) ReorderPins(ctx context.Context, req *assistantv1beta1.ReorderPinsRequest) (*assistantv1beta1.ReorderPinsResponse, error) {
	userID, err := s.callerID(ctx)
	if err != nil {
		return nil, err
	}

	var pins []*models.AssistantPin
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		var err error
		pins, err = models.ReorderAssistantPins(tx, userID, req.PinIds)
		return err
	})
	if err != nil {
		return nil, convertPinError(err)
	}
	return &assistantv1beta1.ReorderPinsResponse{Pins: convertPins(pins)}, nil
}

// DeletePin deletes one of the caller's pins.
func (s *Service) DeletePin(ctx context.Context, req *assistantv1beta1.DeletePinRequest) (*assistantv1beta1.DeletePinResponse, error) {
	userID, err := s.callerID(ctx)
	if err != nil {
		return nil, err
	}
	err = s.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error {
		return models.DeleteAssistantPin(tx, userID, req.PinId)
	})
	if err != nil {
		return nil, convertPinError(err)
	}
	return &assistantv1beta1.DeletePinResponse{}, nil
}

func convertPins(pins []*models.AssistantPin) []*assistantv1beta1.Pin {
	res := make([]*assistantv1beta1.Pin, 0, len(pins))
	for _, p := range pins {
		res = append(res, convertPin(p))
	}
	return res
}

func convertPin(p *models.AssistantPin) *assistantv1beta1.Pin {
	res := &assistantv1beta1.Pin{
		PinId:     p.ID,
		Title:     string(p.Title),
		Block:     string(p.Block),
		CreatedAt: timestamppb.New(p.CreatedAt),
	}
	if p.Page != nil {
		res.Title, res.Page = string(p.Page.Title), convertPage(p.Page)
	}
	return res
}

func convertPinError(err error) error {
	switch {
	case errors.Is(err, models.ErrNotFound):
		return status.Error(codes.NotFound, "Pin not found.")
	case errors.Is(err, models.ErrAssistantPinsFull):
		return status.Errorf(codes.FailedPrecondition, "You can have %d pins. Remove one first.", models.MaxAssistantPins)
	case errors.Is(err, models.ErrAssistantPinsChanged):
		return status.Error(codes.Aborted, "Your pins changed somewhere else. Refresh the page.")
	case errors.Is(err, models.ErrAssistantPinOfPage):
		return status.Error(codes.InvalidArgument, "Rename the page instead.")
	default:
		return err
	}
}
