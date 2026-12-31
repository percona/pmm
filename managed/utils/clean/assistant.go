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

package clean

import (
	"context"
	"time"

	"github.com/sirupsen/logrus"
	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
)

// assistantRetention is how long usage of the PMM Assistant is kept, a conversation after its last message, and a page after its last
// change and after the deletion of its last pin or link.
const assistantRetention = 90 * 24 * time.Hour

// Assistant cleans up conversations, pages and usage of the PMM Assistant past their retention.
type Assistant struct {
	db *reform.DB
}

// NewAssistant returns a new Assistant cleaner.
func NewAssistant(db *reform.DB) *Assistant {
	return &Assistant{db: db}
}

// Run starts the cleanup process.
func (c *Assistant) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	l := logrus.WithField("component", "assistant-history-cleaner")

	for {
		c.cleanup(ctx, l)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// cleanup performs a single cleanup pass.
func (c *Assistant) cleanup(ctx context.Context, l *logrus.Entry) {
	olderThan := models.Now().Add(-1 * assistantRetention)
	err := models.CleanupOldAssistantConversations(c.db.WithContext(ctx), olderThan)
	if err != nil {
		l.Error(err)
	}
	err = c.db.InTransactionContext(ctx, nil, func(tx *reform.TX) error { return models.CleanupOldAssistantPages(tx, olderThan) })
	if err != nil {
		l.Error(err)
	}
	err = models.CleanupOldAssistantUsage(c.db.WithContext(ctx), olderThan)
	if err != nil {
		l.Error(err)
	}
}
