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
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	goversion "github.com/hashicorp/go-version"
)

// pbmConfigVersionPrefix names the scheme of a PBM configuration version and digest.
const pbmConfigVersionPrefix = "v1:"

// pbmOldestConfigured is the oldest PBM release PMM configures.
const pbmOldestConfigured = "2.17.0"

// pbmBackupOplogSpanMin makes a logical backup save one oplog chunk unless it runs longer than a day.
const pbmBackupOplogSpanMin = 1440

// The releases backup.oplogSpanMin is rendered for, the first included and the second not.
const (
	pbmOplogSpanFrom  = "2.11.0"
	pbmOplogSpanUntil = "2.18.0"
)

// pbmCompatibleRegion is the region an S3-compatible storage stored without one renders.
const pbmCompatibleRegion = "us-east-1"

// pbmMaskedValue is how PBM prints a stored secret.
const pbmMaskedValue = "***"

// The states a reduced PBM configuration gives a secret key.
const (
	pbmSecretSet    = "set"
	pbmSecretNotSet = "not_set"
)

// pbmPathSegmentRE is what a path template variable may fill a segment with.
var pbmPathSegmentRE = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// pbmCatalogueKey is a PBM configuration key PMM renders.
type pbmCatalogueKey struct {
	// since is the oldest PBM release known to accept the key.
	since string
}

// pbmCatalogue lists every PBM configuration key PMM renders; PBM fills every other key with its default.
var pbmCatalogue = map[string]pbmCatalogueKey{
	"storage.type":              {since: pbmOldestConfigured},
	"storage.s3.region":         {since: pbmOldestConfigured},
	"storage.s3.bucket":         {since: pbmOldestConfigured},
	"storage.s3.prefix":         {since: pbmOldestConfigured},
	"storage.s3.endpointUrl":    {since: pbmOldestConfigured},
	"storage.s3.forcePathStyle": {since: pbmOldestConfigured},
	"storage.filesystem.path":   {since: pbmOldestConfigured},
	"pitr.enabled":              {since: pbmOldestConfigured},
	"backup.oplogSpanMin":       {since: pbmOplogSpanFrom},
}

// pbmConfigSecrets are each storage type's secret keys, dotted under storage.<type>: a scan reports each as set or not
// set, and PMM never stores or hashes one.
var pbmConfigSecrets = map[string][]string{
	"s3": {
		"credentials.access-key-id", "credentials.secret-access-key", "credentials.session-token",
		"serverSideEncryption.sseCustomerKey",
	},
	"filesystem": {},
}

// pbmSecretKey reports whether a dotted PBM configuration key is one of its storage type's secret keys.
func pbmSecretKey(path string) bool {
	rest, ok := strings.CutPrefix(path, "storage.")
	if !ok {
		return false
	}
	storageType, key, ok := strings.Cut(rest, ".")
	return ok && slices.Contains(pbmConfigSecrets[storageType], key)
}

// pbmPathVars are the values a path template's variables fill.
type pbmPathVars struct {
	ProjectID   string `json:"project_id"`
	ClusterID   string `json:"cluster_id"`
	ReplSet     string `json:"replset"`
	ClusterName string `json:"cluster_name"`
	ProjectName string `json:"project_name"`
}

// value returns the value a template variable fills.
func (v pbmPathVars) value(name string) string {
	return map[string]string{
		"project_id": v.ProjectID, "cluster_id": v.ClusterID, "replset": v.ReplSet,
		"cluster_name": v.ClusterName, "project_name": v.ProjectName,
	}[name]
}

// pbmRenderInput is everything a PBM configuration is rendered from, a fixed prefix in place of the path template; the
// caller resolves it.
type pbmRenderInput struct {
	Storage             backupStorage
	CredentialsSecretID string
	Vars                pbmPathVars
	PbmVersion          string
	FixedPrefix         string
}

// pbmRendered is a rendered PBM configuration, which holds no storage key: the document, the dotted keys it writes and the
// id of the typed key the members get.
type pbmRendered struct {
	Document  map[string]any
	KeyRef    string
	Catalogue []string
	// SetSecrets are the secret keys PBM holds of a configuration that was applied with them.
	SetSecrets []string
}

// pbmCanonical is the form a PBM configuration version hashes.
type pbmCanonical struct {
	Document map[string]any `json:"document"`
	Secrets  []string       `json:"secrets"`
}

