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

// Package otel runs the OpenTelemetry Collector of PMM Server and looks after the logs it stores in ClickHouse.
package otel

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	maxRequestBodySize = 4 << 20
	memoryLimitMiB     = 256

	// A batch stays in memory until ClickHouse has it, so its bytes and the number of consumers limit the memory that a
	// ClickHouse outage takes. A single record above the maximum is lost, and a request can become 6 times as large:
	// JSON writes a control character with 6.
	batchMinBytes  = 1 << 20
	batchMaxBytes  = 8 * maxRequestBodySize
	queueConsumers = 4

	fileStorage = "file_storage"
	otlp        = "otlp"
	clickHouse  = "clickhouse"

	memoryLimiter      = "memory_limiter"
	resourceIdentity   = "resource/identity"
	transformIdentity  = "transform/identity"
	transformTimestamp = "transform/timestamp"
	filterRetention    = "filter/retention"
	transformStringify = "transform/stringify"
	transformRedact    = "transform/redact"
	redactionKeys      = "redaction/keys"
)

const (
	// The names of secrets in the text and in attributes. The first letters allow both cases for camelCase names.
	secretNames = `[Pp]ass(?:word|wd|phrase)|[Ss]ecret(?:[._-]?(?:[Aa]ccess[._-]?)?[Kk]ey)?|(?:[Aa]ccess|[Pp]rivate|[Ee]ncryption|[Aa]pi)[._-]?[Kk]ey|` +
		`[Tt]oken|[Rr]equirepass|[Mm]asterauth`
	// The name in front of a secret. The patterns that use it ignore the case.
	secretKey = `(?:` + secretNames + `|pwd)`
	// A quoted value up to its closing quote, with escaped quotes in it.
	inSingleQuotes = `(?:[^'\\]|\\.|'')*`
	inDoubleQuotes = `(?:[^"\\]|\\.)*`
	// A quoted value with its quotes, even when it isn't closed. The quotes can be escaped themselves, as in a JSON text.
	singleQuoted = `(?:\\'(?:[^'\\]|\\[^'\\]|\\\\\\?.)*(?:\\')?|'` + inSingleQuotes + `'?)`
	doubleQuoted = `(?:\\"(?:[^"\\]|\\[^"\\]|\\\\\\?.)*(?:\\")?|"` + inDoubleQuotes + `"?)`
	// In a JSON text, a line break and a tab are written as \n, \r and \t, with more backslashes in a JSON text inside of
	// another one. They end a value, and a word can start after them.
	escapedSpace = `(?-i:\\+[nrt])`
	space        = `(?:\s|` + escapedSpace + `)`
	wordStart    = `(?:\b|` + escapedSpace + `)`
	// The space inside a line, and after the name of a command, which can go on after a backslash at the end of a line.
	blank        = `(?-i:[ \t]|\\+t)`
	continuation = `(?-i:\\(?:\r?\n|\\(?:\\r)?\\n))`
	gap          = `(?:\s|` + blank + `|` + continuation + `)+` + escapedSpace + `*`
	// The value after a command line flag, and after a Redis command, where a word can have a single quote in it.
	flagValue  = `(?:` + doubleQuoted + `|` + singleQuoted + `|(?:[^\s"'\\]|(?-i:\\+[^\s"'\\nrt]))+)`
	redisWord  = `(?:[^\s"\\]|(?-i:\\+[^\s"\\nrt]))`
	redisValue = `(?:` + doubleQuoted + `|` + singleQuoted + redisWord + `*|` + redisWord + `+)`

	// A cookie header or key up to its value, which is on the same line, a value in quotes, and cookies without quotes.
	cookieName     = wordStart + `(?:set-)?cookie\\?["']?` + blank + `*(?:=>|[:=])` + blank + `*(?:\\?["'])?`
	cookiePair     = `[^\s=;,"'\\]+=[^\s;"'\\>][^\s;"'\\]*`
	cookieInQuotes = `=(?:"[^"\\\s,;]*"|\\"[^"\\\s,;]*\\")`
	cookies        = cookiePair + `(?:(?:;|` + blank + `)` + blank + `*` + cookiePair + `)*`

	// What comes before the quoted password in a CREATE USER or ALTER USER statement.
	identifiedBy = `identified` + space + `+(?:with` + space + `+\S+` + space + `+)?(?:by|as)` + space + `+`

	// The name of an attribute whose whole value is a secret. A name can have anything in front of these words, such as
	// "PGPASSWORD", but no lower case letter behind them, so that "tokenizer" doesn't match.
	secretWords     = `(?:` + secretNames + `|[Aa]uthorization|[Cc]ookie|[Cc]redential)s?`
	secretAttribute = `(?i:` + secretWords + `(?:$|[^a-z]))|` + secretWords + `[A-Z]` +
		// These two are part of many other words, so they must be whole: "bypass" and "compass" don't match.
		`|(?i:(?:^|[^a-z])(?:pass|pwd)(?:$|[^a-z]))|(?:Pass|Pwd)(?:$|[^a-z])|(?:^|[^A-Za-z])(?:pass|pwd)[A-Z]`
)

