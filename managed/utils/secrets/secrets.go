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

// Package secrets resolves PMM Server credentials to files under one canonical directory and reads them.
package secrets

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/percona/pmm/managed/utils/dir"
	"github.com/percona/pmm/utils/secretfile"
)

// Dir is the canonical directory every PMM Server component reads its credentials from.
const Dir = "/run/pmm/secrets"

//nolint:gosec // a variable name, not a credential
const (
	// SecretsDirEnvVar names a directory with one file per credential, for example a mounted Kubernetes Secret.
	SecretsDirEnvVar = "PMM_SECRETS_DIR"

	// Subdirectory of the values PMM writes itself: legacy environment variables and defaults.
	envSubdir = ".env"
)

const (
	dirPerm  = os.FileMode(0o700)
	filePerm = os.FileMode(0o600)
)

// Name identifies a credential; it is also its file name in Dir.
type Name string

// Credentials PMM Server resolves.
//
//nolint:gosec // file names, not credentials
const (
	PostgresPassword             Name = "postgres-password"
	GrafanaDBPassword            Name = "grafana-db-password"
	ClickHousePassword           Name = "clickhouse-password"
	ClickHouseDatasourcePassword Name = "clickhouse-datasource-password"
	ClickHouseOtelWriterPassword Name = "clickhouse-otel-writer-password"
	ClickHouseOtelReaderPassword Name = "clickhouse-otel-reader-password"
	AdminPassword                Name = "admin-password"
	GrafanaSecretKey             Name = "grafana-secret-key"
	VMPassword                   Name = "vm-password"
)

// VMURLEnvVar names the VictoriaMetrics URL, whose password is the legacy value of VMPassword.
const VMURLEnvVar = "PMM_VM_URL"

// Source tells where a resolved credential came from.
type Source string

// Credential sources, in resolution order.
const (
	SourceFile    Source = "file"
	SourceDir     Source = "secrets-dir"
	SourceEnv     Source = "environment"
	SourceDefault Source = "default"
	SourceUnset   Source = "unset"
)

// spec describes where one credential can come from.
type spec struct {
	name Name
	// fileEnvs name variables holding a path to the credential file.
	fileEnvs []string
	// valueEnvs name legacy variables holding the value itself; the first one set wins.
	valueEnvs []string
	// urlEnv names a variable holding a URL whose password is the legacy value when no valueEnvs is set.
	urlEnv string
	// providers are the Grafana providers applied to a legacy value, in Grafana's order, since Grafana doesn't expand a file's content.
	providers []string
	// padding decides what a legacy value with leading or trailing whitespace does.
	padding padding
	// refuseLeadingSpace refuses a file that starts with whitespace: programs outside PMM read the file themselves and
	// drop only trailing whitespace, so they would use a different password than PMM's own components.
	refuseLeadingSpace bool
	// defaultValue is the value PMM has always used when nothing is configured.
	defaultValue string
}

// padding is how a legacy value with leading or trailing whitespace is handled, since every file reader drops it:
// trimmed with a warning, refused because it reached a database as written, or kept in its variable with no file,
// because Grafana reads it as written.
type padding int

const (
	trimPadding padding = iota
	refusePadding
	keepPadding
)

// Grafana's variable providers (pkg/setting/expanders.go); ${NAME} is the short form of $__env{NAME}.
const (
	envProvider  = "__env"
	fileProvider = "__file"
)

// grafanaConfig is the order in which Grafana expands its configuration values: variables first, then files.
var grafanaConfig = []string{envProvider, fileProvider}

// grafanaVar is Grafana's pattern for a provider expression such as ${NAME} or $__file{path}.
var grafanaVar = regexp.MustCompile(`\$(|__\w+){([^}]+)}`)

