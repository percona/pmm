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

package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/utils/logger"
)

// ErrServiceAccountNotFound reports that Grafana holds no service account for the Node. A Node which no
// pmm-agent ever registered has none, so its removal meets this and is not a failure. Every other
// failure leaves a live token behind and is, so the two must not look alike to the caller.
var ErrServiceAccountNotFound = errors.New("service account not found")

// serviceAccountTimeout bounds the Grafana calls of this file, so that an unresponsive Grafana does not
// hold the caller.
const serviceAccountTimeout = 10 * time.Second

// ServiceAccountRemover deletes the Grafana service account of a Node.
type ServiceAccountRemover interface {
	DeleteServiceAccount(ctx context.Context, nodeName string, force bool) (string, error)
}

// HasServiceAccount reports whether the Node's pmm-agent may authenticate with a Grafana service account
// token, as on Nodes registered before PMM issued its own tokens. Call it before removing the Node.
func HasServiceAccount(q *reform.Querier, node *models.Node) (bool, error) {
	if node.NodeType != models.GenericNodeType && node.NodeType != models.ContainerNodeType {
		return false, nil
	}

	issued, err := models.NodeHasClientToken(q, node.NodeID)
	if err != nil {
		return false, err
	}

	return !issued, nil
}

// RemoveNodeServiceAccount deletes the Grafana service account of a Node whose removal is committed, and
// returns a warning for the caller; the Node is gone, so neither cancellation nor a failure stops that.
func RemoveNodeServiceAccount(ctx context.Context, c ServiceAccountRemover, nodeName string) string {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), serviceAccountTimeout)
	defer cancel()

	l := logger.Get(ctx)
	// Without force, Grafana keeps an account holding tokens pmm-agent did not create, and warns.
	warning, err := c.DeleteServiceAccount(cleanupCtx, nodeName, false)
	switch {
	case errors.Is(err, ErrServiceAccountNotFound):
		// A Node no pmm-agent ever registered, one added through the inventory API among them, has none.
		l.Debugf("Node %s had no service account to delete.", nodeName)
		return ""
	case err != nil:
		l.Warnf("Failed to delete the service account of node %s: %s", nodeName, err)
		return fmt.Sprintf("Node %s was removed, but its Grafana service account was not deleted, so the"+
			" token of its pmm-agent is still live: %s", nodeName, err)
	case warning != "":
		// Also on the record here: the response reaches one caller, who may discard it, while a credential
		// outliving its Node is worth being able to find afterwards.
		l.Warnf("Service account of node %s: %s", nodeName, warning)
	}

	return warning
}
