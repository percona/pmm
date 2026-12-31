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

package otel

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

var testParams = ServerConfigParams{
	ClickHouseAddr:    "127.0.0.1:9000",
	Database:          "otel",
	Username:          "otel_writer",
	Password:          "otel_writer",
	ReceiverEndpoint:  "127.0.0.1:4318",
	TelemetryEndpoint: "127.0.0.1:4319",
	QueueDir:          "/srv/otelcol/server-queue",
	QueueBytes:        1 << 30,
	LogsRetentionDays: 7,
}

// parsedConfig returns the rendered config as a YAML parser sees it.
func parsedConfig(t *testing.T, p ServerConfigParams) map[string]any {
	t.Helper()

	b, err := ServerCollectorConfig(p)
	require.NoError(t, err)
	var res map[string]any
	require.NoError(t, yaml.Unmarshal(b, &res))
	return res
}

// lookup returns the value at the path of keys.
func lookup(t *testing.T, cfg map[string]any, path ...string) any {
	t.Helper()

	var v any = cfg
	for _, key := range path {
		m, ok := v.(map[string]any)
		require.True(t, ok, "no map above %s", key)
		require.Contains(t, m, key)
		v = m[key]
	}
	return v
}

func TestServerCollectorConfigGolden(t *testing.T) {
	t.Parallel()

	actual, err := ServerCollectorConfig(testParams)
	require.NoError(t, err)
	expected, err := os.ReadFile(filepath.Join("testdata", "server-config.golden.yaml"))
	require.NoError(t, err)
	assert.Equal(t, string(expected), string(actual))
}

func TestServerCollectorConfigEscapesSecrets(t *testing.T) {
	t.Parallel()

	p := testParams
	p.Password = `p$a'"#ss${env:HOME}`
	assert.Equal(t, `p$$a'"#ss$${env:HOME}`, lookup(t, parsedConfig(t, p), "exporters", "clickhouse", "password"))
}

func TestServerCollectorConfigHasNoGRPC(t *testing.T) {
	t.Parallel()

	protocols := lookup(t, parsedConfig(t, testParams), "receivers", "otlp", "protocols")
	assert.Len(t, protocols, 1)
	assert.Contains(t, protocols, "http")
}

func TestServerCollectorConfigLimitsRequestSize(t *testing.T) {
	t.Parallel()

	assert.Equal(t, 4194304, lookup(t, parsedConfig(t, testParams), "receivers", "otlp", "protocols", "http", "max_request_body_size"))
}

func TestServerCollectorConfigDelivery(t *testing.T) {
	t.Parallel()

	cfg := parsedConfig(t, testParams)
	assert.Equal(t, false, lookup(t, cfg, "exporters", "clickhouse", "async_insert"))
	assert.Equal(t, 0, lookup(t, cfg, "exporters", "clickhouse", "retry_on_failure", "max_elapsed_time"))
	assert.Equal(t, "file_storage", lookup(t, cfg, "exporters", "clickhouse", "sending_queue", "storage"))
	assert.Equal(t, "bytes", lookup(t, cfg, "exporters", "clickhouse", "sending_queue", "sizer"))
	assert.Equal(t, 4, lookup(t, cfg, "exporters", "clickhouse", "sending_queue", "num_consumers"))
	assert.Equal(t, map[string]any{"sizer": "bytes", "min_size": 1048576, "max_size": 33554432, "flush_timeout": "5s"},
		lookup(t, cfg, "exporters", "clickhouse", "sending_queue", "batch"))
	assert.Equal(t, []any{
		"memory_limiter", "resource/identity", "transform/identity", "transform/timestamp", "filter/retention",
		"transform/stringify", "transform/redact", "redaction/keys",
	}, lookup(t, cfg, "service", "pipelines", "logs", "processors"))
}