var catalog = []spec{
	{
		name:         PostgresPassword,
		fileEnvs:     []string{"PMM_POSTGRES_PASSWORD_FILE"},
		valueEnvs:    []string{"PMM_POSTGRES_DBPASSWORD"},
		padding:      refusePadding,
		defaultValue: "pmm-managed",
	},
	{
		name:         GrafanaDBPassword,
		fileEnvs:     []string{"PMM_GRAFANA_DB_PASSWORD_FILE"},
		valueEnvs:    []string{"GF_DATABASE_PASSWORD"},
		providers:    grafanaConfig,
		padding:      refusePadding,
		defaultValue: "grafana",
	},
	{
		name:         ClickHousePassword,
		fileEnvs:     []string{"PMM_CLICKHOUSE_PASSWORD_FILE"},
		valueEnvs:    []string{"PMM_CLICKHOUSE_PASSWORD"},
		padding:      refusePadding,
		defaultValue: "clickhouse",
	},
	{
		name:      ClickHouseDatasourcePassword,
		fileEnvs:  []string{"PMM_CLICKHOUSE_DATASOURCE_PASSWORD_FILE"},
		valueEnvs: []string{"PMM_CLICKHOUSE_DATASOURCE_PASSWORD"},
		// Grafana's provisioning expanded ${PMM_CLICKHOUSE_DATASOURCE_PASSWORD} with its variables pass, so only
		// the files pass applied to the value.
		providers:    []string{fileProvider},
		padding:      refusePadding,
		defaultValue: "grafana",
	},
	{
		name:         ClickHouseOtelWriterPassword,
		fileEnvs:     []string{"PMM_CLICKHOUSE_OTEL_WRITER_PASSWORD_FILE"},
		valueEnvs:    []string{"PMM_CLICKHOUSE_OTEL_WRITER_PASSWORD"},
		padding:      refusePadding,
		defaultValue: "otel_writer",
	},
	{
		name:         ClickHouseOtelReaderPassword,
		fileEnvs:     []string{"PMM_CLICKHOUSE_OTEL_READER_PASSWORD_FILE"},
		valueEnvs:    []string{"PMM_CLICKHOUSE_OTEL_READER_PASSWORD"},
		padding:      refusePadding,
		defaultValue: "otel_reader",
	},
	{
		name:     AdminPassword,
		fileEnvs: []string{"PMM_ADMIN_PASSWORD_FILE"},
		// Grafana read only GF_SECURITY_ADMIN_PASSWORD, so it wins over a different PMM_ADMIN_PASSWORD.
		valueEnvs: []string{"GF_SECURITY_ADMIN_PASSWORD", "PMM_ADMIN_PASSWORD"},
		providers: grafanaConfig,
		// Grafana sets it only when it creates its database, so a trimmed value changes nothing that exists.
		padding: trimPadding,
	},
	{
		name:      GrafanaSecretKey,
		fileEnvs:  []string{"PMM_GRAFANA_SECRET_KEY_FILE"},
		valueEnvs: []string{"GF_SECURITY_SECRET_KEY"},
		// Grafana's encryption read GF_SECURITY_SECRET_KEY again as written (SectionWithEnvOverrides), so expanding it
		// would change the key that existing secrets are encrypted with.
		padding: keepPadding,
	},
	{
		name:     VMPassword,
		fileEnvs: []string{"PMM_VM_PASSWORD_FILE"},
		// The pmm-ha chart puts the password into PMM_VM_URL; the entrypoint passes the URL on without it.
		urlEnv:  VMURLEnvVar,
		padding: refusePadding,
		// vmalert and vmagent read the file themselves.
		refuseLeadingSpace: true,
	},
}

// EnvVarNames returns the environment variables the catalog reads besides the legacy values, for the environment
// parser.
func EnvVarNames() []string {
	names := []string{SecretsDirEnvVar}
	for _, s := range catalog {
		names = append(names, s.fileEnvs...)
	}
	return names
}

// Path returns the canonical path of a credential.
func Path(name Name) string {
	return filepath.Join(Dir, string(name))
}

// ErrNotResolved means a credential has no link in Dir: it is unset, or an entrypoint that predates the secrets step
// started the program, as in the development container.
var ErrNotResolved = errors.New("credential not resolved")