// renderPbmConfig renders the PBM configuration PMM owns for a cluster, refusing what it cannot render rather than
// dropping it; its errors name a field or a rule, never a value.
func renderPbmConfig(in pbmRenderInput) (pbmRendered, error) {
	target, err := goversion.NewVersion(in.PbmVersion)
	if err != nil {
		return pbmRendered{}, fmt.Errorf("'%s' is not a PBM release", in.PbmVersion)
	}
	if target.LessThan(goversion.Must(goversion.NewVersion(pbmOldestConfigured))) {
		return pbmRendered{}, fmt.Errorf("PBM %s on cluster %s is older than %s, the oldest release PMM configures",
			in.PbmVersion, in.Vars.ClusterID, pbmOldestConfigured)
	}
	err = in.Storage.validate(true)
	if err != nil {
		return pbmRendered{}, fmt.Errorf("the backup storage is invalid: %w", err)
	}
	prefix := in.FixedPrefix
	if prefix == "" {
		prefix, err = expandPathTemplate(cmp.Or(in.Storage.PathTemplate, defaultBackupPathTemplate), in.Vars)
		if err != nil {
			return pbmRendered{}, err
		}
	}
	storage := map[string]any{}
	document := map[string]any{"storage": storage, "pitr": map[string]any{"enabled": false}}
	if !target.LessThan(goversion.Must(goversion.NewVersion(pbmOplogSpanFrom))) &&
		target.LessThan(goversion.Must(goversion.NewVersion(pbmOplogSpanUntil))) {
		document["backup"] = map[string]any{"oplogSpanMin": pbmBackupOplogSpanMin}
	}
	switch in.Storage.Type {
	case storageTypeS3, storageTypeS3Compatible:
		storage["type"] = "s3"
		s3 := map[string]any{"bucket": in.Storage.S3.Bucket, "prefix": prefix, "region": in.Storage.S3.Region}
		if in.Storage.Type == storageTypeS3Compatible {
			s3["endpointUrl"] = in.Storage.S3.Endpoint
			s3["forcePathStyle"] = true
			s3["region"] = cmp.Or(in.Storage.S3.Region, pbmCompatibleRegion)
		}
		storage["s3"] = s3
		err = pbmCheckKeySource(in)
		if err != nil {
			return pbmRendered{}, err
		}
	case storageTypeFilesystem:
		if in.CredentialsSecretID != "" {
			return pbmRendered{}, errors.New("a filesystem storage takes no storage keys")
		}
		storage["type"] = storageTypeFilesystem
		storage["filesystem"] = map[string]any{"path": path.Join(in.Storage.Filesystem.Path, prefix)}
	default:
		return pbmRendered{}, errors.New("type must be s3, s3_compatible or filesystem")
	}
	catalogue, err := pbmCheckCatalogue(document, target, in.PbmVersion)
	if err != nil {
		return pbmRendered{}, err
	}
	return pbmRendered{Document: document, KeyRef: in.CredentialsSecretID, Catalogue: catalogue}, nil
}

// pbmCheckCatalogue returns the sorted keys a render writes, refusing a key outside the catalogue or newer than the
// target release, and a storage key.
func pbmCheckCatalogue(document map[string]any, target *goversion.Version, release string) ([]string, error) {
	catalogue := pbmLeafKeys("", document)
	for _, key := range catalogue {
		if pbmSecretKey(key) {
			return nil, fmt.Errorf("PBM key %s is a storage key, which PMM never writes to PBM's configuration", key)
		}
	}
	slices.Sort(catalogue)
	for _, key := range catalogue {
		def, ok := pbmCatalogue[key]
		if !ok {
			return nil, fmt.Errorf("PBM key %s is not in the catalogue", key)
		}
		if target.LessThan(goversion.Must(goversion.NewVersion(def.since))) {
			return nil, fmt.Errorf("PBM %s has no configuration key %s", release, key)
		}
	}
	return catalogue, nil
}

// pbmCheckKeySource refuses an S3 storage whose credential source does not match whether it has typed keys.
func pbmCheckKeySource(in pbmRenderInput) error {
	typed := in.Storage.CredentialSource == credentialSourcePMM
	if typed && in.CredentialsSecretID == "" {
		return errors.New("the storage keys are not set")
	}
	if !typed && in.CredentialsSecretID != "" {
		return errors.New("credential source host takes no storage keys")
	}
	return nil
}

// expandPathTemplate fills a validated path template's variables, refusing a value that would not stay one path segment.
func expandPathTemplate(template string, vars pbmPathVars) (string, error) {
	segments := strings.Split(template, "/")
	for i, segment := range segments {
		var filled strings.Builder
		var first string
		for rest := segment; rest != ""; {
			open := strings.IndexByte(rest, '{')
			if open < 0 {
				filled.WriteString(rest)
				break
			}
			filled.WriteString(rest[:open])
			closing := strings.IndexByte(rest[open:], '}')
			if closing < 0 {
				return "", errors.New("path_template has a variable without its closing brace")
			}
			closing += open
			name := rest[open+1 : closing]
			value := vars.value(name)
			if !pbmPathSegmentRE.MatchString(value) {
				return "", pbmPathError(vars, name)
			}
			first = cmp.Or(first, name)
			filled.WriteString(value)
			rest = rest[closing+1:]
		}
		if filled.String() == "." || filled.String() == ".." {
			return "", pbmPathError(vars, first)
		}
		segments[i] = filled.String()
	}
	return strings.Join(segments, "/"), nil
}

