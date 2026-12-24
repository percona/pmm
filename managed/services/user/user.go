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

// Package user provides API for user related tasks.
package user

import (
	"context"
	"errors"
	"time"

	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gopkg.in/reform.v1"

	userv1 "github.com/percona/pmm/api/user/v1"
	"github.com/percona/pmm/managed/models"
)

const (
	// The sidebar lists starred dashboards with Grafana's search API, which returns up to 1000 by default.
	maxStarredDashboards = 1000
	// Grafana rejects longer dashboard UIDs.
	maxDashboardUIDLength = 40
)

// Service is responsible for user related APIs.
type Service struct {
	userv1.UnimplementedUserServiceServer

	db *reform.DB
	l  *logrus.Entry
	c  grafanaClient
}

type grafanaClient interface {
	GetUserID(ctx context.Context) (int, error)
}

// NewUserService return a user service.
func NewUserService(db *reform.DB, client grafanaClient) *Service {
	l := logrus.WithField("component", "user")

	s := Service{
		db: db,
		l:  l,

		c: client,
	}
	return &s
}

// GetUser creates a new user.
func (s *Service) GetUser(ctx context.Context, _ *userv1.GetUserRequest) (*userv1.GetUserResponse, error) {
	userID, err := s.c.GetUserID(ctx)
	if err != nil {
		return nil, err
	}

	userInfo, err := models.GetOrCreateUser(s.db.Querier, userID)
	if err != nil {
		return nil, err
	}

	resp := &userv1.GetUserResponse{
		UserId:                 uint32(userInfo.ID), //nolint:gosec // user ID is not expected to overflow uint32
		ProductTourCompleted:   userInfo.Tour,
		AlertingTourCompleted:  userInfo.AlertingTour,
		SnoozedPmmVersion:      userInfo.SnoozedPMMVersion,
		SnoozeCount:            uint32(userInfo.SnoozeCount), //nolint:gosec
		StarredDashboardsOrder: userInfo.StarredDashboardsOrder,
	}

	if userInfo.SnoozedAt != nil {
		resp.SnoozedAt = timestamppb.New(*userInfo.SnoozedAt)
	}

	return resp, nil
}

// UpdateUser updates data for given user.
func (s *Service) UpdateUser(ctx context.Context, req *userv1.UpdateUserRequest) (*userv1.UpdateUserResponse, error) {
	var starredDashboardsOrder *[]string
	order := req.GetStarredDashboardsOrder()
	if order != nil {
		err := validateStarredDashboardsOrder(order.GetValues())
		if err != nil {
			return nil, err
		}
		starredDashboardsOrder = new(order.GetValues())
	}

	userID, err := s.c.GetUserID(ctx)
	if err != nil {
		return nil, err
	}

	userInfo := &models.UserDetails{}
	e := s.db.InTransaction(func(tx *reform.TX) error {
		var err error
		userInfo, err = models.FindUser(tx.Querier, userID)
		if err != nil {
			if errors.Is(err, models.ErrNotFound) {
				return status.Errorf(codes.Unavailable, "User not found")
			}
			return err
		}

		params := &models.UpdateUserParams{
			UserID:                 userInfo.ID,
			Tour:                   req.ProductTourCompleted,
			AlertingTour:           req.AlertingTourCompleted,
			StarredDashboardsOrder: starredDashboardsOrder,
		}

		if req.SnoozedPmmVersion != nil {
			if *req.SnoozedPmmVersion != userInfo.SnoozedPMMVersion {
				params.SnoozedPMMVersion = req.SnoozedPmmVersion
				params.SnoozeCount = new(1)
			} else {
				params.SnoozeCount = new(userInfo.SnoozeCount + 1)
			}

			params.SnoozedAt = new(time.Now())
		}

		userInfo, err = models.UpdateUser(tx.Querier, params)
		if err != nil {
			return err
		}
		return nil
	})

	if e != nil {
		return nil, e
	}

	resp := &userv1.UpdateUserResponse{
		UserId:                 uint32(userInfo.ID), //nolint:gosec // user ID is not expected to overflow uint32
		ProductTourCompleted:   userInfo.Tour,
		AlertingTourCompleted:  userInfo.AlertingTour,
		SnoozedPmmVersion:      userInfo.SnoozedPMMVersion,
		SnoozeCount:            uint32(userInfo.SnoozeCount), //nolint:gosec
		StarredDashboardsOrder: userInfo.StarredDashboardsOrder,
	}

	if userInfo.SnoozedAt != nil {
		resp.SnoozedAt = timestamppb.New(*userInfo.SnoozedAt)
	}

	return resp, nil
}

func validateStarredDashboardsOrder(uids []string) error {
	if len(uids) > maxStarredDashboards {
		return status.Errorf(codes.InvalidArgument, "Too many starred dashboards: %d, the maximum is %d", len(uids), maxStarredDashboards)
	}

	seen := make(map[string]struct{}, len(uids))
	for _, uid := range uids {
		if uid == "" {
			return status.Error(codes.InvalidArgument, "Empty dashboard UID in the starred dashboards order")
		}
		if len(uid) > maxDashboardUIDLength {
			return status.Errorf(codes.InvalidArgument, "Dashboard UID longer than %d characters in the starred dashboards order", maxDashboardUIDLength)
		}
		if _, ok := seen[uid]; ok {
			return status.Errorf(codes.InvalidArgument, "Dashboard UID '%s' appears twice in the starred dashboards order", uid)
		}
		seen[uid] = struct{}{}
	}

	return nil
}

// ListUsers lists all users and their details.
func (s *Service) ListUsers(_ context.Context, _ *userv1.ListUsersRequest) (*userv1.ListUsersResponse, error) {
	userRoles, err := models.ListUsers(s.db.Querier)
	if err != nil {
		return nil, err
	}

	resp := &userv1.ListUsersResponse{
		Users: make([]*userv1.ListUsersResponse_UserDetail, 0, len(userRoles)),
	}
	for userID, roleIDs := range userRoles {
		resp.Users = append(resp.Users, &userv1.ListUsersResponse_UserDetail{
			UserId:  uint32(userID),
			RoleIds: roleIDs,
		})
	}

	return resp, nil
}
