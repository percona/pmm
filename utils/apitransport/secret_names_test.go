// Copyright (C) 2023 Percona LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package apitransport

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	_ "github.com/percona/pmm/api/agentlocal/v1"
	extensionsv1 "github.com/percona/pmm/api/extensions/v1"
	_ "github.com/percona/pmm/api/inventory/v1"
	_ "github.com/percona/pmm/api/management/v1"
	_ "github.com/percona/pmm/api/server/v1"
)

// sensitiveFieldNames adds the fields annotated as sensitive in messages and the ones nested in them,
// as their JSON names by their proto names.
func sensitiveFieldNames(messages protoreflect.MessageDescriptors, names map[string]string) {
	for i := range messages.Len() {
		message := messages.Get(i)
		fields := message.Fields()
		for j := range fields.Len() {
			field := fields.Get(j)
			if proto.HasExtension(field.Options(), extensionsv1.E_Sensitive) {
				names[string(field.Name())] = field.JSONName()
			}
		}
		sensitiveFieldNames(message.Messages(), names)
	}
}

func TestIsSecretName(t *testing.T) {
	t.Parallel()

	for name, expected := range map[string]bool{
		"password":       true,
		"agent_password": true,
		"AgentPassword":  true,
		"auth_token":     true,
		"client_secret":  true,
		"tls_key":        true,
		"tlsKey":         true,
		"key":            true,
		"valkey":         false,
		"keys":           false,
		"username":       false,
	} {
		assert.Equal(t, expected, isSecretName(name), "field %s", name)
	}
}

// TestIsSecretNameCoversSensitiveAPIFields checks isSecretName against the fields the APIs called
// through these transports annotate as sensitive.
func TestIsSecretNameCoversSensitiveAPIFields(t *testing.T) {
	t.Parallel()

	// Annotated as sensitive, but an identifier or a public certificate rather than a secret.
	shown := []string{"azure_client_id", "tls_cert", "username"}

	names := make(map[string]string)
	for _, pkg := range []protoreflect.FullName{"inventory.v1", "management.v1", "server.v1", "agentlocal.v1"} {
		files := 0
		protoregistry.GlobalFiles.RangeFilesByPackage(pkg, func(file protoreflect.FileDescriptor) bool {
			files++
			sensitiveFieldNames(file.Messages(), names)

			return true
		})
		require.NotZero(t, files, "no descriptors registered for package %s", pkg)
	}
	require.Contains(t, names, "password", "the sensitive annotation is expected to be found")

	for name, jsonName := range names {
		if slices.Contains(shown, name) {
			continue
		}
		assert.True(t, isSecretName(name), "field %s is annotated as sensitive: redact it, or list it as shown", name)
		// The name a server which does not marshal with proto names would send.
		assert.True(t, isSecretName(jsonName), "field %s is not redacted under its JSON name %s", name, jsonName)
	}
	for _, name := range shown {
		assert.Contains(t, names, name, "field %s is listed as shown, but no longer annotated as sensitive", name)
		assert.False(t, isSecretName(name), "field %s is listed as shown, but redacted", name)
		assert.False(t, isSecretName(names[name]), "field %s is listed as shown, but redacted as %s", name, names[name])
	}
}
