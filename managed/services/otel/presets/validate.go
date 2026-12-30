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

package presets

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/percona/pmm/utils/logoperators"
)

const validateTimeout = 10 * time.Second

// CheckCustom returns an error if the operators of a user's preset break a rule. It does not ask the collector: a Validator does.
func CheckCustom(operatorsYAML string) error {
	return logoperators.Check(operatorsYAML, logoperators.Custom)
}

// Validator asks the collector whether it accepts the operators of a preset. It does not know our own rules, which
// CheckCustom has: the collector also accepts operators that write files.
type Validator interface {
	Validate(ctx context.Context, operatorsYAML string) error
}

type validator struct {
	path    string
	timeout time.Duration
}

// NewValidator returns a Validator that runs the collector at this path.
func NewValidator(otelcolPath string) Validator { //nolint:ireturn // callers replace it in their tests
	return &validator{path: otelcolPath, timeout: validateTimeout}
}

func (v *validator) Validate(ctx context.Context, operatorsYAML string) error {
	config, err := validationConfig(operatorsYAML)
	if err != nil {
		return err
	}

	// CreateTemp gives the file mode 0600.
	f, err := os.CreateTemp("", "pmm-otelcol-validate-*.yaml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) //nolint:errcheck
	_, err = f.WriteString(config)
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, v.timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, v.path, "validate", "--config="+f.Name()) //nolint:gosec // the path is from our own configuration
	// With nil, the collector would get the environment of pmm-managed.
	cmd.Env = []string{}
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err = cmd.Run()
	if ctx.Err() != nil {
		return fmt.Errorf("the collector did not finish the check of the operators: %w", ctx.Err())
	}
	exitErr, ok := errors.AsType[*exec.ExitError](err)
	// The exit code is -1 if a signal ended the collector, which says nothing about the operators.
	if ok && exitErr.ExitCode() != -1 {
		message := strings.TrimPrefix(strings.TrimSpace(stderr.String()), "Error: ")
		if message == "" {
			message = exitErr.String()
		}
		return fmt.Errorf("the collector refuses the operators: %s", message)
	}
	if err != nil {
		return fmt.Errorf("failed to run the collector: %w", err)
	}
	return nil
}

// validationConfig returns a configuration that is only good for the validate command: nothing reads or listens there.
func validationConfig(operatorsYAML string) (string, error) {
	var doc yaml.Node
	err := yaml.Unmarshal([]byte(operatorsYAML), &doc)
	if err != nil {
		return "", fmt.Errorf("the operators are not valid YAML: %w", err)
	}
	if len(doc.Content) == 0 {
		return "", errors.New("no operators")
	}
	operators := doc.Content[0]
	escapeDollars(operators)

	return encode(map[string]any{
		"receivers": map[string]any{
			"file_log": map[string]any{"include": []string{"/nonexistent"}, "operators": operators},
		},
		"exporters": map[string]any{
			"otlp_http": map[string]any{"endpoint": "http://127.0.0.1:1"},
		},
		"service": map[string]any{
			"pipelines": map[string]any{
				"logs": map[string]any{"receivers": []string{"file_log"}, "exporters": []string{"otlp_http"}},
			},
		},
	})
}

func escapeDollars(n *yaml.Node) {
	if n.Kind == yaml.ScalarNode {
		n.Value = logoperators.EscapeDollars(n.Value)
	}
	n.HeadComment, n.LineComment, n.FootComment = "", "", ""
	for _, child := range n.Content {
		escapeDollars(child)
	}
}