func TestServerCollectorConfigTimestampWindow(t *testing.T) {
	t.Parallel()

	p := testParams
	p.LogsRetentionDays = 3
	cfg := parsedConfig(t, p)
	assert.Equal(t, []any{`log.time < Now() - Duration("72h")`}, lookup(t, cfg, "processors", "filter/retention", "log_conditions"))

	groups, ok := lookup(t, cfg, "processors", "transform/timestamp", "log_statements").([]any)
	require.True(t, ok)
	require.Len(t, groups, 1)
	group, ok := groups[0].(map[string]any)
	require.True(t, ok)
	assert.Contains(t, group["statements"],
		`set(log.attributes["pmm.original_timestamp"], String(log.time_unix_nano)) where log.time > Now() + Duration("24h")`)
}

// corpus returns the lines of a section of the redaction corpus.
func corpus(t *testing.T, section string) []string {
	t.Helper()

	b, err := os.ReadFile(filepath.Join("testdata", "redaction-corpus.txt"))
	require.NoError(t, err)
	var res []string
	var in bool
	for line := range strings.Lines(string(b)) {
		line = strings.TrimSuffix(line, "\n")
		switch {
		case strings.HasPrefix(line, "# "):
			in = line == "# "+section
		case in && line != "":
			res = append(res, line)
		}
	}
	require.NotEmpty(t, res)
	return res
}

// The collector drops a record above the maximum of a batch, after it told the sender that all is well.
func TestBatchHoldsTheLargestRequest(t *testing.T) {
	t.Parallel()

	escaped, err := json.Marshal("\x1b")
	require.NoError(t, err)
	assert.Greater(t, batchMaxBytes, (len(escaped)-len(`""`))*maxRequestBodySize)
}

func TestSecretAttribute(t *testing.T) {
	t.Parallel()

	re := regexp.MustCompile(secretAttribute)
	for _, name := range []string{
		"password", "db.password", "PGPASSWORD", "dbpassword", "MYSQL_ROOT_PASSWORD", "dbPassword", "passwordHash", "password2", "passwd",
		"passphrase", "sslPassphrase", "pass", "db_pass", "dbPass", "userPassHash", "pwd", "MYSQL_PWD", "secret", "secrets", "clientsecret",
		"client.secret.id", "secretkey", "aws_secret_access_key", "awsSecretAccessKey", "AWS_SECRET_ACCESS_KEY", "access_key", "accessKey",
		"accesskey", "AWS_ACCESS_KEY_ID", "private_key", "privateKey", "private.key", "SSL_PRIVATE_KEY", "encryption_key", "encryptionKey",
		"token", "tokens", "token_count", "accessToken", "accesstoken", "apiKey", "api.key", "X-API-Key", "apikey", "requirepass", "masterauth",
		"redis.requirepass", "http.request.header.authorization", "Set-Cookie", "cookies", "credentials", "gcpCredentials",
	} {
		assert.Regexp(t, re, name)
	}
	for _, name := range []string{
		"bypass", "compass", "BYPASS", "passive", "passport", "PASSPORT", "passenger", "cpwdx", "secretary", "tokenizer",
		"tokenized", "key", "primary_key", "keyboard", "access", "author", "db.name", "private", "encryption", "auth.method", "cookiecutter",
	} {
		assert.NotRegexp(t, re, name)
	}
}

// "pass" and "pwd" are part of many other words, so they have their own rules.
func TestSecretAttributeShortWords(t *testing.T) {
	t.Parallel()

	re := regexp.MustCompile(secretAttribute)
	suffixes := []string{"", "Hash", "Key", "ID", "2", ".x", "_x", "-x"}
	for word, prefixes := range map[string][]string{
		"pass": {"", "db.", "db_", "db-", "db2"},
		"Pass": {"", "db.", "db_", "db-", "db2", "db", "DB", "X"},
		"PASS": {"", "DB.", "DB_", "DB-", "DB2"},
		"pwd":  {"", "db.", "db_", "db-", "db2"},
		"Pwd":  {"", "db.", "db_", "db-", "db2", "db", "DB", "X"},
		"PWD":  {"", "DB.", "DB_", "DB-", "DB2"},
	} {
		for _, prefix := range prefixes {
			for _, suffix := range suffixes {
				if strings.ToUpper(word) == word {
					suffix = strings.ReplaceAll(strings.ReplaceAll(suffix, "Hash", "_HASH"), "Key", "_KEY")
					suffix = strings.ReplaceAll(suffix, "ID", "_ID")
				}
				assert.True(t, re.MatchString(prefix+word+suffix), prefix+word+suffix)
			}
		}
	}
	for _, name := range []string{"Passive", "Passport", "Compass", "ByPassed", "dbpasscount", "Passenger2"} {
		assert.NotRegexp(t, re, name)
	}
}

