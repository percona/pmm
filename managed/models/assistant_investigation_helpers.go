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
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/lib/pq"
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
	// ErrAssistantChatGone means that the investigation can't take in newer answers, since it has no saved chat.
	ErrAssistantChatGone = errors.New("investigation has no saved chat")
)

// maxSimilarAssistantInvestigations is how many investigations FindSimilarAssistantInvestigations returns.
const maxSimilarAssistantInvestigations = 3

// assistantQueryID matches the ID of a query in Query Analytics.
var assistantQueryID = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)

// assistantReadable selects the investigations that a user ($1, with the filters $2 and the role $3) can read: the user's own ones,
// and the shared ones whose evidence the user could have loaded too.
const assistantReadable = "(user_id = $1 OR (shared AND " + assistantCovered + "))"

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
	// ConversationID selects only the user's own investigations, since only their author knows the chat.
	ConversationID string
	// AlertRuleUIDs selects the investigations about an alert of at least one of these rules.
	AlertRuleUIDs []string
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
		add("strpos(lower(concat_ws(E'\\n', title, summary, root_cause, fix, confidence_reason, ticket_id, array_to_string(service_names, E'\\n'),"+
			" (SELECT string_agg(event->>'text', E'\\n') FROM jsonb_array_elements(timeline) event))), lower(?)) > 0", p.Search)
	}
	if p.ConversationID != "" {
		add("user_id = $1 AND conversation_id = ?", p.ConversationID)
	}
	if len(p.AlertRuleUIDs) > 0 {
		add("alert_rule_uids && ?", pq.StringArray(p.AlertRuleUIDs))
	}
	return where, args
}

// FindAssistantInvestigations returns the investigations that a user can read, the last changed first and without their
// evidence. When pageSize is greater than zero, the results are paginated.
func FindAssistantInvestigations(
	q *reform.Querier, user AssistantUser, params FindAssistantInvestigationsParams, pageIndex, pageSize int,
) ([]*AssistantInvestigation, error) {
	where, args := params.conditions(user)
	query := "SELECT " + assistantListColumns(AssistantInvestigationTable, "evidence") + " FROM assistant_investigations " + where +
		" ORDER BY updated_at DESC, id"
	if pageSize > 0 {
		args = append(args, pageSize, pageIndex*pageSize)
		query += fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)-1, len(args))
	}

	return queryAssistantInvestigations(q, query, args)
}