// redactions are the patterns that mask secrets in a text, applied in this order. They leave a masked text as it is,
// because a sender can mask its logs too.
var redactions = []struct{ pattern, replacement string }{
	// Before the tokens: it masks the scheme and the token together.
	// The brackets are lazy, so that the one of the mask isn't taken for the one of a list.
	{
		`(?i)(authorization\\?["']?\s*(?:=>|[:=])\s*(?:\[\s*)*?\\?["']?(?:\[\s*)*?)` +
			`(?:\[REDACTED\]|[^\s"',\[\]\\][^\s"',\]\\]*(?:` + blank + `+[^\s"',\]\\]+)?)`, `$1[REDACTED]`,
	},
	{`(?i)(bearer\s+)[A-Za-z0-9._~+/=-]+`, `$1[REDACTED]`},
	{`(` + wordStart + `)(?:glsa|pmmat)_[A-Za-z0-9_]+`, `$1[REDACTED]`},
	// Before the patterns that can take the name of the cookie for a value. A name without a value stays, such as secret="x".
	{`(?i)(` + cookieName + `)` + cookies, `$1[REDACTED]`},
	{`(?i)(` + secretKey + `\\"\s*(?:=>|[:=])\s*\\")[^"\\]*`, `$1[REDACTED]`},
	{`(?i)(` + secretKey + `["']?\s*(?:=>|[:=])\s*\\?")` + inDoubleQuotes, `$1[REDACTED]`},
	{`(?i)(` + secretKey + `["']?\s*(?:=>|[:=])\s*')` + inSingleQuotes, `$1[REDACTED]`},
	{`(?i)(password\s*=\s*)[^\s&;,"'\[\\>][^\s&;,"'\[\\]*`, `$1[REDACTED]`},
	// At least 4 characters, so that MySQL's "(using password: YES)" stays readable.
	{`(?i)(` + secretKey + `["']?\s*(?:=>|[:=])\s*)[^\s"',&;)\[\\]{4,}`, `$1[REDACTED]`},
	{`(://[^:/@\s]*:)[^@/\s]+@`, `$1[REDACTED]@`},
	{`([^\s:]:)[^@\s]+(@(?:tcp|udp|unix)\()`, `$1[REDACTED]$2`},
	{`(?i)(` + identifiedBy + `')` + inSingleQuotes, `$1[REDACTED]`},
	{`(?i)(` + identifiedBy + `")` + inDoubleQuotes, `$1[REDACTED]`},
	{`(?i)(` + wordStart + `password` + space + `+E?')` + inSingleQuotes, `$1[REDACTED]`},
	{`(?i)(` + wordStart + `password` + space + `+\$[A-Za-z0-9_]*\$)[^$]*`, `$1[REDACTED]`},
	{
		`(?i)(` + wordStart + `set` + space + `+password` + space + `+for` + space + `[^=]*=` + space + `*` +
			`(?:password` + space + `*\(` + space + `*)?')` + inSingleQuotes, `$1[REDACTED]`,
	},
	{`(?i)(` + wordStart + `(?:requirepass|masterauth)\\?"?` + gap + `)` + redisValue, `$1[REDACTED]`},
	{`(?i)("auth"\s+)` + doubleQuoted + `(?:\s+` + doubleQuoted + `)?`, `$1[REDACTED]`},
	// The second word is the password after a user name, and only on the same line: the next one can start with AUTH too.
	{
		`(` + wordStart + `AUTH` + gap + `(?:\\+` + gap + `)?)` +
			`(?:\[REDACTED\]` + redisWord + `*|` + redisValue + `(?:(?:` + blank + `|` + continuation + `)+` + redisValue + `)?)`, `$1[REDACTED]`,
	},
	{`(?i)(--?` + secretKey + gap + `)` + flagValue, `$1[REDACTED]`},
	// The last one, because it masks the rest of the line up to a quote, with the names of other secrets in it.
	{`(?i)(` + cookieName + `)(?:` + cookieInQuotes + `|[^\s"'\\])(?:` + cookieInQuotes + `|[^"'\\\r\n])*`, `$1[REDACTED]`},
}