// redact masks as the collector does, which uses Go's regexp too. So a wrong pattern shows without a collector.
func redact(s string) string {
	for i, re := range compiledRedactions() {
		s = re.ReplaceAllString(s, redactions[i].replacement)
	}
	return s
}

var compiledRedactions = sync.OnceValue(func() []*regexp.Regexp {
	res := make([]*regexp.Regexp, len(redactions))
	for i, r := range redactions {
		res[i] = regexp.MustCompile(r.pattern)
	}
	return res
})

func TestRedactions(t *testing.T) {
	t.Parallel()

	for line, want := range map[string]string{
		"Authorization: Bearer hunter2 password=hunter2 glsa_abc_123 ok":  "Authorization: [REDACTED] password=[REDACTED] [REDACTED] ok",
		"Authorization: glsa_abc_123":                                     "Authorization: [REDACTED]",
		`{"token":"hunter2","user":"bob"}`:                                `{"token":"[REDACTED]","user":"bob"}`,
		"password => 'hunter2'":                                           "password => '[REDACTED]'",
		"root:hunter2@tcp(db1:3306)/app":                                  "root:[REDACTED]@tcp(db1:3306)/app",
		`{"cmd":"mysql --password \"alpha hunter2\" -h db","user":"bob"}`: `{"cmd":"mysql --password [REDACTED] -h db","user":"bob"}`,
		`{"cmd":"mysql --password hunter2","user":"bob"}`:                 `{"cmd":"mysql --password [REDACTED]","user":"bob"}`,
		`{"msg":"ran \"mysql --password hunter2\" twice"}`:                `{"msg":"ran \"mysql --password [REDACTED]\" twice"}`,
		`mysql --password " hunter2" -h db`:                               "mysql --password [REDACTED] -h db",
		`AUTH "default" "alpha hunter2" ok`:                               "AUTH [REDACTED] ok",
		"ALTER ROLE a PASSWORD $t$hunter2$t$ VALID UNTIL 'infinity'":      "ALTER ROLE a PASSWORD $t$[REDACTED]$t$ VALID UNTIL 'infinity'",
	} {
		assert.Equal(t, want, redact(line))
	}
	for _, line := range corpus(t, "must-mask") {
		masked := redact(line)
		assert.NotContains(t, masked, "hunter2", line)
		assert.Contains(t, masked, "[REDACTED]", line)
	}
	for _, line := range append(corpus(t, "must-keep"), corpus(t, "known-gaps")...) {
		assert.Equal(t, line, redact(line))
	}
}

