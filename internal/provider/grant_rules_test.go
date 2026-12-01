package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestValidateStatePattern(t *testing.T) {
	for _, s := range []string{"car.driving", "car.*", "car.>", ">", "*", "a-b_c.d", "a.b.c.d", "x", "pulse.x", "*.x.*.y"} {
		if err := validateStatePattern(s); err != nil {
			t.Errorf("validateStatePattern(%q) = %v, want nil", s, err)
		}
	}
	long := strings.Repeat("a", 129)
	for _, s := range []string{"", "Car.driving", "car..driving", "a.b.c.d.e", "car.>.x", "car driving", "car.drive$", long} {
		if err := validateStatePattern(s); err == nil {
			t.Errorf("validateStatePattern(%q) = nil, want an error", s)
		}
	}
}

func TestCheckGrantRule(t *testing.T) {
	cases := []struct {
		name string
		g    grantRule
		http bool
		ok   bool
	}{
		{"state name on a token", grantRule{Action: "state", Subject: "car.driving"}, true, true},
		{"state wildcard on a token", grantRule{Action: "state", Subject: "car.*"}, true, true},
		{"state pulse prefix on an expiring token", grantRule{Action: "state", Subject: "pulse.*"}, true, true},
		{"state on a client", grantRule{Action: "state", Subject: "car.driving"}, false, false},
		{"state with a stream", grantRule{Action: "state", Subject: "car.driving", Stream: "EVENTS"}, true, false},
		{"state with a name", grantRule{Action: "state", Subject: "car.driving", Name: "x"}, true, false},
		{"state without subject", grantRule{Action: "state"}, true, false},
		{"state with a bad token", grantRule{Action: "state", Subject: "car.Driving"}, true, false},

		{"subscribe to state notifications", grantRule{Action: "subscribe", Subject: "_sys.state.>"}, false, true},
		{"subscribe to one state's notification", grantRule{Action: "subscribe", Subject: "_sys.state.car.driving"}, false, true},
		{"subscribe to bare _sys.state", grantRule{Action: "subscribe", Subject: "_sys.state"}, false, true},
		{"subscribe to alerts", grantRule{Action: "subscribe", Subject: "_sys.alert.>"}, false, true},
		{"durable on state notifications", grantRule{Action: "durable", Subject: "_sys.state.>", Name: "x"}, false, true},
		{"publish to state notifications", grantRule{Action: "publish", Subject: "_sys.state.>"}, false, false},
		{"publish to one state notification", grantRule{Action: "publish", Subject: "_sys.state.car.driving"}, false, false},
		{"request on state notifications", grantRule{Action: "request", Subject: "_sys.state.car.*"}, false, false},
		{"reply on state notifications", grantRule{Action: "reply", Subject: "_sys.state.>"}, false, false},
		{"publish to bare _sys.state", grantRule{Action: "publish", Subject: "_sys.state"}, false, false},
		{"publish to alerts", grantRule{Action: "publish", Subject: "_sys.alert.>"}, false, false},
		{"publish to bare _sys.alert", grantRule{Action: "publish", Subject: "_sys.alert"}, false, false},
		{"request to alerts", grantRule{Action: "request", Subject: "_sys.alert.disk.*"}, true, false},
		{"subscribe to another _sys subject", grantRule{Action: "subscribe", Subject: "_sys.other.>"}, false, false},
		{"publish to another _sys subject", grantRule{Action: "publish", Subject: "_sys.other.x"}, false, false},
		{"lookalike _sys.statex", grantRule{Action: "subscribe", Subject: "_sys.statex.>"}, false, false},

		{"publish under state change events", grantRule{Action: "publish", Subject: "evt.pulse.state.>"}, false, false},
		{"publish to one state change event", grantRule{Action: "publish", Subject: "evt.pulse.state.changed.car.driving"}, true, false},
		{"request under state change events", grantRule{Action: "request", Subject: "evt.pulse.state.changed.>"}, true, false},
		{"reply under state change events", grantRule{Action: "reply", Subject: "evt.pulse.state.*"}, false, false},
		{"subscribe to state change events", grantRule{Action: "subscribe", Subject: "evt.pulse.state.>"}, false, true},
		{"subscribe to one state change event", grantRule{Action: "subscribe", Subject: "evt.pulse.state.changed.car.driving"}, true, true},
		{"publish with evt.> (denied at runtime, granted by the server)", grantRule{Action: "publish", Subject: "evt.>"}, false, true},
		{"publish under evt.pulse (not the state events)", grantRule{Action: "publish", Subject: "evt.pulse.>"}, false, true},
		{"publish with a wildcard that is not inside state events", grantRule{Action: "publish", Subject: "evt.pulse.*.x"}, false, true},
		{"publish under evt.car", grantRule{Action: "publish", Subject: "evt.car.driving.started"}, true, true},
		{"empty publish subject is left to the server", grantRule{Action: "publish"}, false, true},
		{"blobs has no subject", grantRule{Action: "blobs"}, false, true},
	}
	for _, c := range cases {
		err := checkGrantRule(c.g, c.http)
		if (err == nil) != c.ok {
			t.Errorf("%s: checkGrantRule(%+v, http=%v) = %v, want ok=%v", c.name, c.g, c.http, err, c.ok)
		}
	}
}

