package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The rules below mirror Pulse's grant rules at the pinned version (go-pulse internal/natsauth: Grant.Validate,
// ValidateStatePattern, CheckReserved and Subset; internal/tokens: CheckNeverExpiresScope). They run at plan time so a
// plan fails for a grant the server would refuse. They must never be stricter than the server: a grant the server
// accepts must pass here, so each rule only refuses what the server refuses.

const (
	// reservedStateEvents holds the change events pulsed stores for states. Clients and tokens may not publish, request
	// or reply there (the server also denies publishing there for every client, whatever its grants).
	reservedStateEvents = "evt.pulse.state.>"
	// reservedAlertEvents and reservedStateNotify are subscribe-only for clients and tokens.
	reservedAlertEvents = "_sys.alert.>"
	reservedStateNotify = "_sys.state.>"

	maxStateNameBytes     = 128
	maxStateNameTokens    = 4
	neverExpiresMinTokens = 4
)

var stateTokenRE = regexp.MustCompile(`^[a-z0-9_-]+$`)

// grantRule is the part of a grant the rules look at.
type grantRule struct {
	Action, Subject, Stream, Name string
}

// checkGrantRule applies the create-time rules of one grant. http is true for an HTTP token (client grants refuse the
// state action).
func checkGrantRule(g grantRule, http bool) error {
	if g.Action == "state" {
		if !http {
			return errors.New("state grants are for HTTP tokens only")
		}
		if g.Stream != "" || g.Name != "" {
			return errors.New("state grants take no stream or name")
		}
		return validateStatePattern(g.Subject)
	}
	if strings.HasPrefix(g.Subject, "_sys.") && !grantableSys(g.Subject) {
		return errors.New("only _sys.alert.> and _sys.state.> can be granted under _sys")
	}
	switch g.Action {
	case "publish", "request", "reply":
		switch {
		case subsetOf(g.Subject, reservedStateEvents):
			return fmt.Errorf("%s grants under %s are not allowed: the subjects are reserved for pulsed's state change events", g.Action, reservedStateEvents)
		case g.Subject == "_sys.alert" || subsetOf(g.Subject, reservedAlertEvents):
			return fmt.Errorf("%s grants under %s are not allowed: alert subjects are subscribe-only", g.Action, reservedAlertEvents)
		case g.Subject == "_sys.state" || subsetOf(g.Subject, reservedStateNotify):
			return fmt.Errorf("%s grants under %s are not allowed: state change notifications are subscribe-only", g.Action, reservedStateNotify)
		}
	}
	return nil
}

// validateStatePattern mirrors natsauth.ValidateStatePattern: a state name (1 to 4 dot-separated tokens of [a-z0-9_-])
// in which any token may be '*' and the last may be '>'.
func validateStatePattern(s string) error {
	if s == "" {
		return errors.New("state name or pattern is required")
	}
	if len(s) > maxStateNameBytes {
		return fmt.Errorf("state name or pattern is longer than %d bytes", maxStateNameBytes)
	}
	toks := strings.Split(s, ".")
	if len(toks) > maxStateNameTokens {
		return fmt.Errorf("state name or pattern has more than %d tokens", maxStateNameTokens)
	}
	for i, t := range toks {
		switch {
		case t == ">":
			if i != len(toks)-1 {
				return errors.New("'>' must be the last token")
			}
		case t == "*":
		case !stateTokenRE.MatchString(t):
			return fmt.Errorf("invalid state name token %q: use [a-z0-9_-], '*' or a final '>'", t)
		}
	}
	return nil
}

// grantableSys reports whether a _sys subject lies in a grantable namespace (natsauth.grantableSys).
func grantableSys(s string) bool {
	for _, p := range []string{"_sys.alert", "_sys.state"} {
		if s == p || strings.HasPrefix(s, p+".") {
			return true
		}
	}
	return false
}