// A value ends with its line, whether the text has a line break or the two characters of one, as in a JSON text.
func TestRedactionsOfLines(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]string{
		"AUTH hunter2\nAUTH hunter2\nPING":                    "AUTH [REDACTED]\nAUTH [REDACTED]\nPING",
		"AUTH default hunter2\nGET a":                         "AUTH [REDACTED]\nGET a",
		"Authorization: hunter2\r\nCookie: a=hunter2":         "Authorization: [REDACTED]\r\nCookie: [REDACTED]",
		"Authorization: Basic hunter2\r\nHost: app":           "Authorization: [REDACTED]\r\nHost: app",
		"requirepass hunter2\nmasterauth hunter2\nport 1":     "requirepass [REDACTED]\nmasterauth [REDACTED]\nport 1",
		"a --password hunter2\nb --password hunter2\nc":       "a --password [REDACTED]\nb --password [REDACTED]\nc",
		"ALTER USER a\nPASSWORD 'hunter2'\nVALID":             "ALTER USER a\nPASSWORD '[REDACTED]'\nVALID",
		"the token is\nglsa_hunter2\nok":                      "the token is\n[REDACTED]\nok",
		"cookie:\n  secret: \"hunter2\"\nport: 80":            "cookie:\n  secret: \"[REDACTED]\"\nport: 80",
		"session-cookie:\r\nadmin_password: 'hunter2'":        "session-cookie:\r\nadmin_password: '[REDACTED]'",
		"Cookie: a=hunter2\nrequirepass \"hunter2\"\nport 80": "Cookie: [REDACTED]\nrequirepass [REDACTED]\nport 80",
		"Cookie:\r\nHost: app":                                "Cookie:\r\nHost: app",
		"Cookie: a=hunter2\npassword='hunter2'\nHost: app":    "Cookie: [REDACTED]\npassword='[REDACTED]'\nHost: app",
	} {
		assert.Equal(t, want, redact(text))
		escape := strings.NewReplacer("\n", `\n`, "\r", `\r`)
		assert.Equal(t, escape.Replace(want), redact(escape.Replace(text)))
	}

	// A line of a script or a config file in the field of a structured log.
	for _, line := range corpus(t, "must-mask") {
		if strings.ContainsAny(line, `"\`) {
			continue
		}
		for _, br := range []string{`\n`, `\r\n`, "\n"} {
			text := `{"text":"first` + br + line + br + line + br + `last"}`
			assert.NotContains(t, redact(text), "hunter2", text)
		}
	}
}

// No secret hides the name of another one, which can be on the same line or the next one.
func TestRedactionsNextToACookie(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]string{
		`{"msg":"cookie: secret=\"hunter2\"","id":"7"}`:       `{"msg":"cookie: [REDACTED]\"[REDACTED]","id":"7"}`,
		`{"msg":"Cookie: a=\"hunter2\"; b=hunter2","id":"7"}`: `{"msg":"Cookie: [REDACTED]","id":"7"}`,
		`{"conf":"cookie: \r\nadmin_password: 'hunter2'"}`:    `{"conf":"cookie: \r\nadmin_password: '[REDACTED]'"}`,
		`{"cookie":"a=","user":"bob"}`:                        `{"cookie":"[REDACTED]","user":"bob"}`,
		`{"cookie":"a=hunter2; b=hunter2","user":"bob"}`:      `{"cookie":"[REDACTED]","user":"bob"}`,
		`cookie="a=hunter2" user="bob"`:                       `cookie="[REDACTED]" user="bob"`,
		"cookie: \nport: 80":                                  "cookie: \nport: 80",
	} {
		assert.Equal(t, want, redact(text))
	}

	for _, cookie := range []string{"cookie:", "Cookie: a=hunter2", `Set-Cookie: a="hunter2"; Path=/`, "session-cookie = a"} {
		for _, line := range corpus(t, "must-mask") {
			for _, sep := range []string{" ", "; ", "\n", "\r\n  ", `\n`, `\r\n  `} {
				text := cookie + sep + line
				assert.NotContains(t, redact(text), "hunter2", text)
			}
		}
	}
}

// The mask must not look like a secret, because a sender can mask its logs too.
func TestRedactionsOfMaskedText(t *testing.T) {
	t.Parallel()

	secrets := []string{
		"curl -H 'Authorization: Bearer hunter2' http://app", "Authorization: [Basic hunter2]", `"Authorization":["Basic hunter2"]`,
		`Authorization: "[hunter2"`, "Authorization: [[hunter2]]", "Authorization => [ 'Basic hunter2' ] next word", "Authorization: hunter2 and more words",
		`Authorization: \hunter2`, "AUTH hunter2 and more words", "AUTH default hunter2 and more words", "AUTH [REDACTED]hunter2",
	}
	for _, line := range secrets {
		assert.NotContains(t, redact(line), "hunter2", line)
	}
	lines := secrets
	for _, section := range []string{"must-mask", "must-keep", "known-gaps"} {
		lines = append(lines, corpus(t, section)...)
	}
	for _, line := range lines {
		masked := redact(line)
		assert.Equal(t, masked, redact(masked), line)
	}
}