func queryAssistantInvestigations(q *reform.Querier, query string, args []any) ([]*AssistantInvestigation, error) {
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

// FindSimilarAssistantInvestigations returns those that a user can read and that share a service with the one with the ID, and also a
// query in the evidence or enough words of the title and the root cause, the most similar first.
func FindSimilarAssistantInvestigations(q *reform.Querier, user AssistantUser, id string) ([]*AssistantInvestigation, error) {
	// words has the word stems of both texts, without stop words and the names of the services. Enough is a third of the shorter
	// text and one more.
	query := `
		WITH this AS (
			SELECT service_names AS this_services, query_ids AS this_queries, title || E'\n' || root_cause AS this_text
			FROM assistant_investigations WHERE ` + assistantReadable + ` AND id = $4
		)
		SELECT ` + assistantListColumns(AssistantInvestigationTable, "evidence") + `
		FROM assistant_investigations CROSS JOIN this CROSS JOIN LATERAL (
			SELECT count(*) FILTER (WHERE in_this AND in_other) AS common,
				least(count(*) FILTER (WHERE in_this), count(*) FILTER (WHERE in_other)) AS fewer
			FROM (
				SELECT word, bool_or(is_this) AS in_this, bool_or(NOT is_this) AS in_other
				FROM (
					SELECT unnest(tsvector_to_array(to_tsvector('english', this_text))) AS word, TRUE AS is_this
					UNION ALL SELECT unnest(tsvector_to_array(to_tsvector('english', title || E'\n' || root_cause))), FALSE
				) texts
				WHERE word ~ '[[:alpha:]]{3}'
					AND word <> ALL((SELECT tsvector_to_array(to_tsvector('english', array_to_string(this_services || service_names, ' '))))::text[])
				GROUP BY word
			) words
		) counts
		WHERE ` + assistantReadable + ` AND id <> $4 AND service_names && this_services
			AND (query_ids && this_queries OR common * 3 >= fewer + 3)
		ORDER BY query_ids && this_queries DESC, common DESC, created_at DESC, id
		LIMIT $5`
	return queryAssistantInvestigations(q, query, []any{user.ID, user.Filters, user.Role, id, maxSimilarAssistantInvestigations})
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

// setAccess sets who can read the investigation from what its author can read now, and could read during its chat, which it removes if
// the author doesn't have it.
func (i *AssistantInvestigation) setAccess(tx *reform.TX, author AssistantUser) error {
	i.AuthorFilters, i.AuthorRole, i.Shareable = author.Filters, author.Role, false
	if i.ConversationID == nil {
		return nil
	}
	conversation, err := findAssistantConversation(tx.Querier, author.ID, *i.ConversationID, " FOR SHARE")
	if errors.Is(err, ErrNotFound) {
		i.ConversationID = nil
		return nil
	}
	if err != nil {
		return err
	}
	i.Shareable = author.hasAccessOf(conversation)
	return nil
}

// assistantQueryIDs returns the IDs of the queries that a block or a step of the evidence is about, not those in a list of queries.
func assistantQueryIDs(evidence AssistantText) []string {
	var items []json.RawMessage
	err := json.Unmarshal([]byte(evidence), &items)
	if err != nil {
		return []string{}
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		var i struct {
			Snapshot struct {
				QueryID string `json:"queryid"`
			} `json:"snapshot"`
			// The input of a step is a text with a JSON object.
			Input string `json:"input"`
		}
		err = json.Unmarshal(item, &i)
		if err != nil {
			continue
		}
		id := i.Snapshot.QueryID
		if i.Input != "" {
			var input struct {
				QueryID  string `json:"queryid"`
				QueryRef struct {
					QueryID string `json:"queryid"`
				} `json:"query_ref"`
			}
			err = json.Unmarshal([]byte(i.Input), &input)
			if err != nil {
				continue
			}
			id = cmp.Or(input.QueryID, input.QueryRef.QueryID)
		}
		if assistantQueryID.MatchString(id) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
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

	investigation.UserID, investigation.QueryIDs = user.ID, assistantQueryIDs(investigation.Evidence)
	err = investigation.setAccess(tx, user)
	if err != nil {
		return err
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

// UpdateAssistantInvestigationParams are the changes of an investigation. Fields that are nil stay unchanged.
type UpdateAssistantInvestigationParams struct {
	Title            *AssistantText
	Status           *AssistantInvestigationStatus
	Summary          *AssistantText
	RootCause        *AssistantText
	Fix              *AssistantText
	Timeline         *AssistantTimeline
	Confidence       *AssistantConfidence
	ConfidenceReason *AssistantText
	// TicketID removes the ticket with its address when it is empty.
	TicketID *AssistantText
	// TicketURL needs a TicketID, here or in the investigation.
	TicketURL *AssistantText
	Shared    *bool
	// Evidence changes only with FromConversation, because who may read it depends on the chat.
	Evidence *AssistantText
	// FromConversation is true if the texts or the evidence take in newer answers of the investigation's chat.
	FromConversation bool
}

// lockChatOfAssistantInvestigation has to come before the lock of the investigation, as in the deletion of a chat.
func lockChatOfAssistantInvestigation(tx *reform.TX, user AssistantUser, id string) error {
	_, err := tx.Exec(`
		SELECT 1 FROM assistant_conversations
		WHERE id = (SELECT conversation_id FROM assistant_investigations WHERE id = $1 AND user_id = $2) FOR SHARE`, id, user.ID)
	if err != nil {
		return fmt.Errorf("failed to lock the chat of assistant investigation %s: %w", id, err)
	}
	return nil
}

// setTexts takes the texts and the timeline of the changes, and reports whether one of them is new.
func (i *AssistantInvestigation) setTexts(params *UpdateAssistantInvestigationParams) bool {
	isNew := false
	for field, value := range map[*AssistantText]*AssistantText{
		&i.Title:            params.Title,
		&i.Summary:          params.Summary,
		&i.RootCause:        params.RootCause,
		&i.Fix:              params.Fix,
		&i.ConfidenceReason: params.ConfidenceReason,
	} {
		if value != nil && *value != *field {
			*field = *value
			isNew = true
		}
	}
	if params.Timeline != nil && !slices.EqualFunc(*params.Timeline, i.Timeline, AssistantEvent.equal) {
		i.Timeline = *params.Timeline
		isNew = true
	}
	return isNew
}

// setTicket takes the ticket of the changes, in one line.
func (i *AssistantInvestigation) setTicket(params *UpdateAssistantInvestigationParams) error {
	if params.TicketID != nil {
		i.TicketID = AssistantText(strings.Join(strings.Fields(string(*params.TicketID)), " "))
		if i.TicketID == "" {
			i.TicketURL = ""
		}
	}
	if params.TicketURL == nil {
		return nil
	}
	ticketURL := strings.TrimSpace(string(*params.TicketURL))
	if ticketURL != "" {
		if i.TicketID == "" {
			return NewInvalidArgumentError("the address of a ticket needs the ticket's name")
		}
		u := parseAssistantURL(ticketURL)
		if u == nil {
			return NewInvalidArgumentError("the address of the ticket must be an http or https URL")
		}
		if u.User != nil {
			return NewInvalidArgumentError("the address of the ticket can't have a user name or a password")
		}
	}
	i.TicketURL = AssistantText(ticketURL)
	return nil
}

// UpdateAssistantInvestigation changes a user's investigation, and makes it private for good if what is new in it was got with
// another access than the rest.
func UpdateAssistantInvestigation(
	tx *reform.TX, user AssistantUser, id string, params *UpdateAssistantInvestigationParams,
) (*AssistantInvestigation, error) {
	if params.FromConversation {
		err := lockChatOfAssistantInvestigation(tx, user, id)
		if err != nil {
			return nil, err
		}
	}
	investigation := &AssistantInvestigation{}
	err := tx.SelectOneTo(investigation, "WHERE id = $1 AND user_id = $2 FOR UPDATE", id, user.ID)
	if errors.Is(err, reform.ErrNoRows) {
		return nil, fmt.Errorf("assistant investigation %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to select assistant investigation %s: %w", id, err)
	}

	columns := []string{
		"title", "status", "summary", "root_cause", "fix", "timeline", "confidence", "confidence_reason",
		"ticket_id", "ticket_url", "shared", "shareable", "updated_at",
	}
	if params.FromConversation {
		wasShareable := investigation.Shareable
		err = investigation.setAccess(tx, user)
		if err != nil {
			return nil, err
		}
		if investigation.ConversationID == nil {
			return nil, ErrAssistantChatGone
		}
		investigation.Shareable = investigation.Shareable && wasShareable
		investigation.Shared = investigation.Shared && investigation.Shareable
		columns = append(columns, "author_filters", "author_role")
		if params.Evidence != nil {
			investigation.Evidence, investigation.QueryIDs = *params.Evidence, assistantQueryIDs(*params.Evidence)
			columns = append(columns, "evidence", "query_ids")
		}
	}

	err = investigation.setTicket(params)
	if err != nil {
		return nil, err
	}
	hasNewTexts := investigation.setTexts(params)
	if hasNewTexts && !user.hasAccess(investigation.AuthorFilters, investigation.AuthorRole) {
		investigation.Shared, investigation.Shareable = false, false
	}
	if params.Confidence != nil {
		investigation.Confidence = *params.Confidence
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
	err = tx.UpdateColumns(investigation, columns...)
	if err != nil {
		return nil, fmt.Errorf("failed to update assistant investigation %s: %w", id, err)
	}
	return investigation, nil
}

// IsBeyondAccessOf reports whether the texts of the investigation can hold data that the user, who can open it, can't read now.
func (i *AssistantInvestigation) IsBeyondAccessOf(user AssistantUser) bool {
	return !i.Shareable || !user.covers(&i.AuthorFilters, &i.AuthorRole)
}

// CanBeDeletedBy reports whether a user who can read the investigation can delete it.
func (i *AssistantInvestigation) CanBeDeletedBy(user AssistantUser) bool {
	return i.UserID == user.ID || user.isAdmin()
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
