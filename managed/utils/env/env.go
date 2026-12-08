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

// Package env provides simple environment variable utilities without dependencies on models.
package env

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	// PlatformInsecure allows PMM to skip TLS verification when connecting to Percona Platform.
	PlatformInsecure = "PMM_DEV_PERCONA_PLATFORM_INSECURE"

	// InterfaceToBind specifies the network interface that the PMM Server should bind to.
	InterfaceToBind = "PMM_INTERFACE_TO_BIND"

	// EnableAccessControl is used to enable Access Control in PMM.
	EnableAccessControl = "PMM_ENABLE_ACCESS_CONTROL"

	// EnableMCP is used to enable the Model Context Protocol endpoint (/mcp). Defaults to false.
	EnableMCP = "PMM_ENABLE_MCP"

	// MCPRawSQL allows MCP tool output to include statements with literal values. Defaults to false.
	MCPRawSQL = "PMM_MCP_RAW_SQL"

	// MCPActionTimeout bounds EXPLAIN / SHOW CREATE TABLE polling in the MCP tools. Defaults to 15s.
	MCPActionTimeout = "PMM_MCP_ACTION_TIMEOUT"

	// MCPLoopbackURL overrides the base URL the MCP tools use to call PMM's own REST API
	// (default http://127.0.0.1:8080/, nginx inside the container). Development only.
	MCPLoopbackURL = "PMM_DEV_MCP_LOOPBACK_URL"

	// PlatformAPITimeout specifies the timeout for Percona Platform API requests.
	PlatformAPITimeout = "PMM_DEV_PERCONA_PLATFORM_API_TIMEOUT"

	// PlatformAddress is the environment variable name used to store the URL for Percona Platform.
	PlatformAddress = "PMM_PERCONA_PLATFORM_ADDRESS"

	// EnableInternalPgQAN is used to enable Query Analytics for PMM's internal PostgreSQL.
	EnableInternalPgQAN = "PMM_ENABLE_INTERNAL_PG_QAN"

	// EnableExtensions is used to enable PMM Extensions.
	EnableExtensions = "PMM_ENABLE_EXTENSIONS"

	// ClickHouseNodes is used to store the ClickHouse nodes.
	ClickHouseNodes = "PMM_CLICKHOUSE_NODES"

	// ClickHouseConfig specifies the configuration for ClickHouse.
	ClickHouseConfig = "PMM_CLICKHOUSE_CONFIG"

	// AdreURL is the HolmesGPT (ADRE) base URL, applied at startup to settings.
	AdreURL = "PMM_ADRE_URL"

	// AdreTLSSkipVerify disables TLS certificate verification for PMM → HolmesGPT.
	AdreTLSSkipVerify = "PMM_ADRE_TLS_SKIP_VERIFY"

	// AdreAllowInsecureURL permits plaintext http to public ADRE/ServiceNow/callback URLs (dev/lab only).
	AdreAllowInsecureURL = "PMM_DEV_ADRE_ALLOW_INSECURE_URL"

	// OrchestratorLLMProvider selects the LLM provider for Investigations (e.g. ollama).
	OrchestratorLLMProvider = "PMM_ORCHESTRATOR_LLM_PROVIDER"
	// OrchestratorLLMURL is the base URL of the orchestrator LLM endpoint.
	OrchestratorLLMURL = "PMM_ORCHESTRATOR_LLM_URL"
	// OrchestratorLLMModel selects the model name on the orchestrator LLM provider.
	OrchestratorLLMModel = "PMM_ORCHESTRATOR_LLM_MODEL"
)

// MaxMCPActionTimeout is the longest PMM_MCP_ACTION_TIMEOUT accepted: with the call's 45 s of slack it stays under nginx's 600 s limit.
const MaxMCPActionTimeout = 9 * time.Minute

// ErrMCPActionTimeoutTooLong is wrapped by the error ParseMCPActionTimeout returns for a value longer than MaxMCPActionTimeout.
var ErrMCPActionTimeoutTooLong = errors.New("longer than the maximum of " + MaxMCPActionTimeout.String())

