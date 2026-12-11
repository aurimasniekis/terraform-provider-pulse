package client

import (
	"context"
	"net/http"
)

// StateAction is a webhook or alert action of a state (Pulse 0.2.0 and later), without its runtime counters.
type StateAction struct {
	ID              string `json:"id"`
	StateID         string `json:"state_id"`
	Name            string `json:"name"`
	Enabled         bool   `json:"enabled"`
	Trigger         string `json:"trigger"`
	HeldSeconds     int64  `json:"held_seconds"`
	Condition       string `json:"condition"`
	Target          string `json:"target"`
	HookID          string `json:"hook_id"`
	Severity        string `json:"severity"`
	IncludeValue    bool   `json:"include_value"`
	CooldownSeconds int64  `json:"cooldown_seconds"`
	HookMissing     bool   `json:"hook_missing"`
}

// StateActionInput creates or replaces an action. Every field is sent, so an update replaces the whole action.
type StateActionInput struct {
	Name            string `json:"name"`
	Enabled         bool   `json:"enabled"`
	Trigger         string `json:"trigger"`
	HeldSeconds     int64  `json:"held_seconds,omitempty"`
	Condition       string `json:"condition,omitempty"`
	Target          string `json:"target"`
	HookID          string `json:"hook_id,omitempty"`
	Severity        string `json:"severity,omitempty"`
	IncludeValue    bool   `json:"include_value"`
	CooldownSeconds int64  `json:"cooldown_seconds"`
}

type stateActionList struct {
	Actions []StateAction `json:"actions"`
}

func stateActionPath(stateID, actionID string) string {
	return "/states/" + esc(stateID) + "/actions/" + esc(actionID)
}

// ListStateActions returns a state's actions.
func (c *Client) ListStateActions(ctx context.Context, stateID string) ([]StateAction, error) {
	out, err := get[stateActionList](ctx, c, "/states/"+esc(stateID)+"/actions", nil)
	if err != nil {
		return nil, err
	}
	return out.Actions, nil
}

// GetStateAction returns one action of a state (from the list; there is no single-action read). A missing state or
// action is a not-found error.
func (c *Client) GetStateAction(ctx context.Context, stateID, actionID string) (*StateAction, error) {
	as, err := c.ListStateActions(ctx, stateID)
	if err != nil {
		return nil, err
	}
	for i := range as {
		if as[i].ID == actionID {
			return &as[i], nil
		}
	}
	return nil, notFound("/states/"+stateID+"/actions", "state action "+actionID)
}

// CreateStateAction adds an action to a state.
func (c *Client) CreateStateAction(ctx context.Context, stateID string, in StateActionInput) (*StateAction, error) {
	return post[StateAction](ctx, c, "/states/"+esc(stateID)+"/actions", in)
}

// UpdateStateAction replaces an action.
func (c *Client) UpdateStateAction(ctx context.Context, stateID, actionID string, in StateActionInput) (*StateAction, error) {
	return put[StateAction](ctx, c, stateActionPath(stateID, actionID), in)
}

// DeleteStateAction deletes an action and its queued deliveries.
func (c *Client) DeleteStateAction(ctx context.Context, stateID, actionID string) error {
	return c.exec(ctx, &request{method: http.MethodDelete, path: stateActionPath(stateID, actionID)})
}
