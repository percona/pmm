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

package om

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
)

// settingsPrincipal is the recorded actor for a settings change until caller identity is wired in.
const settingsPrincipal = "operator"

// settingScope validates the request scope selectors and returns the target: at most one of
// project_id or cluster_id, each non-empty when set, and a project must be live.
func (s *Service) settingScope(projectID, clusterID *string) (models.OmSettingTarget, error) {
	if projectID != nil && clusterID != nil {
		return models.OmSettingTarget{}, status.Error(codes.InvalidArgument, "set only one of cluster_id or project_id")
	}
	switch {
	case projectID != nil:
		if *projectID == "" {
			return models.OmSettingTarget{}, status.Error(codes.InvalidArgument, "project_id must not be empty")
		}
		live, err := models.OmProjectIsLive(s.db.Querier, *projectID)
		if err != nil {
			return models.OmSettingTarget{}, status.Error(codes.Internal, err.Error())
		}
		if !live {
			return models.OmSettingTarget{}, status.Error(codes.InvalidArgument, "project_id is not a live project")
		}
		return models.ProjectSettingTarget(*projectID), nil
	case clusterID != nil:
		if *clusterID == "" {
			return models.OmSettingTarget{}, status.Error(codes.InvalidArgument, "cluster_id must not be empty")
		}
		return models.ClusterSettingTarget(*clusterID), nil
	default:
		return models.GlobalSettingTarget(), nil
	}
}

// GetSettings resolves the Operations policy settings for a scope, withholding admin-only values.
func (s *Service) GetSettings(_ context.Context, req *omv1.GetSettingsRequest) (*omv1.GetSettingsResponse, error) {
	settings, err := s.resolveSettings(req.ProjectId, req.ClusterId)
	if err != nil {
		return nil, err
	}
	return &omv1.GetSettingsResponse{Settings: omSettingsToProto(settings, false)}, nil
}

// GetAdminSettings resolves the Operations policy settings for a scope, admin-only values included.
func (s *Service) GetAdminSettings(_ context.Context, req *omv1.GetAdminSettingsRequest) (*omv1.GetAdminSettingsResponse, error) {
	settings, err := s.resolveSettings(req.ProjectId, req.ClusterId)
	if err != nil {
		return nil, err
	}
	return &omv1.GetAdminSettingsResponse{Settings: omSettingsToProto(settings, true)}, nil
}

// resolveSettings resolves the settings for the scope the request selectors name.
func (s *Service) resolveSettings(projectID, clusterID *string) ([]models.OmEffectiveSetting, error) {
	target, err := s.settingScope(projectID, clusterID)
	if err != nil {
		return nil, err
	}
	settings, err := models.GetOmSettings(s.db.Querier, s.settingsRegistry, target)
	if err != nil {
		return nil, settingsError(err, codes.Internal)
	}
	return settings, nil
}

// UpdateSettings validates and applies a batch of settings changes for a scope, then returns the
// settings as they now stand.
func (s *Service) UpdateSettings(ctx context.Context, req *omv1.UpdateSettingsRequest) (*omv1.UpdateSettingsResponse, error) {
	target, err := s.settingScope(req.ProjectId, req.ClusterId)
	if err != nil {
		return nil, err
	}
	values, err := structToRawMap(req.GetValues())
	if err != nil {
		return nil, settingsError(err, codes.InvalidArgument)
	}
	for _, key := range slices.Sorted(maps.Keys(values)) {
		def, ok := s.settingsRegistry.Def(key)
		switch {
		case ok && def.Secret && key == backupCredentialsKey:
			return nil, status.Errorf(codes.InvalidArgument, "setting %s is secret, and UpdateSettings takes no secret; use UpdateBackupStorage", key)
		case ok && def.Secret:
			return nil, status.Errorf(codes.InvalidArgument, "setting %s is secret, and UpdateSettings takes no secret", key)
		}
	}
	err = models.UpdateOmSettings(ctx, s.db, s.settingsRegistry, target, nil, settingsPrincipal, values)
	if err != nil {
		return nil, settingsError(err, codes.InvalidArgument)
	}
	current, err := models.GetOmSettings(s.db.Querier, s.settingsRegistry, target)
	if err != nil {
		return nil, settingsError(err, codes.Internal)
	}
	return &omv1.UpdateSettingsResponse{Settings: omSettingsToProto(current, false)}, nil
}