// LookupBool returns the boolean value of the environment variable. It tells the three states
// of an optional boolean apart:
//   - (nil, nil) when the variable is not set,
//   - (value, nil) when it holds a boolean,
//   - (nil, error) when it is set to something that is not a boolean.
//
// The error lets a caller decide what an unparsable value means for it, instead of having that
// choice made here. The envvars.ParseEnvVars parser reports the same values as configuration
// errors, and pmm-managed-init refuses to start PMM Server when it does.
func LookupBool(key string) (*bool, error) {
	v, ok := os.LookupEnv(key)
	if !ok {
		return nil, nil //nolint:nilnil
	}
	// Lowercased to match envvars.ParseEnvVars, which lowercases every value before parsing
	// (managed/utils/envvars/parser.go). Without it the two disagree on spellings that
	// strconv.ParseBool does not accept verbatim, such as "TRue", and a value this rejects can
	// still start PMM Server.
	b, err := strconv.ParseBool(strings.ToLower(v))
	if err != nil {
		return nil, fmt.Errorf("invalid value '%s' for environment variable %s: %w", v, key, err)
	}
	return &b, nil
}

// GetBool returns the boolean value of the environment variable.
// Returns false if the variable is not set or cannot be parsed as boolean.
// It does not return errors since it assumes that validation has already been done during startup.
func GetBool(key string) bool {
	b, _ := LookupBool(key)
	if b == nil {
		return false
	}
	return *b
}

// ParseMCPActionTimeout parses a PMM_MCP_ACTION_TIMEOUT value; a value longer than MaxMCPActionTimeout is ignored
// rather than refused, so its error wraps ErrMCPActionTimeoutTooLong for envvars.ParseEnvVars to report as a warning.
func ParseMCPActionTimeout(v string) (time.Duration, error) {
	d, err := time.ParseDuration(strings.ToLower(v))
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("invalid value '%s' for environment variable %s", v, MCPActionTimeout)
	}
	if d > MaxMCPActionTimeout {
		return 0, fmt.Errorf("%s=%s is %w and is ignored: the default is used", MCPActionTimeout, v, ErrMCPActionTimeoutTooLong)
	}
	return d, nil
}

// GetMCPActionTimeout returns the PMM_MCP_ACTION_TIMEOUT duration, or zero when it is not set or not accepted,
// which envvars.ParseEnvVars has reported at startup.
func GetMCPActionTimeout() time.Duration {
	d, _ := ParseMCPActionTimeout(lookupFold(MCPActionTimeout))
	return d
}

// GetMCPRawSQL reports whether PMM_MCP_RAW_SQL is true; a value that is not set or not a boolean, which
// envvars.ParseEnvVars has reported at startup, reads as false.
func GetMCPRawSQL() bool {
	b, err := strconv.ParseBool(strings.ToLower(lookupFold(MCPRawSQL)))
	return err == nil && b
}

// lookupFold returns the value of the environment variable key, or "" when it is not set, matching its name
// case-insensitively and taking the last match, as envvars.ParseEnvVars does.
func lookupFold(key string) string {
	var value string
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		if strings.EqualFold(k, key) {
			value = v
		}
	}
	return value
}

// ExtensionsEnabled reports whether PMM Extensions is enabled for this process.
//
// It deliberately does not use GetBool. The container entrypoint decides whether
// to render the side-car's nginx locations and start the side-car, and it treats only "1"
// and "true" as enabled. Accepting the wider set strconv.ParseBool allows would
// let the API report PMM Extensions as enabled on a deployment whose entrypoint judged it
// disabled, leaving the UI offering links nginx cannot route.
func ExtensionsEnabled() bool {
	v, ok := os.LookupEnv(EnableExtensions)
	return ok && (v == "1" || v == "true")
}

// GetStringSlice returns the string slice value of the environment variable.
// Returns an empty slice if the variable is not set.
func GetStringSlice(key string) []string {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return []string{}
	}

	return strings.Split(v, ",")
}