func TestCheckNeverExpiresGrants(t *testing.T) {
	pub := func(s string) grantRule { return grantRule{Action: "publish", Subject: s} }
	st := func(s string) grantRule { return grantRule{Action: "state", Subject: s} }
	cases := []struct {
		name   string
		grants []grantRule
		ok     bool
	}{
		{"publish on an evt subject", []grantRule{pub("evt.car.driving.started")}, true},
		{"publish with * from the 4th token", []grantRule{pub("evt.car.driving.*")}, true},
		{"state name", []grantRule{st("car.driving")}, true},
		{"single literal state name", []grantRule{st("car")}, true},
		{"state wildcard after a literal token", []grantRule{st("car.*")}, true},
		{"state wildcard in the middle", []grantRule{st("car.*.x")}, true},
		{"publish and state together", []grantRule{pub("evt.car.driving.started"), st("car.driving")}, true},
		{"state only", []grantRule{st("home.door.front")}, true},

		{"no grants", nil, false},
		{"subscribe", []grantRule{{Action: "subscribe", Subject: "evt.car.>"}}, false},
		{"request", []grantRule{{Action: "request", Subject: "svc.weather.now"}}, false},
		{"publish with >", []grantRule{pub("evt.car.>")}, false},
		{"publish with 3 tokens", []grantRule{pub("evt.car.driving")}, false},
		{"publish with * in the domain", []grantRule{pub("evt.*.driving.started")}, false},
		{"publish with * in the entity", []grantRule{pub("evt.car.*.started")}, false},
		{"publish not starting with evt", []grantRule{pub("svc.car.driving.started")}, false},
		{"state with >", []grantRule{st("car.>")}, false},
		{"state starting with *", []grantRule{st("*.driving")}, false},
		{"state named pulse", []grantRule{st("pulse")}, false},
		{"state starting with pulse", []grantRule{st("pulse.*")}, false},
		{"one bad grant among good ones", []grantRule{pub("evt.car.driving.started"), st("pulse.x")}, false},
	}
	for _, c := range cases {
		err := checkNeverExpiresGrants(c.grants)
		if (err == nil) != c.ok {
			t.Errorf("%s: checkNeverExpiresGrants = %v, want ok=%v", c.name, err, c.ok)
		}
	}
}

func TestGrantRulesValidator(t *testing.T) {
	set := func(gs ...map[string]string) types.Set {
		vals := make([]attr.Value, 0, len(gs))
		for _, g := range gs {
			vals = append(vals, types.ObjectValueMust(grantAttrTypes, map[string]attr.Value{
				"action": types.StringValue(g["action"]), "subject": optString(g["subject"]),
				"stream": optString(g["stream"]), "name": optString(g["name"]),
			}))
		}
		return types.SetValueMust(grantObjectType, vals)
	}
	run := func(v validator.Set, s types.Set) bool {
		resp := &validator.SetResponse{}
		v.ValidateSet(context.Background(), validator.SetRequest{Path: path.Root("grants"), ConfigValue: s}, resp)
		return resp.Diagnostics.HasError()
	}
	token := grantRulesValidator{http: true}
	client := grantRulesValidator{http: false}
	cases := []struct {
		name    string
		v       grantRulesValidator
		set     types.Set
		invalid bool
	}{
		{"token state grant", token, set(map[string]string{"action": "state", "subject": "car.*"}), false},
		{"client state grant", client, set(map[string]string{"action": "state", "subject": "car.*"}), true},
		{"client subscribe to _sys.state", client, set(map[string]string{"action": "subscribe", "subject": "_sys.state.>"}), false},
		{"client publish to _sys.state", client, set(map[string]string{"action": "publish", "subject": "_sys.state.>"}), true},
		{"client publish under evt.pulse.state", client, set(map[string]string{"action": "publish", "subject": "evt.pulse.state.>"}), true},
		{"client publish under evt.>", client, set(map[string]string{"action": "publish", "subject": "evt.>"}), false},
		{"token publish to _sys.alert", token, set(map[string]string{"action": "publish", "subject": "_sys.alert.>"}), true},
		{"token state with a name", token, set(map[string]string{"action": "state", "subject": "car", "name": "x"}), true},
		{"empty set", client, types.SetValueMust(grantObjectType, nil), false},
		{"null set", client, types.SetNull(grantObjectType), false},
		{"unknown set", client, types.SetUnknown(grantObjectType), false},
	}
	for _, c := range cases {
		if got := run(c.v, c.set); got != c.invalid {
			t.Errorf("%s: invalid = %v, want %v", c.name, got, c.invalid)
		}
	}
}
