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

import "context"

// supervisordService is a subset of methods of supervisord.Service used by this package.
type supervisordService interface {
	UpdateOtelCollector(run bool) (bool, error)
	RestartSupervisedService(ctx context.Context, serviceName string) error
	StopSupervisedService(serviceName string) error
	ProgramState(ctx context.Context, program string) *bool
	ProgramStatus(ctx context.Context, program string) string
}

// stateUpdater is a subset of methods of agents.StateUpdater used by this package.
type stateUpdater interface {
	RequestStateUpdate(ctx context.Context, pmmAgentID string)
}