// ServerConfigParams are the values that the config of the server collector depends on.
type ServerConfigParams struct {
	ClickHouseAddr string
	Database       string
	Username       string
	Password       string

	ReceiverEndpoint  string
	TelemetryEndpoint string

	// QueueDir keeps the accepted records on disk until ClickHouse has them, up to QueueBytes.
	QueueDir   string
	QueueBytes int64

	LogsRetentionDays uint32
}

type collectorConfig struct {
	Receivers  receivers      `yaml:"receivers"`
	Processors map[string]any `yaml:"processors"`
	Exporters  exporters      `yaml:"exporters"`
	Extensions extensions     `yaml:"extensions"`
	Service    service        `yaml:"service"`
}

type receivers struct {
	OTLP struct {
		Protocols struct {
			HTTP httpProtocol `yaml:"http"`
		} `yaml:"protocols"`
	} `yaml:"otlp"`
}

type httpProtocol struct {
	Endpoint           string `yaml:"endpoint"`
	MaxRequestBodySize int    `yaml:"max_request_body_size"`
	IncludeMetadata    bool   `yaml:"include_metadata"`
}

type memoryLimiterConfig struct {
	CheckInterval string `yaml:"check_interval"`
	LimitMiB      int    `yaml:"limit_mib"`
}

type resourceConfig struct {
	Attributes []attributeAction `yaml:"attributes"`
}

type attributeAction struct {
	Key         string `yaml:"key"`
	FromContext string `yaml:"from_context,omitempty"`
	Action      string `yaml:"action"`
}

type transformConfig struct {
	ErrorMode     string           `yaml:"error_mode"`
	LogStatements []statementGroup `yaml:"log_statements"`
}

type statementGroup struct {
	Context    string   `yaml:"context"`
	Statements []string `yaml:"statements"`
}

type filterConfig struct {
	ErrorMode     string   `yaml:"error_mode"`
	LogConditions []string `yaml:"log_conditions"`
}

type redactionConfig struct {
	AllowAllKeys       bool     `yaml:"allow_all_keys"`
	BlockedKeyPatterns []string `yaml:"blocked_key_patterns"`
	Summary            string   `yaml:"summary"`
}

type exporters struct {
	ClickHouse clickHouseExporter `yaml:"clickhouse"`
}

type clickHouseExporter struct {
	Endpoint       string         `yaml:"endpoint"`
	Database       string         `yaml:"database"`
	Username       string         `yaml:"username"`
	Password       string         `yaml:"password"`
	LogsTableName  string         `yaml:"logs_table_name"`
	CreateSchema   bool           `yaml:"create_schema"`
	Timeout        string         `yaml:"timeout"`
	AsyncInsert    bool           `yaml:"async_insert"`
	RetryOnFailure retryOnFailure `yaml:"retry_on_failure"`
	SendingQueue   sendingQueue   `yaml:"sending_queue"`
}

type retryOnFailure struct {
	Enabled         bool   `yaml:"enabled"`
	InitialInterval string `yaml:"initial_interval"`
	MaxInterval     string `yaml:"max_interval"`
	// 0 retries without a limit. It must be in the file: without the key the exporter gives up after its default.
	MaxElapsedTime int `yaml:"max_elapsed_time"`
}

type sendingQueue struct {
	Enabled      bool       `yaml:"enabled"`
	Storage      string     `yaml:"storage"`
	Sizer        string     `yaml:"sizer"`
	QueueSize    int64      `yaml:"queue_size"`
	NumConsumers int        `yaml:"num_consumers"`
	Batch        queueBatch `yaml:"batch"`
}

type queueBatch struct {
	Sizer        string `yaml:"sizer"`
	MinSize      int    `yaml:"min_size"`
	MaxSize      int    `yaml:"max_size"`
	FlushTimeout string `yaml:"flush_timeout"`
}

type extensions struct {
	FileStorage fileStorageConfig `yaml:"file_storage"`
}