// Exists reports whether a credential was resolved; one that cannot be read counts, so its reader fails loudly.
func Exists(name Name) bool {
	return exists(Path(name))
}

func exists(path string) bool {
	// A link whose file went away still counts.
	_, err := os.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist)
}

// Value returns value when set, otherwise the credential from its file, or defaultValue and ErrNotResolved for a
// credential that was not resolved.
func Value(value string, name Name, defaultValue string) (string, error) {
	return valueIn(Dir, value, name, defaultValue)
}

func valueIn(dir, value string, name Name, defaultValue string) (string, error) {
	if value != "" {
		return value, nil
	}
	path := filepath.Join(dir, string(name))
	if !exists(path) {
		return defaultValue, ErrNotResolved
	}
	return secretfile.Read(path)
}

// Resolved is the outcome for one credential; Path is empty when the credential is unset or Kept.
type Resolved struct {
	Name   Name
	Source Source
	Path   string
	// IsDefault reports that the value equals the catalog's default, wherever it came from.
	IsDefault bool
	// Var names the legacy variable that supplied the value.
	Var string
	// Padded reports a value from the environment with leading or trailing whitespace, which the file readers drop.
	Padded bool
	// Kept reports a padded value left in its variable with no file, because Grafana reads it as written.
	Kept bool
	// Ignored names a legacy variable set to a different value than Var, which wins.
	Ignored string
	// Dropped names a URL variable whose password has no username, which VictoriaMetrics doesn't use, so the
	// credential stays unset.
	Dropped string
}

// Options configures Prepare.
type Options struct {
	Getenv func(string) string
	// RunDir is the canonical directory, Dir in production.
	RunDir string
}

// OptionsFromEnv returns the production options.
func OptionsFromEnv() Options {
	return Options{
		Getenv: os.Getenv,
		RunDir: Dir,
	}
}

// Prepare resolves every credential to a file and links it at its canonical path, reporting all problems at once.
func Prepare(opts Options) ([]Resolved, error) {
	err := checkSecretsDir(opts)
	if err != nil {
		return nil, err
	}
	err = checkRunDir(opts)
	if err != nil {
		return nil, err
	}

	// Also makes a directory that already exists private, such as a tmpfs mounted there.
	err = dir.CreateDataDir(opts.RunDir, dirPerm)
	if err != nil {
		return nil, fmt.Errorf("%s must belong to the PMM Server user: %w", opts.RunDir, err)
	}
	// Values written by an earlier start must not outlive the variables they came from. .env itself stays, so a start
	// killed meanwhile leaves the earlier links next to it, where checkRunDir accepts them.
	envDir := filepath.Join(opts.RunDir, envSubdir)
	err = dir.CreateDataDir(envDir, dirPerm)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(envDir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		err = os.Remove(filepath.Join(envDir, e.Name()))
		if err != nil {
			return nil, err
		}
	}

	var errs []error
	resolved := make([]Resolved, 0, len(catalog))
	for _, s := range catalog {
		r, err := resolve(opts, s)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s.name, err))
			continue
		}

		link := filepath.Join(opts.RunDir, string(s.name))
		err = os.Remove(link)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
			continue
		}
		if r.Path != "" {
			// A relative target would resolve against the link's directory, not where the file was found.
			target, err := filepath.Abs(r.Path)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", s.name, err))
				continue
			}
			err = os.Symlink(target, link)
			if err != nil {
				errs = append(errs, err)
				continue
			}
		}
		resolved = append(resolved, r)
	}

	// A source that leads back through the links would make a loop that only the readers notice.
	for i, r := range resolved {
		if r.Path == "" {
			continue
		}
		value, err := secretfile.Read(filepath.Join(opts.RunDir, string(r.Name)))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", r.Name, err))
			continue
		}
		resolved[i].IsDefault = slices.ContainsFunc(catalog, func(s spec) bool { return s.name == r.Name && s.defaultValue == value })
	}

	return resolved, errors.Join(errs...)
}

