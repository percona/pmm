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

// Package maskprocessor is a processor of PMM's OpenTelemetry Collector that masks secrets in logs.
package maskprocessor

import (
	"context"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/processor"
	"go.opentelemetry.io/collector/processor/processorhelper"

	"github.com/percona/pmm/build/otelcol/maskprocessor/mask"
)

// Config has the rules of the admin. The built-in ones always apply.
type Config struct {
	Names    []string `mapstructure:"names"`
	Patterns []string `mapstructure:"patterns"`
}

// Validate implements xconfmap.Validator.
func (c *Config) Validate() error {
	_, err := mask.New(mask.Config(*c))
	return err
}

// NewFactory returns the factory of the processor pmm_mask.
func NewFactory() processor.Factory { //nolint:ireturn
	return processor.NewFactory(
		component.MustNewType("pmm_mask"),
		func() component.Config { return &Config{} },
		processor.WithLogs(createLogs, component.StabilityLevelStable),
	)
}

func createLogs(ctx context.Context, set processor.Settings, cfg component.Config, next consumer.Logs) (processor.Logs, error) { //nolint:ireturn
	m, err := mask.New(mask.Config(*cfg.(*Config))) //nolint:forcetypeassert
	if err != nil {
		return nil, err
	}
	p := &maskProcessor{masker: m, logger: set.Logger}
	return processorhelper.NewLogs(ctx, set, cfg, next, p.processLogs, processorhelper.WithCapabilities(consumer.Capabilities{MutatesData: true}))
}
