// Copyright (C) 2023 Percona LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//  http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package inventory

import (
	"fmt"

	"github.com/percona/pmm/admin/commands"
	"github.com/percona/pmm/admin/pkg/flags"
)

// Helper function to convert log level pointer to API enum for change commands.
func convertLogLevelPtr(level *flags.LogLevel) *string {
	if level == nil {
		return nil
	}

	return level.EnumValue()
}

// parseChangeDisableCollectors trims the collector names, which Kong splits on commas without trimming, and keeps nil
// for an unset flag apart from an empty slice for an empty one, which clears the stored list.
func parseChangeDisableCollectors(collectors []string) []string {
	if collectors == nil {
		return nil
	}

	return append([]string{}, commands.ParseDisableCollectors(collectors)...)
}

// checkDisabledCollectorsCleared returns an error when PMM Server kept the disabled collectors it was asked to clear, as
// an older PMM Server does.
func checkDisabledCollectorsCleared(requested, stored []string) error {
	if len(requested) == 0 && len(stored) != 0 {
		return fmt.Errorf("PMM Server kept disabled collectors %v: clearing them needs a newer PMM Server; any other requested changes were applied", stored)
	}

	return nil
}