func resolve(opts Options, s spec) (Resolved, error) {
	r, err := resolveSource(opts, s)
	if err != nil || s.urlEnv == "" || r.Source == SourceUnset {
		return r, err
	}
	return r, checkURLUser(opts.Getenv(s.urlEnv), s.urlEnv)
}

func resolveSource(opts Options, s spec) (Resolved, error) {
	r := Resolved{Name: s.name}
	file, _, _ := first(opts.Getenv, s.fileEnvs)
	value, key, ignored := first(opts.Getenv, s.valueEnvs)
	if value == "" && s.urlEnv != "" {
		username, password := urlUserinfo(opts.Getenv(s.urlEnv))
		switch {
		case password != "" && username == "":
			r.Dropped = s.urlEnv
		case password != "":
			value, key = password, s.urlEnv
		}
	}
	r.Var, r.Ignored = key, ignored
	if file != "" && value != "" {
		return r, fmt.Errorf("is set both in %s and in %s: remove one of them", strings.Join(s.fileEnvs, "/"), s.valueVars())
	}
	// Grafana read a value that is only $__file{path} from that file, so the file stays the source.
	if p := grafanaFile(value, s.providers); p != "" {
		// It is still a value, so a file in PMM_SECRETS_DIR conflicts with it.
		_, err := dirSource(opts, s, value)
		if err != nil {
			return r, err
		}
		file, value = p, ""
	}

	if file != "" {
		// After a restart, the path would lead to the link from the earlier start, which becomes a link to itself.
		if inside(opts.RunDir, file) {
			return r, fmt.Errorf("%s is inside %s, which PMM Server manages itself: move the file to another directory, such as /etc/pmm/secrets", file, opts.RunDir)
		}
		err := checkFile(s, file)
		if err != nil {
			return r, err
		}
		r.Source, r.Path = SourceFile, file
		return r, nil
	}

	p, err := dirSource(opts, s, value)
	if err != nil {
		return r, err
	}
	if p != "" {
		r.Source, r.Path = SourceDir, p
		return r, nil
	}

	switch {
	case value != "":
		value, err = expand(opts.Getenv, value, s.providers)
		if err != nil {
			return r, fmt.Errorf("%s: %w", key, err)
		}
		// A value that is only whitespace is no value, also for the keys kept as written.
		if strings.TrimSpace(value) == "" && key == s.urlEnv {
			return r, fmt.Errorf("the password in %s contains only whitespace: set the password, or remove it from the URL", key)
		}
		if strings.TrimSpace(value) == "" {
			return r, fmt.Errorf("%s is empty or contains only whitespace: set the password or key, or remove the variable", key)
		}
		r.Source, r.Padded = SourceEnv, strings.TrimSpace(value) != value
		switch {
		case r.Padded && s.padding == refusePadding && key == s.urlEnv:
			return r, fmt.Errorf("the password in %s has leading or trailing whitespace, which PMM Server doesn't pass to VictoriaMetrics: remove it", key)
		case r.Padded && s.padding == refusePadding:
			return r, fmt.Errorf("%s has leading or trailing whitespace, which PMM Server doesn't pass to the database: remove it", key)
		case r.Padded && s.padding == keepPadding:
			r.Kept = true
			return r, nil
		}
	case s.defaultValue != "":
		r.Source, value = SourceDefault, s.defaultValue
	default:
		r.Source = SourceUnset
		return r, nil
	}
	r.Path = filepath.Join(opts.RunDir, envSubdir, string(s.name))
	return r, dir.WriteFileAtomic(r.Path, []byte(value), filePerm)
}

// dirSource returns the credential's file in PMM_SECRETS_DIR, or "" when there is none.
func dirSource(opts Options, s spec, value string) (string, error) {
	dir := opts.Getenv(SecretsDirEnvVar)
	if dir == "" {
		return "", nil
	}
	p := filepath.Join(dir, string(s.name))
	// A link whose file is missing is a file that can't be read, not a missing one.
	_, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if value != "" {
		return "", fmt.Errorf("is set both in %s and in %s: remove one of them", p, s.valueVars())
	}
	err = checkFile(s, p)
	if err != nil {
		return "", err
	}
	return p, nil
}

