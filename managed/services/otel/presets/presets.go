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

// Package presets has the log parser presets that ship with PMM, and checks presets. A preset is a list of operators
// that the OpenTelemetry Collector runs on each record of a log to find its time, severity and message.
package presets

import (
	"bytes"
	"embed"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/percona/pmm/utils/logoperators"
	"github.com/percona/pmm/version"
)

//go:embed builtin/*.yml
var builtinFS embed.FS

// Preset is a log parser preset.
type Preset struct {
	Name        string
	Description string
	// A YAML list.
	OperatorsYAML string
	// Older agents do not know all of its operators.
	MinAgentVersion string
	// Whether a user can choose it for a log.
	Selectable bool
}

// presetFile is the content of builtin/<name>.yml.
type presetFile struct {
	Name            string    `yaml:"name"`
	Description     string    `yaml:"description"`
	MinAgentVersion string    `yaml:"min_agent_version"`
	Selectable      bool      `yaml:"selectable"`
	Operators       yaml.Node `yaml:"operators"`
}

// BuiltIn returns the presets that ship with PMM. It fails on a preset that pmm-agent would refuse.
func BuiltIn() ([]Preset, error) {
	files, err := builtinFS.ReadDir("builtin")
	if err != nil {
		return nil, err
	}

	presets := make([]Preset, 0, len(files))
	for _, f := range files {
		b, err := builtinFS.ReadFile("builtin/" + f.Name())
		if err != nil {
			return nil, err
		}
		p, err := parsePreset(f.Name(), b)
		if err != nil {
			return nil, err
		}
		presets = append(presets, p)
	}
	return presets, nil
}

func parsePreset(fileName string, content []byte) (Preset, error) {
	var f presetFile
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	decoder.KnownFields(true)
	err := decoder.Decode(&f)
	if err != nil {
		return Preset{}, fmt.Errorf("%s: %w", fileName, err)
	}
	if f.Name != strings.TrimSuffix(fileName, ".yml") {
		return Preset{}, fmt.Errorf("%s: the name is '%s'", fileName, f.Name)
	}
	_, err = version.Parse(f.MinAgentVersion)
	if err != nil {
		return Preset{}, fmt.Errorf("%s: invalid min_agent_version '%s'", fileName, f.MinAgentVersion)
	}

	operators, err := encode(&f.Operators)
	if err != nil {
		return Preset{}, fmt.Errorf("%s: %w", fileName, err)
	}
	err = logoperators.Check(operators, logoperators.Node)
	if err != nil {
		return Preset{}, fmt.Errorf("%s: %w", fileName, err)
	}

	return Preset{
		Name:            f.Name,
		Description:     f.Description,
		OperatorsYAML:   operators,
		MinAgentVersion: f.MinAgentVersion,
		Selectable:      f.Selectable,
	}, nil
}

func encode(v any) (string, error) {
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(2) //nolint:mnd
	err := encoder.Encode(v)
	if err != nil {
		return "", err
	}
	return buf.String(), nil
}
