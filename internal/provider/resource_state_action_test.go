package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/aurimasniekis/terraform-provider-pulse/internal/client"
)

func stateActionConfig(name, body string) string {
	return fmt.Sprintf(`
resource "pulse_state" "s" {
  name    = %q
  filters = ["evt.tfa.%s.*"]
  set     = "true"
}

resource "pulse_outbound_webhook" "h" {
  name   = %q
  url    = %q
  filter = "evt.tfa.none.*"
}

resource "pulse_state_action" "a" {
  state_id = pulse_state.s.id
%s
}
`, name, name, name+"-h", testHookURL, body)
}

var testHookURL string

const sevData = "\nresource \"terraform_data\" \"sev\" {\n  input = \"info\"\n}\n"

func TestAccStateAction(t *testing.T) {
	testAccPreCheck(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	t.Cleanup(srv.Close)
	testHookURL = srv.URL + "/a"
	name := randName("sa")
	const res = "pulse_state_action.a"
	var stateID, actionID string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkGone(t, "pulse_state_action", func(ctx context.Context, c *client.Client, a map[string]string) error {
			_, err := c.GetStateAction(ctx, a["state_id"], a["action_id"])
			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: stateActionConfig(name, `
  name    = "notify"
  trigger = "set"
  target  = "webhook"
  hook_id = pulse_outbound_webhook.h.id
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "enabled", "true"),
					resource.TestCheckResourceAttr(res, "condition", ""),
					resource.TestCheckResourceAttr(res, "severity", ""),
					resource.TestCheckResourceAttr(res, "include_value", "true"),
					resource.TestCheckResourceAttr(res, "cooldown_seconds", "0"),
					resource.TestCheckResourceAttr(res, "hook_missing", "false"),
					resource.TestCheckNoResourceAttr(res, "held_seconds"),
					capture("pulse_state.s", "id", &stateID),
					capture(res, "action_id", &actionID),
				),
			},
			// Replace it by an alert action that fires when the value has been held.
			{
				Config: stateActionConfig(name, `
  name             = "stuck"
  trigger          = "held"
  held_seconds     = 600
  condition        = "trigger == 'held'"
  target           = "alert"
  severity         = "critical"
  include_value    = false
  cooldown_seconds = 3600
`),
				ConfigPlanChecks: expectUpdate(res),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "name", "stuck"),
					resource.TestCheckResourceAttr(res, "trigger", "held"),
					resource.TestCheckResourceAttr(res, "held_seconds", "600"),
					resource.TestCheckResourceAttr(res, "condition", "trigger == 'held'"),
					resource.TestCheckResourceAttr(res, "target", "alert"),
					resource.TestCheckResourceAttr(res, "severity", "critical"),
					resource.TestCheckNoResourceAttr(res, "hook_id"),
					resource.TestCheckResourceAttr(res, "include_value", "false"),
					resource.TestCheckResourceAttr(res, "cooldown_seconds", "3600"),
				),
			},
			// An alert action without a severity gets Pulse's default; a disabled action stays defined.
			{
				Config: stateActionConfig(name, `
  name    = "stuck"
  enabled = false
  trigger = "change"
  target  = "alert"
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "enabled", "false"),
					resource.TestCheckResourceAttr(res, "severity", "warning"),
					resource.TestCheckNoResourceAttr(res, "held_seconds"),
				),
			},
			// A severity from a value only known after apply is unknown at plan time and must not fail.
			{
				Config: stateActionConfig(name, `
  name     = "stuck"
  trigger  = "change"
  target   = "alert"
  severity = terraform_data.sev.output
`) + sevData,
				Check: resource.TestCheckResourceAttr(res, "severity", "info"),
			},
			// Removing the severity falls back to the default; a heredoc condition (trailing newline) is stable.
			{
				Config: stateActionConfig(name, `
  name      = "stuck"
  trigger   = "change"
  target    = "alert"
  condition = <<-EOT
    trigger == 'change'
  EOT
`) + sevData,
				ConfigPlanChecks: expectUpdate(res),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "severity", "warning"),
					resource.TestCheckResourceAttr(res, "condition", "trigger == 'change'\n"),
				),
			},
			{ResourceName: res, ImportState: true, ImportStateVerifyIgnore: []string{"condition"}, ImportStateVerify: true, ImportStateIdFunc: importID(res, "state_id", "action_id"),
				ImportStateVerifyIdentifierAttribute: "id"},
			// Deleted outside Terraform: the next plan creates it again.
			{
				PreConfig: oob(t, func(ctx context.Context, c *client.Client) error { return c.DeleteStateAction(ctx, stateID, actionID) }),
				Config: stateActionConfig(name, `
  name    = "stuck"
  enabled = false
  trigger = "change"
  target  = "alert"
`),
				ConfigPlanChecks: expectRecreate(res),
			},
		},
	})
}

func TestAccStateActionValidation(t *testing.T) {
	testAccPreCheck(t)
	cases := map[string]struct{ body, err string }{
		"heldNeedsSeconds": {"name = \"a\"\ntrigger = \"held\"\ntarget = \"alert\"", "needs held_seconds"},
		"secondsNotHeld":   {"name = \"a\"\ntrigger = \"set\"\nheld_seconds = 60\ntarget = \"alert\"", "only for trigger"},
		"heldRange":        {"name = \"a\"\ntrigger = \"held\"\nheld_seconds = 5\ntarget = \"alert\"", "held_seconds"},
		"webhookNeedsHook": {"name = \"a\"\ntrigger = \"set\"\ntarget = \"webhook\"", "needs hook_id"},
		"webhookSeverity":  {"name = \"a\"\ntrigger = \"set\"\ntarget = \"webhook\"\nhook_id = \"abc123\"\nseverity = \"info\"", "only for an alert"},
		"alertHook":        {"name = \"a\"\ntrigger = \"set\"\ntarget = \"alert\"\nhook_id = \"abc123\"", "only for a webhook"},
		"leadingDash":      {"name = \"-a\"\ntrigger = \"set\"\ntarget = \"alert\"", "must be 1-48"},
		"badName":          {"name = \"A B\"\ntrigger = \"set\"\ntarget = \"alert\"", "must be 1-48"},
		"badTrigger":       {"name = \"a\"\ntrigger = \"sometimes\"\ntarget = \"alert\"", "trigger"},
		"cooldown":         {"name = \"a\"\ntrigger = \"set\"\ntarget = \"alert\"\ncooldown_seconds = 90000", "cooldown_seconds"},
	}
	for n, c := range cases {
		t.Run(n, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{PlanOnly: true, ExpectError: regexpMust(c.err),
					Config: "resource \"pulse_state_action\" \"a\" {\n  state_id = \"abcdef123456\"\n" + c.body + "\n}\n"}},
			})
		})
	}
}