// pbmPathError refuses a template variable whose value a path segment cannot carry.
func pbmPathError(vars pbmPathVars, name string) error {
	return fmt.Errorf("the storage path of cluster %s cannot be built: {%s} holds characters a path cannot carry",
		vars.ClusterID, name)
}

// pbmLeafKeys returns the dotted keys of a document's leaves.
func pbmLeafKeys(prefix string, document map[string]any) []string {
	keys := make([]string, 0, len(document))
	for key, value := range document {
		if nested, ok := value.(map[string]any); ok {
			keys = append(keys, pbmLeafKeys(prefix+key+".", nested)...)
			continue
		}
		keys = append(keys, prefix+key)
	}
	return keys
}

// version returns the desired version of a render: a hash of its keys and the typed key's id, never of a key's value.
func (r pbmRendered) version() (string, error) {
	secrets := []string{}
	if r.KeyRef != "" {
		secrets = append(secrets, r.KeyRef)
	}
	return pbmDigest(pbmCanonical{Document: pbmPublicDocument(r.Document, ""), Secrets: secrets})
}

// pbmPublicDocument returns a copy of a document holding only its catalogued non-secret keys, the only form PMM hashes
// or stores.
func pbmPublicDocument(document map[string]any, prefix string) map[string]any {
	public := make(map[string]any, len(document))
	for key, value := range document {
		if nested, ok := value.(map[string]any); ok {
			child := pbmPublicDocument(nested, prefix+key+".")
			if len(child) > 0 {
				public[key] = child
			}
			continue
		}
		_, catalogued := pbmCatalogue[prefix+key]
		if catalogued && !pbmSecretKey(prefix+key) {
			public[key] = value
		}
	}
	return public
}

// reduced returns the render in the form a scan reduces PBM's configuration to, each secret key as set or not set.
func (r pbmRendered) reduced() map[string]any {
	reduced := map[string]any{}
	document := pbmPublicDocument(r.Document, "")
	for _, key := range pbmLeafKeys("", document) {
		if !strings.HasPrefix(key, "storage.") {
			reduced[key] = pbmLeaf(document, key)
		}
	}
	storage, _ := document["storage"].(map[string]any)
	storageType, _ := storage["type"].(string)
	block, _ := storage[storageType].(map[string]any)
	fields := map[string]any{}
	for _, key := range pbmLeafKeys("", block) {
		fields[key] = pbmLeaf(block, key)
	}
	secrets := map[string]any{}
	for _, key := range pbmConfigSecrets[storageType] {
		secrets[key] = pbmSecretNotSet
		if slices.Contains(r.SetSecrets, "storage."+storageType+"."+key) {
			secrets[key] = pbmSecretSet
		}
	}
	reduced["storage"] = map[string]any{"type": storageType, "fields": fields, "secrets": secrets}
	return reduced
}

// observable returns the digest a scan of this render, applied, reads back.
func (r pbmRendered) observable() (string, error) {
	return pbmObservedDigest(r.Catalogue, r.reduced())
}

// pbmObservedDigest hashes a reduced PBM configuration over the keys a render writes and its storage type's secret
// states, so keys PBM fills with defaults and secret values never count.
func pbmObservedDigest(catalogue []string, reduced map[string]any) (string, error) {
	storage, _ := reduced["storage"].(map[string]any)
	storageType, _ := storage["type"].(string)
	fields, _ := storage["fields"].(map[string]any)
	secrets, _ := storage["secrets"].(map[string]any)
	view := map[string]any{}
	for _, key := range catalogue {
		var value any
		var ok bool
		switch {
		case pbmSecretKey(key):
			continue
		case key == "storage.type":
			value, ok = storageType, storage != nil
		case strings.HasPrefix(key, "storage."+storageType+"."):
			value, ok = fields[strings.TrimPrefix(key, "storage."+storageType+".")]
		case strings.HasPrefix(key, "storage."):
		default:
			value, ok = reduced[key]
		}
		if ok {
			view[key] = value
		}
	}
	for _, key := range pbmConfigSecrets[storageType] {
		state := pbmSecretNotSet
		if secrets[key] == pbmSecretSet {
			state = pbmSecretSet
		}
		view["storage."+storageType+"."+key] = state
	}
	return pbmDigest(view)
}

// pbmDigest returns the versioned sha256 of a value's JSON, which encoding/json writes with sorted keys.
func pbmDigest(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("failed to encode the PBM configuration: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return pbmConfigVersionPrefix + hex.EncodeToString(sum[:]), nil
}

// pbmLeaf returns the value at a dotted key of a document.
func pbmLeaf(document map[string]any, key string) any {
	head, rest, nested := strings.Cut(key, ".")
	if !nested {
		return document[head]
	}
	child, _ := document[head].(map[string]any)
	return pbmLeaf(child, rest)
}
