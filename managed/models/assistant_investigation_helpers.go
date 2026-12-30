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

package models

import (
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"gopkg.in/reform.v1"
)

// Errors of the investigations of the PMM Assistant.
var (
	// ErrAssistantInvestigationsFull means that the user has MaxAssistantInvestigations investigations.
	ErrAssistantInvestigationsFull = errors.New("user has the maximum number of investigations")
	// ErrAssistantNotShareable means that the investigation can hold data that its author read with other permissions.
	ErrAssistantNotShareable = errors.New("investigation is not shareable")
	// ErrAssistantChatUnknown means that the investigation can't be shared, since what its author could read during the chat is unknown.
	ErrAssistantChatUnknown = errors.New("investigation is not from a saved chat")
)

// assistantReadable selects the investigations that a user ($1, with the filters $2 and the role $3) can read: the user's own ones,
// and the shared ones whose evidence the user could have loaded too.
const assistantReadable = "(user_id = $1 OR (shared AND author_role <= $3 AND ($2 = '" + string(AssistantNoFilters) + "' OR author_filters = $2)))"

// AssistantInvestigationScope is whose investigations to find.
type AssistantInvestigationScope string

// Scopes of investigations; an empty one is both.
const (
	AssistantInvestigationScopeMine   AssistantInvestigationScope = "mine"
	AssistantInvestigationScopeShared AssistantInvestigationScope = "shared"
)

// FindAssistantInvestigationsParams selects some of the investigations that a user can read. Empty fields select nothing out.
type FindAssistantInvestigationsParams struct {
	Scope       AssistantInvestigationScope
	Status      AssistantInvestigationStatus
	ServiceName string
	Search      AssistantText
}

func (p FindAssistantInvestigationsParams) conditions(user AssistantUser) (string, []any) {
	where := "WHERE " + assistantReadable
	args := []any{user.ID, user.Filters, user.Role}
	add := func(condition string, arg any) {
		args = append(args, arg)
		where += " AND " + strings.ReplaceAll(condition, "?", fmt.Sprintf("$%d", len(args)))
	}

	switch p.Scope {
	case AssistantInvestigationScopeMine:
		where += " AND user_id = $1"
	case AssistantInvestigationScopeShared:
		where += " AND user_id <> $1"
	}
	if p.Status != "" {
		add("status = ?", p.Status)
	}
	if p.ServiceName != "" {
		add("? = ANY(service_names)", p.ServiceName)
	}
	if p.Search != "" {
		add("strpos(lower(concat_ws(E'\\n', title, summary, root_cause, fix, array_to_string(service_names, E'\\n'))), lower(?)) > 0", p.Search)
	}
	return where, args
}

// FindAssistantInvestigations returns the investigations that a user can read, the last changed first and without their
// evidence. When pageSize is greater than zero, the results are paginated.
func FindAssistantInvestigations(
	q *reform.Querier, user AssistantUser, params FindAssistantInvestigationsParams, pageIndex, pageSize int,
) ([]*AssistantInvestigation, error) {
	where, args := params.conditions(user)
	// The evidence can be large, and a list doesn't show it.
	columns := AssistantInvestigationTable.Columns()
	for i, c := range columns {
		if c == "evidence" {
			columns[i] = "''"
		}
	}
	query := "SELECT " + strings.Join(columns, ", ") + " FROM assistant_investigations " + where + " ORDER BY updated_at DESC, id"
	if pageSize > 0 {
		args = append(args, pageSize, pageIndex*pageSize)
		query += fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)-1, len(args))
	}

	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to select assistant investigations: %w", err)
	}
	defer rows.Close() //nolint:errcheck

	var investigations []*AssistantInvestigation
	for {
		investigation := &AssistantInvestigation{}
		err = q.NextRow(investigation, rows)
		if errors.Is(err, reform.ErrNoRows) {
			return investigations, nil
		}
		if err != nil {
			return nil, fmt.Errorf("failed to read assistant investigations: %w", err)
		}
		investigations = append(investigations, investigation)
	}
}

// CountAssistantInvestigations returns how many investigations FindAssistantInvestigations finds on all pages.
func CountAssistantInvestigations(q *reform.Querier, user AssistantUser, params FindAssistantInvestigationsParams) (int, error) {
	where, args := params.conditions(user)
	count, err := q.Count(AssistantInvestigationTable, where, args...)
	if err != nil {
		return 0, fmt.Errorf("failed to count assistant investigations: %w", err)
	}
	return count, nil
}

// FindAssistantInvestigation returns an investigation with its evidence, or ErrNotFound if it does not exist or the user can't
// read it.
func FindAssistantInvestigation(q *reform.Querier, user AssistantUser, id string) (*AssistantInvestigation, error) {
	return findAssistantInvestigation(q, user, id, "")
}

func findAssistantInvestigation(q *reform.Querier, user AssistantUser, id, lock string) (*AssistantInvestigation, error) {
	investigation := &AssistantInvestigation{}
	err := q.SelectOneTo(investigation, "WHERE "+assistantReadable+" AND id = $4"+lock, user.ID, user.Filters, user.Role, id)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, fmt.Errorf("assistant investigation %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select assistant investigation %s: %w", id, err)
	}
	return investigation, nil
}

