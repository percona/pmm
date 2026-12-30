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
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// The backup settings keys.
const (
	backupEnabledKey     = "backup.enabled"
	backupAllowedKey     = "backup.allowed"
	backupStorageKey     = "backup.storage"
	backupCredentialsKey = "backup.storage.credentials"
	backupPolicyKey      = "backup.policy"
	backupPausedKey      = "backup.schedules_paused"
)

// backupPolicyNone is backup.policy's value for no policy; at a project or a cluster it switches an inherited one off.
const backupPolicyNone = "none"

// Storage types and credential sources as backup.storage stores them.
const (
	storageTypeS3           = "s3"
	storageTypeS3Compatible = "s3_compatible"
	storageTypeFilesystem   = "filesystem"
	credentialSourceHost    = "host"
	credentialSourcePMM     = "pmm"
)

// Why a cluster's backup storage cannot be used yet.
const (
	backupStorageNotSet     = "storage_not_set"
	backupCredentialsNotSet = "credentials_not_set"
	backupTypedKeysClosed   = "typed_keys_closed"
	backupNotManaged        = "not_managed"
	backupStorageInvalid    = "storage_invalid"
)

const (
	defaultBackupPathTemplate = "{project_id}/{cluster_id}"
	maxBackupStorageBytes     = 4096
	maxFilesystemPathBytes    = 1024
	maxPathTemplateBytes      = 256
	maxAccessKeyIDLen         = 128
	maxSecretAccessKeyLen     = 256
	redactedCredentials       = "***"
)