// DeleteSettingOverride removes a scope's override for one setting.
func (s *Service) DeleteSettingOverride(ctx context.Context, req *omv1.DeleteSettingOverrideRequest) (*omv1.DeleteSettingOverrideResponse, error) {
	target, err := s.settingScope(req.ProjectId, req.ClusterId)
	if err != nil {
		return nil, err
	}
	removed, err := models.DeleteOmSettingOverride(ctx, s.db, s.settingsRegistry, target, settingsPrincipal, nil, req.GetKey())
	if err != nil {
		return nil, settingsError(err, codes.InvalidArgument)
	}
	return &omv1.DeleteSettingOverrideResponse{Removed: removed}, nil
}

// settingsError preserves an existing gRPC status or wraps a plain error with the given code.
func settingsError(err error, code codes.Code) error {
	_, ok := status.FromError(err)
	if ok {
		return err
	}
	return status.Error(code, err.Error())
}

// structToRawMap converts a protobuf Struct of changes into per-key JSON.
func structToRawMap(s *structpb.Struct) (map[string]json.RawMessage, error) {
	fields := s.GetFields()
	out := make(map[string]json.RawMessage, len(fields))
	for key := range fields {
		raw, err := json.Marshal(fields[key].AsInterface())
		if err != nil {
			return nil, err
		}
		out[key] = raw
	}
	return out, nil
}

// omSettingsToProto maps resolved settings to their proto form; a secret key carries no value, and an admin-only
// key carries one only when withAdminValues is set.
func omSettingsToProto(settings []models.OmEffectiveSetting, withAdminValues bool) []*omv1.OmSetting {
	out := make([]*omv1.OmSetting, 0, len(settings))
	for i := range settings {
		eff := settings[i]
		p := &omv1.OmSetting{
			Key:                eff.Key,
			Source:             sourceToProto(eff.Source),
			HasOverride:        eff.HasOverride,
			Secret:             eff.Secret,
			IsSet:              eff.IsSet,
			AdminOnly:          eff.AdminRead,
			ConvergesOntoHosts: eff.ConvergesOntoHosts,
		}
		if eff.Description != "" {
			p.Description = &eff.Description
		}
		if eff.Value != nil && !eff.Secret && (withAdminValues || !eff.AdminRead) {
			value, err := rawToValue(eff.Value)
			if err == nil {
				p.Value = value
			}
		}
		out = append(out, p)
	}
	return out
}

// rawToValue converts stored JSON into a protobuf Value.
func rawToValue(raw json.RawMessage) (*structpb.Value, error) {
	var decoded any
	err := json.Unmarshal(raw, &decoded)
	if err != nil {
		return nil, err
	}
	return structpb.NewValue(decoded)
}

func sourceToProto(source models.OmSettingSource) omv1.OmSettingSource {
	switch source {
	case models.OmSettingSourceCluster:
		return omv1.OmSettingSource_OM_SETTING_SOURCE_CLUSTER
	case models.OmSettingSourceGlobal:
		return omv1.OmSettingSource_OM_SETTING_SOURCE_GLOBAL
	case models.OmSettingSourceDefault:
		return omv1.OmSettingSource_OM_SETTING_SOURCE_DEFAULT
	case models.OmSettingSourceProject:
		return omv1.OmSettingSource_OM_SETTING_SOURCE_PROJECT
	default:
		return omv1.OmSettingSource_OM_SETTING_SOURCE_UNSPECIFIED
	}
}