// checkShareable returns why the investigation can't be shared, or nil if it can.
func (i *AssistantInvestigation) checkShareable() error {
	switch {
	case i.Shareable:
		return nil
	case i.ConversationID == nil:
		return ErrAssistantChatUnknown
	default:
		return ErrAssistantNotShareable
	}
}

// CreateAssistantInvestigation saves a new investigation of a user and sets what is known of it only then. The conversation is left
// out if the user doesn't have it. Only an investigation from a conversation can be shared.
func CreateAssistantInvestigation(tx *reform.TX, user AssistantUser, investigation *AssistantInvestigation) error {
	err := lockAssistantUser(tx, user.ID)
	if err != nil {
		return err
	}
	count, err := tx.Count(AssistantInvestigationTable, "WHERE user_id = $1", user.ID)
	if err != nil {
		return fmt.Errorf("failed to count assistant investigations: %w", err)
	}
	if count >= MaxAssistantInvestigations {
		return ErrAssistantInvestigationsFull
	}

	investigation.UserID, investigation.AuthorFilters, investigation.AuthorRole = user.ID, user.Filters, user.Role
	investigation.Shareable = false
	if investigation.ConversationID != nil {
		conversation, err := findAssistantConversation(tx.Querier, user.ID, *investigation.ConversationID, " FOR SHARE")
		switch {
		case errors.Is(err, ErrNotFound):
			investigation.ConversationID = nil
		case err != nil:
			return err
		default:
			investigation.Shareable = !conversation.MixedAccess && user.hasAccess(conversation.UserFilters, conversation.UserRole)
		}
	}
	if investigation.Shared {
		err = investigation.checkShareable()
		if err != nil {
			return err
		}
	}

	now := Now()
	investigation.ID, investigation.CreatedAt, investigation.UpdatedAt = uuid.NewString(), now, now
	err = tx.Insert(investigation)
	if err != nil {
		return fmt.Errorf("failed to insert assistant investigation: %w", err)
	}
	return nil
}

// UpdateAssistantInvestigationParams are the changes of an investigation. Fields that are nil stay unchanged. The evidence and the
// access of the author can't change, so no change lets more users read the evidence than that access allows.
type UpdateAssistantInvestigationParams struct {
	Title     *AssistantText
	Status    *AssistantInvestigationStatus
	Summary   *AssistantText
	RootCause *AssistantText
	Fix       *AssistantText
	Shared    *bool
}

// UpdateAssistantInvestigation changes a user's investigation, or returns ErrNotFound if it does not exist or is another user's.
// New texts that the user wrote with another access than the investigation was saved with make it private for good.
func UpdateAssistantInvestigation(
	tx *reform.TX, user AssistantUser, id string, params *UpdateAssistantInvestigationParams,
) (*AssistantInvestigation, error) {
	investigation := &AssistantInvestigation{}
	err := tx.SelectOneTo(investigation, "WHERE id = $1 AND user_id = $2 FOR UPDATE", id, user.ID)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, fmt.Errorf("assistant investigation %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select assistant investigation %s: %w", id, err)
	}

	for field, value := range map[*AssistantText]*AssistantText{
		&investigation.Title:     params.Title,
		&investigation.Summary:   params.Summary,
		&investigation.RootCause: params.RootCause,
		&investigation.Fix:       params.Fix,
	} {
		if value == nil || *value == *field {
			continue
		}
		*field = *value
		if !user.hasAccess(investigation.AuthorFilters, investigation.AuthorRole) {
			investigation.Shared, investigation.Shareable = false, false
		}
	}
	if params.Status != nil {
		investigation.Status = *params.Status
	}
	if params.Shared != nil {
		if *params.Shared {
			err = investigation.checkShareable()
			if err != nil {
				return nil, err
			}
		}
		investigation.Shared = *params.Shared
	}
	investigation.UpdatedAt = Now()
	err = tx.UpdateColumns(investigation, "title", "status", "summary", "root_cause", "fix", "shared", "shareable", "updated_at")
	if err != nil {
		return nil, fmt.Errorf("failed to update assistant investigation %s: %w", id, err)
	}
	return investigation, nil
}

// CanBeDeletedBy reports whether a user who can read the investigation can delete it.
func (i *AssistantInvestigation) CanBeDeletedBy(user AssistantUser) bool {
	return i.UserID == user.ID || user.Role >= AssistantRoleAdmin
}

// DeleteAssistantInvestigation deletes an investigation, or returns ErrNotFound if it does not exist or the user can't delete it.
func DeleteAssistantInvestigation(tx *reform.TX, user AssistantUser, id string) error {
	investigation, err := findAssistantInvestigation(tx.Querier, user, id, " FOR UPDATE")
	if err != nil {
		return err
	}
	if !investigation.CanBeDeletedBy(user) {
		return fmt.Errorf("assistant investigation %s of another user: %w", id, ErrNotFound)
	}
	err = tx.Delete(investigation)
	if err != nil {
		return fmt.Errorf("failed to delete assistant investigation %s: %w", id, err)
	}
	return nil
}