type fileStorageConfig struct {
	Directory  string            `yaml:"directory"`
	Compaction storageCompaction `yaml:"compaction"`
	FSync      bool              `yaml:"fsync"`
	Recreate   bool              `yaml:"recreate"`
}

type storageCompaction struct {
	OnStart   bool   `yaml:"on_start"`
	Directory string `yaml:"directory"`
}

type service struct {
	Extensions []string `yaml:"extensions"`
	Telemetry  struct {
		Metrics telemetryMetrics `yaml:"metrics"`
	} `yaml:"telemetry"`
	Pipelines struct {
		Logs pipeline `yaml:"logs"`
	} `yaml:"pipelines"`
}

type telemetryMetrics struct {
	Level   string            `yaml:"level"`
	Readers []telemetryReader `yaml:"readers"`
}

type telemetryReader struct {
	Pull struct {
		Exporter struct {
			Prometheus prometheusEndpoint `yaml:"prometheus"`
		} `yaml:"exporter"`
	} `yaml:"pull"`
}

type prometheusEndpoint struct {
	Host string `yaml:"host"`
	Port int    `yaml:"port"`
}

type pipeline struct {
	Receivers  []string `yaml:"receivers"`
	Processors []string `yaml:"processors"`
	Exporters  []string `yaml:"exporters"`
}

// ServerCollectorConfig returns the config file of the collector that receives, cleans and stores the logs.
func ServerCollectorConfig(p ServerConfigParams) ([]byte, error) {
	telemetryHost, port, err := net.SplitHostPort(p.TelemetryEndpoint)
	if err != nil {
		return nil, fmt.Errorf("invalid telemetry endpoint: %w", err)
	}
	telemetryPort, err := strconv.Atoi(port)
	if err != nil {
		return nil, fmt.Errorf("invalid telemetry port: %w", err)
	}

	var cfg collectorConfig
	cfg.Receivers.OTLP.Protocols.HTTP = httpProtocol{
		Endpoint:           escapeConfmap(p.ReceiverEndpoint),
		MaxRequestBodySize: maxRequestBodySize,
		IncludeMetadata:    true,
	}
	cfg.Processors = processors(p.LogsRetentionDays)
	cfg.Exporters.ClickHouse = clickHouseExporter{
		Endpoint:      escapeConfmap("tcp://" + p.ClickHouseAddr + "?dial_timeout=10s"),
		Database:      escapeConfmap(p.Database),
		Username:      escapeConfmap(p.Username),
		Password:      escapeConfmap(p.Password),
		LogsTableName: logsTable,
		Timeout:       "10s",
		RetryOnFailure: retryOnFailure{
			Enabled:         true,
			InitialInterval: "5s",
			MaxInterval:     "30s",
		},
		SendingQueue: sendingQueue{
			Enabled:      true,
			Storage:      fileStorage,
			Sizer:        "bytes",
			QueueSize:    p.QueueBytes,
			NumConsumers: queueConsumers,
			Batch:        queueBatch{Sizer: "bytes", MinSize: batchMinBytes, MaxSize: batchMaxBytes, FlushTimeout: "5s"},
		},
	}
	queueDir := escapeConfmap(p.QueueDir)
	cfg.Extensions.FileStorage = fileStorageConfig{
		Directory:  queueDir,
		Compaction: storageCompaction{OnStart: true, Directory: queueDir},
		FSync:      true,
		Recreate:   true,
	}
	cfg.Service.Extensions = []string{fileStorage}
	var reader telemetryReader
	reader.Pull.Exporter.Prometheus = prometheusEndpoint{Host: escapeConfmap(telemetryHost), Port: telemetryPort}
	cfg.Service.Telemetry.Metrics = telemetryMetrics{Level: "normal", Readers: []telemetryReader{reader}}
	cfg.Service.Pipelines.Logs = pipeline{
		Receivers: []string{otlp},
		Processors: []string{
			memoryLimiter, resourceIdentity, transformIdentity, transformTimestamp, filterRetention,
			transformStringify, transformRedact, redactionKeys,
		},
		Exporters: []string{clickHouse},
	}

	b, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal the collector config: %w", err)
	}
	return b, nil
}

