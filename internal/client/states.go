package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// StateWindow is one sliding aggregate of a state.
type StateWindow struct {
	Name            string `json:"name"`
	DurationSeconds int64  `json:"duration_seconds"`
	Where           string `json:"where"`
	Value           string `json:"value"`
	Key             string `json:"key"`
}

// StateWindowInfo is the live aggregate of one window.
type StateWindowInfo struct {
	Name            string    `json:"name"`
	DurationSeconds int64     `json:"duration_seconds"`
	Count           int64     `json:"count"`
	Sum             float64   `json:"sum"`
	Min             *float64  `json:"min"`
	Max             *float64  `json:"max"`
	Avg             *float64  `json:"avg"`
	Distinct        int64     `json:"distinct"`
	Partial         bool      `json:"partial"`
	Live            bool      `json:"live"`
	Overflow        int64     `json:"overflow"`
	CompleteFrom    time.Time `json:"complete_from"`
}

// StateCurrent is a state's committed value and its bookkeeping.
type StateCurrent struct {
	Active        bool            `json:"active"`
	Value         json.RawMessage `json:"value"`
	Since         time.Time       `json:"since"`
	ChangedAt     time.Time       `json:"changed_at"`
	ExpiresAt     time.Time       `json:"expires_at"`
	SourceSubject string          `json:"source_subject"`
	Matched       int64           `json:"matched"`
	Errors        int64           `json:"errors"`
	LastError     string          `json:"last_error"`
	Revision      int64           `json:"revision"`
}

// State is a state definition with its current value.
type State struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Description     string            `json:"description"`
	Filters         []string          `json:"filters"`
	Set             string            `json:"set"`
	Clear           string            `json:"clear"`
	Value           string            `json:"value"`
	Initial         json.RawMessage   `json:"initial"`
	TTLSeconds      int64             `json:"ttl_seconds"`
	Visibility      string            `json:"visibility"`
	PublicTimes     bool              `json:"public_times"`
	Windows         []StateWindow     `json:"windows"`
	Backfill        string            `json:"backfill"`
	BackfillSeconds int64             `json:"backfill_seconds"`
	ChangeEvents    bool              `json:"change_events"`
	Enabled         bool              `json:"enabled"`
	Version         int64             `json:"version"`
	Backfilling     bool              `json:"backfilling"`
	Current         StateCurrent      `json:"current"`
	WindowStatus    []StateWindowInfo `json:"window_status"`
}

// StateInput is the writable part of a state (create and update). Every field is sent, so an update replaces the
// whole definition.
type StateInput struct {
	Name            string          `json:"name"`
	Description     string          `json:"description"`
	Filters         []string        `json:"filters"`
	Set             string          `json:"set"`
	Clear           string          `json:"clear"`
	Value           string          `json:"value"`
	Initial         json.RawMessage `json:"initial"`
	TTLSeconds      int64           `json:"ttl_seconds"`
	Visibility      string          `json:"visibility"`
	PublicTimes     bool            `json:"public_times"`
	Windows         []StateWindow   `json:"windows"`
	Backfill        string          `json:"backfill"`
	BackfillSeconds int64           `json:"backfill_seconds"`
	ChangeEvents    bool            `json:"change_events"`
	Enabled         bool            `json:"enabled"`
}

type stateUpdate struct {
	StateInput
	Version int64 `json:"version"`
}

// StatesPage is one page of states, ordered by name.
type StatesPage struct {
	States []State `json:"states"`
	Next   string  `json:"next"`
}

// ListStates returns one page of states (cursor "" for the first page).
func (c *Client) ListStates(ctx context.Context, cursor string, limit int) (*StatesPage, error) {
	q := url.Values{}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	return get[StatesPage](ctx, c, "/states", q)
}

// GetState returns one state by ID.
func (c *Client) GetState(ctx context.Context, id string) (*State, error) {
	return get[State](ctx, c, "/states/"+esc(id), nil)
}

// FindState returns the state with the given name.
func (c *Client) FindState(ctx context.Context, name string) (*State, error) {
	cursor := ""
	for {
		page, err := c.ListStates(ctx, cursor, 500)
		if err != nil {
			return nil, err
		}
		for i := range page.States {
			if page.States[i].Name == name {
				return &page.States[i], nil
			}
		}
		if page.Next == "" {
			return nil, notFound("/states", "state "+name)
		}
		cursor = page.Next
	}
}

// CreateState creates a state.
func (c *Client) CreateState(ctx context.Context, in StateInput) (*State, error) {
	return post[State](ctx, c, "/states", in)
}

// UpdateState replaces a state's definition (version is the current version).
func (c *Client) UpdateState(ctx context.Context, id string, version int64, in StateInput) (*State, error) {
	return put[State](ctx, c, "/states/"+esc(id), stateUpdate{StateInput: in, Version: version})
}

// DeleteState deletes a state and its value; confirm is the state's name.
func (c *Client) DeleteState(ctx context.Context, id, name string) error {
	return c.exec(ctx, &request{method: http.MethodDelete, path: "/states/" + esc(id), query: url.Values{"confirm": {name}}})
}
