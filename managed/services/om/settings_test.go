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
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"gopkg.in/reform.v1"
	"gopkg.in/reform.v1/dialects/postgresql"

	omv1 "github.com/percona/pmm/api/om/v1"
	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/utils/encryption"
	"github.com/percona/pmm/managed/utils/testdb"
)

func settingsService(t *testing.T) *Service {
	t.Helper()
	t.Setenv(encryption.CustomEncryptionKeyPathEnvVar, filepath.Join(t.TempDir(), "encryption.key"))
	sqlDB := testdb.Open(t, models.SkipFixtures, nil)
	t.Cleanup(func() { assert.NoError(t, sqlDB.Close()) })
	db := reform.NewDB(sqlDB, postgresql.Dialect, reform.NewPrintfLogger(t.Logf))

	reg := models.NewOmSettingsRegistry()
	require.NoError(t, reg.Register(models.OmSettingDef{
		Key: "retention_days", Default: json.RawMessage(`7`),
		Scopes:   []models.OmSettingScope{models.OmSettingGlobal, models.OmSettingCluster},
		Validate: func(v json.RawMessage) error { var n int; return json.Unmarshal(v, &n) },
	}))
	return &Service{db: db, l: logrus.WithField("test", t.Name()), settingsRegistry: reg}
}