// checkFile refuses a credential file that one of its readers would read differently or not at all.
func checkFile(s spec, path string) error {
	_, err := secretfile.Read(path)
	if err != nil || !s.refuseLeadingSpace {
		return err
	}
	//nolint:gosec // the operator's credential file, which secretfile.Read has just read
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if r, _ := utf8.DecodeRune(b); unicode.IsSpace(r) {
		return fmt.Errorf("%s starts with whitespace, which VictoriaMetrics' programs read as part of the password: remove it", path)
	}
	return nil
}

// valueVars names the variables that can hold the legacy value, for messages.
func (s spec) valueVars() string {
	vars := s.valueEnvs
	if s.urlEnv != "" {
		vars = append(slices.Clone(vars), s.urlEnv)
	}
	return strings.Join(vars, "/")
}

// urlUserinfo returns the username and password in a URL's userinfo, or "" for each when there is none or the URL
// doesn't parse.
func urlUserinfo(raw string) (string, string) {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return "", ""
	}
	password, _ := u.User.Password()
	return u.User.Username(), password
}

// checkURLUser refuses a password when the URL in env is unset, or has no username or a control character in it.
func checkURLUser(raw, env string) error {
	if raw == "" {
		return fmt.Errorf("%s isn't set, so PMM Server uses the built-in VictoriaMetrics, which takes no password: "+
			"set %s to the URL of your VictoriaMetrics, or remove the password file", env, env)
	}
	u, err := parseURL(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", env, err)
	}
	if u.User.Username() == "" {
		return fmt.Errorf("%s has no username to go with the password: add the username to the URL", env)
	}
	if strings.ContainsFunc(u.User.Username(), unicode.IsControl) {
		return fmt.Errorf("%s has a control character in the username: remove it", env)
	}
	return nil
}

// parseURL parses a URL that may hold a password, and returns a fixed error that quotes no part of the URL.
func parseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errInvalidURL
	}
	return u, nil
}

var errInvalidURL = errors.New("not a valid URL: check it for spaces and line breaks, " +
	"and percent-encode / ? # % @ : in its username and password")

// URLWithoutPassword returns a URL without the password in its userinfo, keeping the username, or raw itself when it
// has no password.
func URLWithoutPassword(raw string) (string, error) {
	u, err := parseURL(raw)
	if err != nil {
		return "", err
	}
	if _, ok := u.User.Password(); !ok {
		return raw, nil
	}
	if u.User.Username() == "" {
		u.User = nil
	} else {
		u.User = url.User(u.User.Username())
	}
	return u.String(), nil
}

// VMURL returns the VictoriaMetrics URL raw with the password from its credential file, or raw when nothing resolved
// the password.
func VMURL(raw string) (string, error) {
	return vmURLIn(Dir, raw)
}

func vmURLIn(dir, raw string) (string, error) {
	password, err := valueIn(dir, "", VMPassword, "")
	switch {
	case errors.Is(err, ErrNotResolved):
		return raw, nil
	case err != nil:
		return "", err
	}
	return urlWithPassword(raw, password), nil
}

// urlWithPassword returns raw with password in its userinfo, keeping the username, or raw when it doesn't parse.
func urlWithPassword(raw, password string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.User = url.UserPassword(u.User.Username(), password)
	return u.String()
}

// first returns the value of the first variable set among keys, that variable, and a later one set to a different value.
func first(getenv func(string) string, keys []string) (string, string, string) {
	var value, key, differs string
	for _, k := range keys {
		v := getenv(k)
		switch {
		case v == "":
		case key == "":
			value, key = v, k
		case v != value && differs == "":
			differs = k
		}
	}
	return value, key, differs
}