var (
	awsRegionRE        = regexp.MustCompile(`^[a-z]{2}-[a-z-]+-\d+$`)
	compatibleRegionRE = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)
	bucketRE           = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)*$`)
	bucketIPRE         = regexp.MustCompile(`^\d+(?:\.\d+){3}$`)
	templateVariables  = []string{"project_id", "cluster_id", "replset", "cluster_name", "project_name"}
	errNotJSONObject   = errors.New("the value must be a JSON object")
	errCredentialsJSON = errors.New("typed storage keys are never marshalled")
)

// errStoredKeysClosed refuses to read stored typed keys while typed keys are closed.
var errStoredKeysClosed = errors.New("typed storage keys are closed")

// errStoredKeysInvalid refuses stored typed keys that break the rules a typed key must keep.
var errStoredKeysInvalid = errors.New("the stored typed storage keys are invalid")

// errBackupStorageChanged refuses a resolution whose source scope changed while it was read.
var errBackupStorageChanged = errors.New("the backup storage changed while it was read")

// backupStorage is backup.storage's stored value.
type backupStorage struct {
	Type             string                   `json:"type"`
	S3               *backupStorageS3         `json:"s3,omitempty"`
	Filesystem       *backupStorageFilesystem `json:"filesystem,omitempty"`
	PathTemplate     string                   `json:"path_template,omitempty"`
	CredentialSource string                   `json:"credential_source,omitempty"`
}

// backupStorageS3 locates an S3 or S3-compatible bucket.
type backupStorageS3 struct {
	Endpoint string `json:"endpoint,omitempty"`
	Region   string `json:"region,omitempty"`
	Bucket   string `json:"bucket"`
}

// backupStorageFilesystem is a directory every member mounts.
type backupStorageFilesystem struct {
	Path string `json:"path"`
}

// backupCredentialsPayload is the om_secrets payload of typed storage keys.
type backupCredentialsPayload struct {
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
}

// backupStorageCredentials prints as *** and keeps its keys behind two pointers, so a value holding it prints an address.
type backupStorageCredentials struct {
	keys **storageKeys
}

// storageKeys are the typed storage keys themselves; they print as *** too.
type storageKeys struct {
	accessKeyID     string
	secretAccessKey string
}

// String implements fmt.Stringer without the keys.
func (storageKeys) String() string { return redactedCredentials }

// GoString implements fmt.GoStringer without the keys.
func (storageKeys) GoString() string { return redactedCredentials }

// Format implements fmt.Formatter, so no verb prints the keys.
func (storageKeys) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, redactedCredentials)
}

// newBackupStorageCredentials holds typed storage keys.
func newBackupStorageCredentials(accessKeyID, secretAccessKey string) backupStorageCredentials {
	keys := &storageKeys{accessKeyID: accessKeyID, secretAccessKey: secretAccessKey}
	return backupStorageCredentials{keys: &keys}
}

// String implements fmt.Stringer without the keys.
func (backupStorageCredentials) String() string { return redactedCredentials }

// GoString implements fmt.GoStringer without the keys.
func (backupStorageCredentials) GoString() string { return redactedCredentials }

// Format implements fmt.Formatter, so no verb prints the keys.
func (backupStorageCredentials) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, redactedCredentials)
}

// MarshalJSON refuses, so the keys never reach operation params or a log by accident.
func (backupStorageCredentials) MarshalJSON() ([]byte, error) {
	return nil, errCredentialsJSON
}

// SecretPayload returns the keys as their om_secrets payload holds them, for the secret write alone.
func (c backupStorageCredentials) SecretPayload() (json.RawMessage, error) {
	k := c.keyValues()
	return json.Marshal(backupCredentialsPayload{AccessKeyID: k.accessKeyID, SecretAccessKey: k.secretAccessKey})
}

// keyValues returns the keys, empty for a zero value.
func (c backupStorageCredentials) keyValues() storageKeys {
	if c.keys == nil || *c.keys == nil {
		return storageKeys{}
	}
	return **c.keys
}

// typedKeysOpen reports whether typed storage keys are open, which registers their key.
func typedKeysOpen(reg *models.OmSettingsRegistry) bool {
	_, ok := reg.Def(backupCredentialsKey)
	return ok
}

// WithBackupSettings registers the backup settings keys; typedKeys also registers the typed storage keys.
func (s *Service) WithBackupSettings(typedKeys bool) *Service {
	err := registerBackupSettings(s.settingsRegistry, typedKeys)
	if err != nil {
		s.l.WithError(err).Error("failed to register the backup settings")
	}
	return s
}

// registerBackupSettings registers the backup keys; typedKeys also registers the typed storage keys.
func registerBackupSettings(reg *models.OmSettingsRegistry, typedKeys bool) error {
	allScopes := []models.OmSettingScope{models.OmSettingGlobal, models.OmSettingProject, models.OmSettingCluster}
	defs := []models.OmSettingDef{
		{
			Key: backupEnabledKey, Default: json.RawMessage(`false`), Scopes: allScopes, Validate: validateJSONBool,
			Description: "Whether PMM backs up the clusters in this scope.",
		},
		{
			Key: backupAllowedKey, Default: json.RawMessage(`true`), Scopes: []models.OmSettingScope{models.OmSettingGlobal},
			Validate:    validateJSONBool,
			Description: "Whether backup may run at all; false switches it off for every cluster.",
		},
		{
			Key: backupStorageKey, Scopes: allScopes, AdminRead: true, ConvergesOntoHosts: true,
			Validate:    validateBackupStorage(typedKeys),
			Description: "Where the clusters in this scope store their backups.",
		},
		{
			Key: backupPolicyKey, Default: encodeJSON(backupPolicyNone), Scopes: allScopes,
			Validate: validateBackupPolicy, Check: checkBackupPolicy,
			Description: "The backup policy of the clusters in this scope, by its id; none for no scheduled backups.",
		},
		{
			Key: backupPausedKey, Default: json.RawMessage(`false`), Scopes: allScopes, Validate: validateJSONBool,
			Description: "Whether the scheduled backups of the clusters in this scope are paused.",
		},
	}
	if typedKeys {
		defs = append(defs, models.OmSettingDef{
			Key: backupCredentialsKey, Scopes: allScopes, Secret: true, ConvergesOntoHosts: true,
			Validate:    validateBackupCredentials,
			Description: "The storage keys of a storage whose credential source is pmm.",
		})
	}
	for _, def := range defs {
		err := reg.Register(def)
		if err != nil {
			return err
		}
	}
	reg.OnChange(syncOnSettingsChange(reg))
	return nil
}

// validateJSONBool accepts a JSON true or false only.
func validateJSONBool(raw json.RawMessage) error {
	switch string(bytes.TrimSpace(raw)) {
	case "true", "false":
		return nil
	default:
		return errors.New("the value must be true or false")
	}
}

// validateBackupPolicy accepts "none" or a policy id in its canonical form.
func validateBackupPolicy(raw json.RawMessage) error {
	var id string
	err := json.Unmarshal(raw, &id)
	if err != nil || (id != backupPolicyNone && (!models.IsUUID(id) || strings.ToLower(id) != id)) {
		return errors.New(`the value must be a backup policy id or "none"`)
	}
	return nil
}

// checkBackupPolicy refuses the id of a policy that does not exist and keeps the policy from being deleted meanwhile.
func checkBackupPolicy(q *reform.Querier, raw json.RawMessage) error {
	var id string
	err := json.Unmarshal(raw, &id)
	if err != nil || id == backupPolicyNone {
		return err
	}
	exists, err := models.ShareOmBackupPolicy(q, id)
	if err != nil {
		return err
	}
	if !exists {
		return models.NewInvalidArgumentError("there is no backup policy with this id")
	}
	return nil
}

// decodeStrictObject decodes one JSON object into v, refusing unknown fields and trailing data; its errors never
// quote the input.
func decodeStrictObject(raw json.RawMessage, v any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return errNotJSONObject
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err != nil {
		return errors.New("the value has an unknown field or a field of the wrong type")
	}
	if dec.More() {
		return errNotJSONObject
	}
	return nil
}

// decodeBackupStorage decodes backup.storage's value strictly.
func decodeBackupStorage(raw json.RawMessage) (backupStorage, error) {
	if len(raw) > maxBackupStorageBytes {
		return backupStorage{}, fmt.Errorf("the value must be at most %d bytes", maxBackupStorageBytes)
	}
	var s backupStorage
	err := decodeStrictObject(raw, &s)
	if err != nil {
		return backupStorage{}, err
	}
	return s, nil
}

// validateBackupStorage returns backup.storage's validator; its messages name a field and a rule, never a value.
func validateBackupStorage(typedKeys bool) func(json.RawMessage) error {
	return func(raw json.RawMessage) error {
		s, err := decodeBackupStorage(raw)
		if err != nil {
			return err
		}
		return s.validate(typedKeys)
	}
}

func (s backupStorage) validate(typedKeys bool) error {
	err := s.refuseControlCharacters()
	if err != nil {
		return err
	}
	switch s.Type {
	case storageTypeS3, storageTypeS3Compatible:
		err = s.validateS3(typedKeys)
	case storageTypeFilesystem:
		err = s.validateFilesystem()
	case "":
		return errors.New("type is required")
	default:
		return errors.New("type must be s3, s3_compatible or filesystem")
	}
	if err != nil {
		return err
	}
	if s.PathTemplate != "" {
		return validatePathTemplate(s.PathTemplate)
	}
	return nil
}

// refuseControlCharacters refuses a control character, newlines included, in any field the backup agent's
// configuration will carry.
func (s backupStorage) refuseControlCharacters() error {
	fields := [][2]string{{"type", s.Type}, {"path_template", s.PathTemplate}, {"credential_source", s.CredentialSource}}
	if s.S3 != nil {
		fields = append(fields, [2]string{"s3.endpoint", s.S3.Endpoint}, [2]string{"s3.region", s.S3.Region}, [2]string{"s3.bucket", s.S3.Bucket})
	}
	if s.Filesystem != nil {
		fields = append(fields, [2]string{"filesystem.path", s.Filesystem.Path})
	}
	for _, field := range fields {
		if strings.IndexFunc(field[1], unicode.IsControl) >= 0 {
			return fmt.Errorf("%s must not contain control characters", field[0])
		}
	}
	return nil
}

func (s backupStorage) validateS3(typedKeys bool) error {
	if s.Filesystem != nil {
		return errors.New("filesystem must not be set for an S3 storage")
	}
	if s.S3 == nil {
		return errors.New("s3 is required for an S3 storage")
	}
	err := s.S3.validate(s.Type)
	if err != nil {
		return err
	}
	switch s.CredentialSource {
	case credentialSourceHost:
		return nil
	case credentialSourcePMM:
		if !typedKeys {
			return errors.New("credential_source pmm is not available yet; use host")
		}
		return nil
	case "":
		return errors.New("credential_source is required for an S3 storage")
	default:
		return errors.New("credential_source must be host or pmm")
	}
}

func (b *backupStorageS3) validate(storageType string) error {
	if storageType == storageTypeS3 {
		switch {
		case b.Endpoint != "":
			return errors.New("s3.endpoint must not be set for type s3; use s3_compatible")
		case b.Region == "":
			return errors.New("s3.region is required for type s3")
		case !awsRegionRE.MatchString(b.Region):
			return errors.New("s3.region must be an AWS region")
		}
	} else {
		if b.Endpoint == "" {
			return errors.New("s3.endpoint is required for type s3_compatible")
		}
		err := validateEndpoint(b.Endpoint)
		if err != nil {
			return err
		}
		if b.Region != "" && !compatibleRegionRE.MatchString(b.Region) {
			return errors.New("s3.region must be 1-64 lower-case letters, digits or hyphens")
		}
	}
	switch {
	case b.Bucket == "":
		return errors.New("s3.bucket is required")
	case len(b.Bucket) < 3 || len(b.Bucket) > 63 || !bucketRE.MatchString(b.Bucket) || bucketIPRE.MatchString(b.Bucket):
		return errors.New("s3.bucket must be a DNS-compliant bucket name of 3-63 lower-case letters, digits, dots and hyphens, " +
			"not an IP address")
	}
	return nil
}

// validateEndpoint accepts an absolute http or https URL with a host and an optional port only, so no credential
// can travel in it.
func validateEndpoint(endpoint string) error {
	errEndpoint := errors.New("s3.endpoint must be an http or https URL with a host and an optional port, " +
		"without user info, query, fragment or path")
	if strings.ContainsAny(endpoint, "?#@ ") {
		return errEndpoint
	}
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" || u.User != nil || u.Hostname() == "" {
		return errEndpoint
	}
	if u.Path != "" && u.Path != "/" {
		return errEndpoint
	}
	return nil
}

func (s backupStorage) validateFilesystem() error {
	if s.S3 != nil {
		return errors.New("s3 must not be set for a filesystem storage")
	}
	if s.Filesystem == nil {
		return errors.New("filesystem is required for a filesystem storage")
	}
	if s.CredentialSource != "" {
		return errors.New("credential_source must not be set for a filesystem storage")
	}
	p := s.Filesystem.Path
	if !strings.HasPrefix(p, "/") || p == "/" || path.Clean(p) != p || len(p) > maxFilesystemPathBytes {
		return fmt.Errorf("filesystem.path must be an absolute, clean path other than / of at most %d bytes", maxFilesystemPathBytes)
	}
	return nil
}

// validatePathTemplate accepts a relative path of literal segments and the known variables.
func validatePathTemplate(template string) error {
	if len(template) > maxPathTemplateBytes {
		return fmt.Errorf("path_template must be at most %d bytes", maxPathTemplateBytes)
	}
	if strings.HasPrefix(template, "/") {
		return errors.New("path_template must be a relative path")
	}
	for segment := range strings.SplitSeq(template, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return errors.New("path_template must not have an empty, . or .. segment")
		}
		err := validateTemplateSegment(segment)
		if err != nil {
			return err
		}
	}
	return nil
}

func validateTemplateSegment(segment string) error {
	for i := 0; i < len(segment); {
		c := segment[i]
		switch {
		case c == '{':
			end := strings.IndexByte(segment[i:], '}')
			if end < 0 {
				return errors.New("path_template has a variable without its closing brace")
			}
			if !slices.Contains(templateVariables, segment[i+1:i+end]) {
				return errors.New("path_template may use only the variables " +
					"{project_id}, {cluster_id}, {replset}, {cluster_name} and {project_name}")
			}
			i += end + 1
		case c == '}':
			return errors.New("path_template has a closing brace without its variable")
		case c == '.' || c == '_' || c == '-' || (c < utf8.RuneSelf && (unicode.IsLetter(rune(c)) || unicode.IsDigit(rune(c)))):
			i++
		default:
			return errors.New("path_template may hold only letters, digits, dots, hyphens, underscores, slashes and variables")
		}
	}
	return nil
}

// validateBackupCredentials checks typed storage keys; its messages name a field and a rule, never a value.
func validateBackupCredentials(raw json.RawMessage) error {
	var keys backupCredentialsPayload
	err := decodeStrictObject(raw, &keys)
	if err != nil {
		return err
	}
	return newBackupStorageCredentials(keys.AccessKeyID, keys.SecretAccessKey).validate()
}

func (c backupStorageCredentials) validate() error {
	k := c.keyValues()
	switch {
	case k.accessKeyID == "":
		return errors.New("access_key_id is required")
	case k.accessKeyID == pbmMaskedValue || k.secretAccessKey == pbmMaskedValue:
		return errors.New("the storage keys hold a masked value")
	case !validStorageKey(k.accessKeyID, maxAccessKeyIDLen):
		return fmt.Errorf("access_key_id must be 1-%d printable ASCII characters without spaces, double quotes or backslashes, "+
			"and not start with a single quote", maxAccessKeyIDLen)
	case k.secretAccessKey == "":
		return errors.New("secret_access_key is required")
	case !validStorageKey(k.secretAccessKey, maxSecretAccessKeyLen):
		return fmt.Errorf("secret_access_key must be 1-%d printable ASCII characters without spaces, double quotes or backslashes, "+
			"and not start with a single quote", maxSecretAccessKeyLen)
	}
	return nil
}

// validStorageKey reports whether half of a typed key fits, as it is, on one line of the credentials file of a host.
func validStorageKey(key string, maxLen int) bool {
	bad := func(r rune) bool { return r <= ' ' || r > '~' || r == '"' || r == '\\' }
	return len(key) <= maxLen && !strings.HasPrefix(key, "'") && strings.IndexFunc(key, bad) < 0
}

// readBackupStorageCredentials decodes the typed storage keys a secret id names at one scope while typed keys are
// open; it is their only reader.
func readBackupStorageCredentials(
	q *reform.Querier, reg *models.OmSettingsRegistry, target models.OmSettingTarget, secretID string,
) (backupStorageCredentials, error) {
	if !typedKeysOpen(reg) {
		return backupStorageCredentials{}, errStoredKeysClosed
	}
	secret, err := models.FindOmSettingSecret(q, target, backupCredentialsKey, secretID)
	if err != nil {
		return backupStorageCredentials{}, fmt.Errorf("failed to read the typed storage keys: %w", err)
	}
	var keys backupCredentialsPayload
	err = decodeStrictObject(json.RawMessage(secret.Payload), &keys)
	if err != nil {
		return backupStorageCredentials{}, fmt.Errorf("the typed storage keys do not decode: %w", err)
	}
	creds := newBackupStorageCredentials(keys.AccessKeyID, keys.SecretAccessKey)
	err = creds.validate()
	if err != nil {
		return backupStorageCredentials{}, fmt.Errorf("%w: %w", errStoredKeysInvalid, err)
	}
	return creds, nil
}

// backupStorageResolution is a cluster's effective backup storage with the typed keys bound to it.
type backupStorageResolution struct {
	storage             backupStorage
	scope               models.OmSettingSource
	pathTemplate        string
	credentialSource    string
	credentialsTarget   models.OmSettingTarget
	credentialsSecretID string
	complete            bool
	reason              string
	// invalid names the field and rule a stored storage breaks, never a value.
	invalid string
}

// scopeLock says whether a storage read takes the advisory lock of the scope it resolves from, which a read that
// writes or applies what it resolves needs and a read that only shows it does not.
type scopeLock bool

const (
	withScopeLock    scopeLock = true
	withoutScopeLock scopeLock = false
)

// resolveBackupStorage resolves a managed cluster's backup storage and its keys reference from one scope, so keys
// typed for one storage never pair with another; call it in a transaction.
func resolveBackupStorage(
	q *reform.Querier, reg *models.OmSettingsRegistry, clusterID string, lock scopeLock,
) (backupStorageResolution, error) {
	managed, err := clusterManaged(q, clusterID)
	if err != nil {
		return backupStorageResolution{}, err
	}
	if !managed {
		return backupStorageResolution{reason: backupNotManaged}, nil
	}
	return resolveBackupStorageAt(q, reg, clusterID, models.ClusterSettingTarget(clusterID), lock)
}

// resolveBackupStorageAt resolves the storage a managed cluster takes from the given scope and the scopes above it.
func resolveBackupStorageAt(
	q *reform.Querier, reg *models.OmSettingsRegistry, clusterID string, target models.OmSettingTarget, lock scopeLock,
) (backupStorageResolution, error) {
	settings, err := models.GetOmSettings(q, reg, target)
	if err != nil {
		return backupStorageResolution{}, err
	}
	i := slices.IndexFunc(settings, func(s models.OmEffectiveSetting) bool { return s.Key == backupStorageKey })
	if i < 0 || settings[i].Source == models.OmSettingSourceDefault || settings[i].Value == nil {
		return backupStorageResolution{reason: backupStorageNotSet}, nil
	}
	return resolveAtSource(q, reg, clusterID, settings[i], lock)
}

// resolveAtSource reads the storage and its keys reference at the scope a storage resolved from in one statement,
// under that scope's lock when asked, refusing when the storage there differs from the one resolved.
func resolveAtSource(
	q *reform.Querier, reg *models.OmSettingsRegistry, clusterID string, resolved models.OmEffectiveSetting, lock scopeLock,
) (backupStorageResolution, error) {
	target, ok, err := models.OmSourceTarget(q, clusterID, resolved.Source)
	if err != nil {
		return backupStorageResolution{}, err
	}
	if !ok {
		return backupStorageResolution{}, errBackupStorageChanged
	}
	if lock {
		err = models.LockOmSettingScope(q, target)
		if err != nil {
			return backupStorageResolution{}, err
		}
	}
	stored, err := models.OmStoredSettings(q, target)
	if err != nil {
		return backupStorageResolution{}, err
	}
	if !bytes.Equal(stored[backupStorageKey], resolved.Value) {
		return backupStorageResolution{}, errBackupStorageChanged
	}
	return resolveStoredStorage(q, reg, resolved.Source, target, stored[backupStorageKey], stored[backupCredentialsKey])
}

// resolveStoredStorage checks a storage and its keys reference as one scope stores them, failing closed on a storage
// that does not validate.
func resolveStoredStorage(
	q *reform.Querier, reg *models.OmSettingsRegistry, scope models.OmSettingSource, target models.OmSettingTarget,
	rawStorage, rawKeys json.RawMessage,
) (backupStorageResolution, error) {
	keysID := ""
	storage, _ := storedBackupStorage(rawStorage)
	if storage.CredentialSource == credentialSourcePMM && typedKeysOpen(reg) {
		var err error
		keysID, err = models.OmScopeSecretRef(q, target, backupCredentialsKey, rawKeys)
		if err != nil {
			return backupStorageResolution{}, err
		}
	}
	return resolvedStorage(reg, scope, target, rawStorage, keysID), nil
}

// resolvedStorage checks a storage and the keys it pairs with at one scope, failing closed on a storage that does
// not validate.
func resolvedStorage(
	reg *models.OmSettingsRegistry, scope models.OmSettingSource, target models.OmSettingTarget, rawStorage json.RawMessage,
	keysID string,
) backupStorageResolution {
	storage, invalid := storedBackupStorage(rawStorage)
	if invalid != "" {
		return backupStorageResolution{reason: backupStorageInvalid, invalid: invalid}
	}
	res := backupStorageResolution{
		storage:          storage,
		scope:            scope,
		pathTemplate:     cmp.Or(storage.PathTemplate, defaultBackupPathTemplate),
		credentialSource: storage.CredentialSource,
		complete:         true,
	}
	if storage.CredentialSource != credentialSourcePMM {
		return res
	}
	if !typedKeysOpen(reg) {
		res.complete, res.reason = false, backupTypedKeysClosed
		return res
	}
	res.credentialsTarget, res.credentialsSecretID = target, keysID
	if keysID == "" {
		res.complete, res.reason = false, backupCredentialsNotSet
	}
	return res
}

// storedBackupStorage decodes and validates a stored storage, returning the field and rule it breaks, if any.
func storedBackupStorage(raw json.RawMessage) (backupStorage, string) {
	storage, err := decodeBackupStorage(raw)
	if err == nil {
		err = storage.validate(true)
	}
	if err != nil {
		return backupStorage{}, err.Error()
	}
	return storage, ""
}

// clusterManaged reports whether a cluster is known, managed and not removed.
func clusterManaged(q *reform.Querier, clusterID string) (bool, error) {
	if !models.IsUUID(clusterID) {
		return false, nil
	}
	var managed bool
	err := q.QueryRow(
		"SELECT EXISTS (SELECT 1 FROM om_clusters WHERE id = $1 AND status = $2 AND removed_at IS NULL)",
		clusterID, models.OmClusterManaged).Scan(&managed)
	if err != nil {
		return false, fmt.Errorf("failed to read cluster %s: %w", clusterID, err)
	}
	return managed, nil
}