func TestSettingsScope(t *testing.T) {
	s := settingsService(t)
	ctx := t.Context()

	t.Run("both cluster_id and project_id is rejected", func(t *testing.T) {
		cid, pid := "c", "p"
		_, err := s.GetSettings(ctx, &omv1.GetSettingsRequest{ClusterId: &cid, ProjectId: &pid})
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("empty project_id is rejected", func(t *testing.T) {
		empty := ""
		_, err := s.GetSettings(ctx, &omv1.GetSettingsRequest{ProjectId: &empty})
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
	})

	t.Run("a non-live project is rejected", func(t *testing.T) {
		dead := uuid.New().String()
		_, err := s.GetSettings(ctx, &omv1.GetSettingsRequest{ProjectId: &dead})
		assert.Equal(t, codes.InvalidArgument, status.Code(err))
	})
}

func findSetting(settings []*omv1.OmSetting, key string) *omv1.OmSetting {
	for _, s := range settings {
		if s.GetKey() == key {
			return s
		}
	}
	return nil
}

func TestSettingsHandler(t *testing.T) {
	svc := settingsService(t)
	ctx := t.Context()

	got, err := svc.GetSettings(ctx, &omv1.GetSettingsRequest{})
	require.NoError(t, err)
	ret := findSetting(got.GetSettings(), "retention_days")
	require.NotNil(t, ret)
	assert.Equal(t, omv1.OmSettingSource_OM_SETTING_SOURCE_DEFAULT, ret.GetSource())
	assert.InEpsilon(t, 7.0, ret.GetValue().GetNumberValue(), 0)

	values, err := structpb.NewStruct(map[string]any{"retention_days": 30})
	require.NoError(t, err)
	updated, err := svc.UpdateSettings(ctx, &omv1.UpdateSettingsRequest{Values: values})
	require.NoError(t, err)
	ret = findSetting(updated.GetSettings(), "retention_days")
	require.NotNil(t, ret)
	assert.Equal(t, omv1.OmSettingSource_OM_SETTING_SOURCE_GLOBAL, ret.GetSource())
	assert.True(t, ret.GetHasOverride())
	assert.InEpsilon(t, 30.0, ret.GetValue().GetNumberValue(), 0)

	t.Run("unknown key is rejected", func(t *testing.T) {
		bad, err := structpb.NewStruct(map[string]any{"nope": 1})
		require.NoError(t, err)
		_, err = svc.UpdateSettings(ctx, &omv1.UpdateSettingsRequest{Values: bad})
		require.Error(t, err)
	})

	t.Run("deleting the override reverts to default", func(t *testing.T) {
		resp, err := svc.DeleteSettingOverride(ctx, &omv1.DeleteSettingOverrideRequest{Key: "retention_days"})
		require.NoError(t, err)
		assert.True(t, resp.GetRemoved())
		got, err := svc.GetSettings(ctx, &omv1.GetSettingsRequest{})
		require.NoError(t, err)
		assert.Equal(t, omv1.OmSettingSource_OM_SETTING_SOURCE_DEFAULT, findSetting(got.GetSettings(), "retention_days").GetSource())
	})
}

func TestSettingsAdminRead(t *testing.T) {
	svc := settingsService(t)
	ctx := t.Context()
	global := []models.OmSettingScope{models.OmSettingGlobal}
	require.NoError(t, svc.settingsRegistry.Register(models.OmSettingDef{Key: "location", Scopes: global, AdminRead: true}))
	require.NoError(t, svc.settingsRegistry.Register(models.OmSettingDef{Key: "token", Scopes: global, Secret: true}))

	values, err := structpb.NewStruct(map[string]any{"location": "bucket-canary"})
	require.NoError(t, err)
	updated, err := svc.UpdateSettings(ctx, &omv1.UpdateSettingsRequest{Values: values})
	require.NoError(t, err)
	assert.Nil(t, findSetting(updated.GetSettings(), "location").GetValue(), "the write's reply withholds the value too")
	values, err = structpb.NewStruct(map[string]any{"token": "token-canary"})
	require.NoError(t, err)
	_, err = svc.UpdateSettings(ctx, &omv1.UpdateSettingsRequest{Values: values})
	assert.Equal(t, status.Error(codes.InvalidArgument, "setting token is secret, and UpdateSettings takes no secret"), err)
	require.NoError(t, models.UpdateOmSettings(ctx, svc.db, svc.settingsRegistry, models.GlobalSettingTarget(), nil, "admin",
		map[string]json.RawMessage{"token": json.RawMessage(`"token-canary"`)}))
	var secretID string
	require.NoError(t, svc.db.QueryRow("SELECT value->>'secret_id' FROM om_settings WHERE key = 'token'").Scan(&secretID))
	require.NotEmpty(t, secretID)

	viewer, err := svc.GetSettings(ctx, &omv1.GetSettingsRequest{})
	require.NoError(t, err)
	location := findSetting(viewer.GetSettings(), "location")
	require.NotNil(t, location)
	assert.True(t, location.GetAdminOnly())
	assert.True(t, location.GetIsSet())
	assert.True(t, location.GetHasOverride())
	assert.Equal(t, omv1.OmSettingSource_OM_SETTING_SOURCE_GLOBAL, location.GetSource())
	assert.Nil(t, location.GetValue(), "GetSettings withholds an admin-only value")
	assert.False(t, findSetting(viewer.GetSettings(), "retention_days").GetAdminOnly())

	admin, err := svc.GetAdminSettings(ctx, &omv1.GetAdminSettingsRequest{})
	require.NoError(t, err)
	location = findSetting(admin.GetSettings(), "location")
	require.NotNil(t, location)
	assert.True(t, location.GetAdminOnly())
	assert.Equal(t, "bucket-canary", location.GetValue().GetStringValue())
	token := findSetting(admin.GetSettings(), "token")
	require.NotNil(t, token)
	assert.True(t, token.GetSecret())
	assert.True(t, token.GetIsSet())
	assert.Nil(t, token.GetValue())

	for name, msg := range map[string]proto.Message{"GetSettings": viewer, "GetAdminSettings": admin} {
		out, err := protojson.Marshal(msg)
		require.NoError(t, err)
		assert.NotContains(t, string(out), "token-canary", "%s returned a secret value", name)
		assert.NotContains(t, string(out), secretID, "%s returned a secret reference", name)
	}
	viewerOut, err := protojson.Marshal(viewer)
	require.NoError(t, err)
	assert.NotContains(t, string(viewerOut), "bucket-canary")
}

func TestSettingsConvergingKey(t *testing.T) {
	svc := settingsService(t)
	ctx := t.Context()
	require.NoError(t, svc.settingsRegistry.Register(models.OmSettingDef{
		Key: "storage", Scopes: []models.OmSettingScope{models.OmSettingGlobal}, ConvergesOntoHosts: true,
	}))

	values, err := structpb.NewStruct(map[string]any{"storage": "x"})
	require.NoError(t, err)
	_, err = svc.UpdateSettings(ctx, &omv1.UpdateSettingsRequest{Values: values})
	assert.Equal(t, status.Error(codes.InvalidArgument, "setting storage changes only through its operation"), err)
	_, err = svc.DeleteSettingOverride(ctx, &omv1.DeleteSettingOverrideRequest{Key: "storage"})
	assert.Equal(t, status.Error(codes.InvalidArgument, "setting storage changes only through its operation"), err)

	got, err := svc.GetSettings(ctx, &omv1.GetSettingsRequest{})
	require.NoError(t, err)
	assert.True(t, findSetting(got.GetSettings(), "storage").GetConvergesOntoHosts())
	assert.False(t, findSetting(got.GetSettings(), "retention_days").GetConvergesOntoHosts())
}