// grafanaFile returns the path of a value that is only $__file{path}, when the files provider applies to it.
func grafanaFile(value string, providers []string) string {
	if !slices.Contains(providers, fileProvider) {
		return ""
	}
	m := grafanaVar.FindStringSubmatch(value)
	if m == nil || m[0] != value || m[1] != fileProvider {
		return ""
	}
	return m[2]
}

// expand applies Grafana's providers to a value the way Grafana does: one provider after the other over the whole
// value, so a variable may hold a $__file{}, and providers Grafana doesn't have are left as they are.
func expand(getenv func(string) string, value string, providers []string) (string, error) {
	for _, p := range providers {
		for _, m := range grafanaVar.FindAllStringSubmatch(value, -1) {
			provider := m[1]
			if provider == "" {
				provider = envProvider
			}
			if provider != p {
				continue
			}

			var v string
			switch p {
			case envProvider:
				v = getenv(m[2])
			case fileProvider:
				//nolint:gosec // a path the operator configured
				b, err := os.ReadFile(m[2])
				if err != nil {
					return "", err
				}
				v = strings.TrimSpace(string(b))
			}
			value = strings.Replace(value, m[0], v, 1)
		}
	}
	return value, nil
}

// checkSecretsDir returns an error when PMM_SECRETS_DIR is set but isn't a directory outside the run directory.
func checkSecretsDir(opts Options) error {
	dir := opts.Getenv(SecretsDirEnvVar)
	if dir == "" {
		return nil
	}
	errInside := fmt.Errorf("%s (%s) is inside %s, which PMM Server manages itself: use another directory, such as /etc/pmm/secrets", SecretsDirEnvVar, dir, opts.RunDir)
	if inside(opts.RunDir, dir) {
		return errInside
	}
	// Only a missing file in the directory moves on to the next source; a missing directory is a mistake, such as a
	// volume that didn't mount.
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return fmt.Errorf("%s: %w", SecretsDirEnvVar, err)
	}
	// Followed through links too, because Prepare empties .env and replaces the links before it reads the directory.
	runDir, err := filepath.EvalSymlinks(opts.RunDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil && inside(runDir, resolved) {
		return errInside
	}
	fi, err := os.Stat(resolved)
	if err != nil {
		return fmt.Errorf("%s: %w", SecretsDirEnvVar, err)
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s (%s) is not a directory: set it to the directory that holds your credential files", SecretsDirEnvVar, dir)
	}
	return nil
}

// checkRunDir returns an error when the run directory holds anything that Prepare doesn't create, such as credentials
// mounted there, which Prepare would remove or replace.
func checkRunDir(opts Options) error {
	entries, err := os.ReadDir(opts.RunDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var foreign, links []string
	var env bool
	for _, e := range entries {
		switch {
		case e.Name() == envSubdir && e.IsDir():
			env = true
			files, err := os.ReadDir(filepath.Join(opts.RunDir, envSubdir))
			if err != nil {
				return err
			}
			for _, f := range files {
				// dir.WriteFileAtomic leaves .<name>.tmp<n> behind only when it is killed.
				if !f.Type().IsRegular() || !slices.ContainsFunc(catalog, func(s spec) bool {
					return f.Name() == string(s.name) || strings.HasPrefix(f.Name(), "."+string(s.name)+".tmp")
				}) {
					foreign = append(foreign, filepath.Join(envSubdir, f.Name()))
				}
			}
		case e.Type()&fs.ModeSymlink != 0 && slices.ContainsFunc(catalog, func(s spec) bool { return string(s.name) == e.Name() }):
			links = append(links, e.Name())
		default:
			foreign = append(foreign, e.Name())
		}
	}
	// Prepare creates .env at every start, so links without it are someone else's.
	if !env {
		foreign = append(foreign, links...)
	}
	if len(foreign) != 0 {
		return fmt.Errorf("%s contains %s, which PMM Server didn't create: mount your credentials in another directory, such as /etc/pmm/secrets",
			opts.RunDir, strings.Join(foreign, ", "))
	}
	return nil
}

// inside reports whether path is dir or lies under it.
func inside(dir, path string) bool {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