// subsetOf reports whether every subject matched by filter is also matched by pattern (natsauth.Subset).
func subsetOf(filter, pattern string) bool {
	ft, pt := strings.Split(filter, "."), strings.Split(pattern, ".")
	for i, p := range pt {
		if p == ">" {
			return len(ft) > i
		}
		if i >= len(ft) {
			return false
		}
		f := ft[i]
		switch {
		case f == ">":
			return false
		case p == "*":
		case f == "*" || f != p:
			return false
		}
	}
	return len(ft) == len(pt)
}

// checkNeverExpiresGrants applies the scope a never-expiring HTTP token's grants must fit (tokens.CheckNeverExpiresScope):
// at least one grant; publish grants on literal evt.<domain>.<entity> subjects with at least 4 tokens and no '>'; state
// grants whose first token is literal, that have no '>' and do not start with pulse.
func checkNeverExpiresGrants(grants []grantRule) error {
	if len(grants) == 0 {
		return errors.New("a never-expiring token needs at least one publish or state grant")
	}
	for _, g := range grants {
		if g.Action == "state" {
			if err := checkNeverExpiresState(g.Subject); err != nil {
				return err
			}
			continue
		}
		if g.Action != "publish" {
			return fmt.Errorf("a never-expiring token may only have publish and state grants, not %s", g.Action)
		}
		toks := strings.Split(g.Subject, ".")
		switch {
		case slices.Contains(toks, ">"):
			return fmt.Errorf("a never-expiring token's subject %q may not contain '>'", g.Subject)
		case len(toks) < neverExpiresMinTokens:
			return fmt.Errorf("a never-expiring token's subject %q needs at least %d tokens (evt.<domain>.<entity>.<action>)", g.Subject, neverExpiresMinTokens)
		case toks[0] != "evt" || toks[1] == "*" || toks[2] == "*":
			return fmt.Errorf("a never-expiring token's subject %q must start with literal evt.<domain>.<entity>; '*' is allowed only from the 4th token", g.Subject)
		}
	}
	return nil
}

func checkNeverExpiresState(pattern string) error {
	toks := strings.Split(pattern, ".")
	switch {
	case slices.Contains(toks, ">"):
		return fmt.Errorf("a never-expiring token's state grant %q may not contain '>'", pattern)
	case toks[0] == "*":
		return fmt.Errorf("a never-expiring token's state grant %q must start with a literal token", pattern)
	case toks[0] == "pulse":
		return fmt.Errorf("a never-expiring token's state grant %q may not start with pulse (reserved for built-in states)", pattern)
	}
	return nil
}

// grantRulesFromSet converts a grants set to rules. known is false when any element still has an unknown value (the
// plan cannot judge the set yet).
func grantRulesFromSet(ctx context.Context, set types.Set, diags *diag.Diagnostics) (rules []grantRule, known bool) {
	if set.IsUnknown() {
		return nil, false
	}
	if set.IsNull() {
		return nil, true
	}
	var ms []grantModel
	diags.Append(set.ElementsAs(ctx, &ms, false)...)
	known = true
	for _, m := range ms {
		if m.Action.IsUnknown() || m.Subject.IsUnknown() || m.Stream.IsUnknown() || m.Name.IsUnknown() {
			known = false
			continue
		}
		rules = append(rules, grantRule{Action: m.Action.ValueString(), Subject: m.Subject.ValueString(),
			Stream: m.Stream.ValueString(), Name: m.Name.ValueString()})
	}
	return rules, known
}

// grantRulesValidator checks every grant of a client (http false) or an HTTP token (http true) with checkGrantRule.
type grantRulesValidator struct{ http bool }

func (v grantRulesValidator) Description(context.Context) string {
	return "grants on state and _sys subjects must follow Pulse's grant rules"
}

func (v grantRulesValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v grantRulesValidator) ValidateSet(ctx context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	rules, _ := grantRulesFromSet(ctx, req.ConfigValue, &resp.Diagnostics)
	for _, g := range rules {
		if err := checkGrantRule(g, v.http); err != nil {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid grant",
				fmt.Sprintf("%s grant on subject %q: %s", g.Action, g.Subject, err))
		}
	}
}

var _ validator.Set = grantRulesValidator{}