func processors(logsRetentionDays uint32) map[string]any {
	return map[string]any{
		memoryLimiter: memoryLimiterConfig{CheckInterval: "1s", LimitMiB: memoryLimitMiB},

		// A sender can't set these three. nginx puts the node of the sender's token into the header.
		resourceIdentity: resourceConfig{Attributes: []attributeAction{
			{Key: "pmm.token_node_id", Action: "delete"},
			{Key: "pmm.sent_node_id", Action: "delete"},
			{Key: "pmm.identity_verified", Action: "delete"},
			{Key: "pmm.token_node_id", FromContext: "metadata.x-pmm-node-id", Action: "upsert"},
		}},
		transformIdentity: transform("resource",
			`set(resource.attributes["pmm.sent_node_id"], resource.attributes["pmm.node_id"]) where resource.attributes["pmm.token_node_id"] != nil `+
				`and resource.attributes["pmm.node_id"] != nil and resource.attributes["pmm.node_id"] != resource.attributes["pmm.token_node_id"]`,
			`set(resource.attributes["pmm.identity_verified"], "true") where resource.attributes["pmm.token_node_id"] != nil `+
				`and resource.attributes["pmm.sent_node_id"] == nil`,
			`set(resource.attributes["pmm.identity_verified"], "false") where resource.attributes["pmm.identity_verified"] == nil`,
			`set(resource.attributes["pmm.node_id"], resource.attributes["pmm.token_node_id"]) where resource.attributes["pmm.token_node_id"] != nil`,
			`delete_key(resource.attributes, "pmm.token_node_id")`,
		),

		// A record without a time gets the time the node read it. One from the future gets the current time and keeps its
		// own in an attribute.
		transformTimestamp: transform("log",
			`delete_key(log.attributes, "pmm.original_timestamp")`,
			`set(log.time, log.observed_time) where log.time_unix_nano == 0`,
			`set(log.time, Now()) where log.time_unix_nano == 0`,
			`set(log.attributes["pmm.original_timestamp"], String(log.time_unix_nano)) where log.time > Now() + Duration("24h")`,
			`set(log.time, Now()) where log.attributes["pmm.original_timestamp"] != nil`,
		),
		filterRetention: filterConfig{
			ErrorMode:     "ignore",
			LogConditions: []string{fmt.Sprintf(`log.time < Now() - Duration("%dh")`, uint64(logsRetentionDays)*24)}, //nolint:mnd
		},

		// The redactions read only text, so maps and lists become their JSON text first.
		transformStringify: transformConfig{ErrorMode: "ignore", LogStatements: []statementGroup{
			{Context: "resource", Statements: []string{`stringify_all(resource.attributes)`}},
			{Context: "scope", Statements: []string{`stringify_all(scope.attributes)`}},
			{Context: "log", Statements: []string{
				`stringify_all(log.attributes)`,
				`set(log.body, String(log.body)) where IsMap(log.body) or IsList(log.body)`,
			}},
		}},
		transformRedact: transformConfig{ErrorMode: "ignore", LogStatements: []statementGroup{
			// Not with the logs, because that masks them again for each log.
			{Context: "resource", Statements: redactStatements(`replace_all_patterns(resource.attributes, "value"`)},
			{Context: "scope", Statements: redactStatements(
				`replace_all_patterns(scope.attributes, "value"`,
				"replace_pattern(scope.name",
				"replace_pattern(scope.version",
			)},
			{Context: "log", Statements: redactStatements(
				"replace_pattern(log.body",
				"replace_pattern(log.event_name",
				"replace_pattern(log.severity_text",
				`replace_all_patterns(log.attributes, "value"`,
			)},
		}},
		redactionKeys: redactionConfig{
			AllowAllKeys:       true,
			BlockedKeyPatterns: []string{escapeConfmap(secretAttribute)},
			Summary:            "silent",
		},
	}
}

// redactStatements returns the redactions for each target, which is the beginning of a statement.
func redactStatements(targets ...string) []string {
	res := make([]string, 0, len(targets)*len(redactions))
	for _, target := range targets {
		for _, r := range redactions {
			statement := target + ", " + strconv.Quote(r.pattern) + ", " + strconv.Quote(r.replacement) + ")"
			res = append(res, escapeConfmap(statement))
		}
	}
	return res
}

// transform returns a transform processor that goes on with the next statement when one fails.
func transform(context string, statements ...string) transformConfig {
	return transformConfig{
		ErrorMode:     "ignore",
		LogStatements: []statementGroup{{Context: context, Statements: statements}},
	}
}

// escapeConfmap returns s with every dollar sign doubled, because the collector expands ${env:NAME} in its config.
func escapeConfmap(s string) string {
	return strings.ReplaceAll(s, "$", "$$")
}
