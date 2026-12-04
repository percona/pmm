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

package home

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"gopkg.in/reform.v1"

	"github.com/percona/pmm/managed/models"
	"github.com/percona/pmm/managed/services/home/view"
)

const (
	homeURL          = "/pmm-ui/home"
	sharedURLPrefix  = "/pmm-ui/home/shared/"
	maxViewBody      = 1 << 20
	maxShareWindow   = 24 * time.Hour
	shareClockSkew   = time.Minute
	defaultCheckSpan = time.Hour

	msgNotFound    = "not found"
	msgTooManyPins = "You have 30 pinned answers; unpin one first."
	msgShareWindow = "from and to must be a window of at most 24 hours ending no later than now"
	msgInvalidJSON = "invalid JSON body: "
)

type viewRequest struct {
	Spec      view.View `json:"spec"`
	CheckData bool      `json:"check_data"`
}

type shareRequest struct {
	Spec view.View `json:"spec"`
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

type viewItem struct {
	ID        string          `json:"id"`
	Spec      json.RawMessage `json:"spec"`
	UpdatedAt time.Time       `json:"updated_at"`
}

type listViewsResponse struct {
	Views   []viewItem `json:"views"`
	Version string     `json:"version"`
}

type shareResponse struct {
	Spec      json.RawMessage `json:"spec"`
	From      *time.Time      `json:"from"`
	To        *time.Time      `json:"to"`
	UserLogin string          `json:"user_login"`
	CreatedAt time.Time       `json:"created_at"`
	IsOwner   bool            `json:"is_owner"`
}

func writeMessage(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// decodeBody decodes a JSON request body and answers 400 when it is malformed.
func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxViewBody)).Decode(v)
	if err != nil {
		writeMessage(w, http.StatusBadRequest, msgInvalidJSON+err.Error())
		return false
	}
	return true
}

// prepareSpec validates a view, stamps its written_at when it has none and returns its stored JSON.
func (s *Service) prepareSpec(v *view.View) (models.HomeViewSpec, error) {
	err := v.Validate()
	if err != nil {
		return nil, err
	}
	if v.WrittenAt == nil {
		now := s.now()
		v.WrittenAt = &now
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("failed to encode the view: %w", err)
	}
	return models.HomeViewSpec(b), nil
}

// writeStoreError answers a failed store call: 404 and 409 for the known errors, else the generic failure.
func (s *Service) writeStoreError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, models.ErrNotFound):
		writeMessage(w, http.StatusNotFound, msgNotFound)
	case errors.Is(err, models.ErrTooManyHomePins):
		writeMessage(w, http.StatusConflict, msgTooManyPins)
	default:
		s.writeError(w, r, err)
	}
}

func (s *Service) handleListViews(w http.ResponseWriter, r *http.Request) {
	u, err := s.grafana.CallerUser(r.Context(), r.Header)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	pins, err := models.FindHomePins(s.db.Querier, u.ID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	var newest int64
	items := make([]viewItem, len(pins))
	for i, p := range pins {
		items[i] = viewItem{ID: p.ID, Spec: json.RawMessage(p.Spec), UpdatedAt: p.UpdatedAt}
		newest = max(newest, p.UpdatedAt.UnixNano())
	}
	writeJSON(w, http.StatusOK, listViewsResponse{Views: items, Version: fmt.Sprintf("%d-%d", len(pins), newest)})
}

func (s *Service) handlePinView(w http.ResponseWriter, r *http.Request) {
	var req viewRequest
	if !decodeBody(w, r, &req) {
		return
	}
	spec, err := s.prepareSpec(&req.Spec)
	if err != nil {
		writeMessage(w, http.StatusBadRequest, err.Error())
		return
	}

	if req.CheckData {
		span := defaultCheckSpan
		if req.Spec.Range != "" {
			span, err = view.ParseRange(req.Spec.Range)
			if err != nil {
				writeMessage(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		now := s.now()
		err = s.checkView(r.Context(), r.Header, &req.Spec, window{From: now.Add(-span), To: now})
		if err != nil {
			ce, ok := errors.AsType[*checkError](err)
			if ok {
				writeMessage(w, http.StatusUnprocessableEntity, ce.Error())
				return
			}
			s.writeError(w, r, err)
			return
		}
	}

	u, err := s.grafana.CallerUser(r.Context(), r.Header)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	created, err := s.createView(r, models.CreateHomeViewParams{
		UserID: u.ID, UserLogin: u.Login, Kind: models.HomeViewPin, Title: req.Spec.Title, Spec: spec,
	})
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": created.ID, "home_url": homeURL})
}

// createView stores a view in a transaction.
func (s *Service) createView(r *http.Request, p models.CreateHomeViewParams) (*models.HomeView, error) {
	var created *models.HomeView
	err := s.db.InTransactionContext(r.Context(), nil, func(tx *reform.TX) error {
		var err error
		created, err = models.CreateHomeView(tx.Querier, p)
		return err
	})
	return created, err
}

func (s *Service) handleUpdatePin(w http.ResponseWriter, r *http.Request) {
	var req viewRequest
	if !decodeBody(w, r, &req) {
		return
	}
	spec, err := s.prepareSpec(&req.Spec)
	if err != nil {
		writeMessage(w, http.StatusBadRequest, err.Error())
		return
	}

	u, err := s.grafana.CallerUser(r.Context(), r.Header)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	_, err = models.UpdateHomePin(s.db.Querier, r.PathValue("id"), u.ID, req.Spec.Title, spec)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleDeleteView(w http.ResponseWriter, r *http.Request) {
	u, err := s.grafana.CallerUser(r.Context(), r.Header)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	err = models.DeleteHomeView(s.db.Querier, r.PathValue("id"), u.ID)
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleCreateShare(w http.ResponseWriter, r *http.Request) {
	var req shareRequest
	if !decodeBody(w, r, &req) {
		return
	}
	spec, err := s.prepareSpec(&req.Spec)
	if err != nil {
		writeMessage(w, http.StatusBadRequest, err.Error())
		return
	}
	from, to := req.From.UTC(), req.To.UTC()
	if !from.Before(to) || to.Sub(from) > maxShareWindow || to.After(s.now().Add(shareClockSkew)) {
		writeMessage(w, http.StatusBadRequest, msgShareWindow)
		return
	}

	u, err := s.grafana.CallerUser(r.Context(), r.Header)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	created, err := s.createView(r, models.CreateHomeViewParams{
		UserID: u.ID, UserLogin: u.Login, Kind: models.HomeViewShare, Title: req.Spec.Title, Spec: spec,
		RangeFrom: &from, RangeTo: &to,
	})
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": created.ID, "url": sharedURLPrefix + created.ID})
}

func (s *Service) handleGetShare(w http.ResponseWriter, r *http.Request) {
	u, err := s.grafana.CallerUser(r.Context(), r.Header)
	if err != nil {
		s.writeError(w, r, err)
		return
	}

	v, err := models.FindHomeView(s.db.Querier, r.PathValue("id"))
	if err == nil && v.Kind != models.HomeViewShare {
		err = models.ErrNotFound
	}
	if err != nil {
		s.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, shareResponse{
		Spec: json.RawMessage(v.Spec), From: v.RangeFrom, To: v.RangeTo,
		UserLogin: v.UserLogin, CreatedAt: v.CreatedAt, IsOwner: v.UserID == u.ID,
	})
}
