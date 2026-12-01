package provider

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/aurimasniekis/terraform-provider-pulse/internal/client"
)

func stateConfig(name, body string) string {
	return fmt.Sprintf(`
resource "pulse_state" "s" {
  name    = %q
  filters = ["evt.tf.%s.*"]
%s
}
`, name, name, body)
}

func TestValidateStateFilter(t *testing.T) {
	for f, ok := range map[string]bool{
		"evt.>": true, "evt.car.driving.*": true, "evt.a.b.>": true, "evt.pulse.other": true,
		"car.driving": false, "evt.Car": false, "evt.a.>.b": false, "evt.pulse.state.>": false,
		"evt.pulse.state.changed.x": false, "evt.pulse.state": false, "evt.a b": false,
	} {
		if err := validateStateFilter(f); (err == nil) != ok {
			t.Errorf("validateStateFilter(%q) = %v, want ok=%v", f, err, ok)
		}
	}
}

func one(name, filters string) string {
	return "resource \"pulse_state\" \"s\" {\n  name = \"" + name + "\"\n  filters = " + filters + "\n}\n"
}

func TestAccStateValidation(t *testing.T) {
	testAccPreCheck(t)
	cfg := func(body string) string {
		return `resource "pulse_state" "s" {
  name    = "tf.valid"
  filters = ["evt.tf.valid.*"]
` + body + "\n}\n"
	}
	cases := map[string]struct{ config, err string }{
		"name":      {one("Bad Name", `["evt.x"]`), "Invalid state name"},
		"reserved":  {one("pulse.x", `["evt.x"]`), "Reserved state name"},
		"filter":    {one("x", `["car.x"]`), "Invalid state filter"},
		"changeSub": {one("x", `["evt.pulse.state.>"]`), "Invalid state filter"},
		"dupFilter": {one("x", `["evt.a", "evt.a"]`), "(?s)duplicate|unique"},
		"noFilter":  {one("x", `[]`), "(?s)at least 1"},
		"ttl":       {cfg("ttl_seconds = 5"), "(?s)ttl_seconds"},
		"vis":       {cfg(`visibility = "world"`), "visibility"},
		"backfill":  {cfg(`backfill = "all"`), "backfill"},
		"bfSeconds": {cfg("backfill_seconds = 120"), "needs backfill"},
		"bfRange":   {cfg(`backfill = "replay"` + "\nbackfill_seconds = 30"), "backfill_seconds"},
		"initial":   {cfg(`initial = "{nope"`), "not valid JSON"},
		"emptySet":  {cfg(`set = ""`), "(?s)at least 1"},
		"winDur":    {cfg("window {\n name = \"w\"\n duration_seconds = 90\n}"), "multiple of 60"},
		"winRange":  {cfg("window {\n name = \"w\"\n duration_seconds = 60480000\n}"), "duration_seconds"},
		"winName":   {cfg("window {\n name = \"W1\"\n duration_seconds = 60\n}"), "must start with a lowercase"},
		"winDup": {cfg("window {\n name = \"w\"\n duration_seconds = 60\n}\nwindow {\n name = \"w\"\n duration_seconds = 120\n}"),
			"Duplicate window name"},
		"winMax": {cfg(func() string {
			s := ""
			for i := range 5 {
				s += fmt.Sprintf("window {\n name = \"w%d\"\n duration_seconds = 60\n}\n", i)
			}
			return s
		}()), "(?s)at most 4"},
	}
	for n, c := range cases {
		t.Run(n, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps:                    []resource.TestStep{{Config: c.config, PlanOnly: true, ExpectError: regexpMust(c.err)}},
			})
		})
	}
}

// TestAccStateLimits checks the expression length limit (2048 bytes) and the initial size limit, which is
// measured compacted: indentation does not count.
func TestAccStateLimits(t *testing.T) {
	testAccPreCheck(t)
	cfg := func(body string) string {
		return `resource "pulse_state" "s" {
  name    = "tf.limits"
  filters = ["evt.tf.limits.*"]
` + body + "\n}\n"
	}
	long := func(n int) string { return strings.Repeat("a", n) }
	ok := map[string]string{
		"set at limit":    cfg(`set = "` + long(2048) + `"`),
		"clear at limit":  cfg(`clear = "` + long(2048) + `"`),
		"value at limit":  cfg(`value = "` + long(2048) + `"`),
		"window at limit": cfg("window {\n name = \"w\"\n duration_seconds = 60\n value = \"" + long(2048) + "\"\n}"),
		"indented initial over the limit raw, under it compacted": cfg("initial = <<EOT\n{\n" +
			strings.Repeat(" ", 5000) + "\"on\": false\n}\nEOT"),
	}
	for n, c := range ok {
		t.Run(n, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps:                    []resource.TestStep{{Config: c, PlanOnly: true, ExpectNonEmptyPlan: true}},
			})
		})
	}
	tooLong := map[string]struct{ config, err string }{
		"set over limit":    {cfg(`set = "` + long(2049) + `"`), "2048"},
		"clear over limit":  {cfg(`clear = "` + long(2049) + `"`), "2048"},
		"value over limit":  {cfg(`value = "` + long(2049) + `"`), "2048"},
		"window over limit": {cfg("window {\n name = \"w\"\n duration_seconds = 60\n key = \"" + long(2049) + "\"\n}"), "2048"},
		"initial too large": {cfg(`initial = jsonencode("` + long(4100) + `")`), "too large"},
	}
	for n, c := range tooLong {
		t.Run(n, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps:                    []resource.TestStep{{Config: c.config, PlanOnly: true, ExpectError: regexpMust(c.err)}},
			})
		})
	}
}

func TestAccState(t *testing.T) {
	testAccPreCheck(t)
	name := randName("st")
	renamed := name + "-b"
	var id string
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkGone(t, "pulse_state", func(ctx context.Context, c *client.Client, a map[string]string) error {
			_, err := c.GetState(ctx, a["id"])
			return err
		}),
		Steps: []resource.TestStep{
			// Defaults.
			{
				Config: stateConfig(name, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulse_state.s", "name", name),
					resource.TestCheckResourceAttr("pulse_state.s", "set", "true"),
					resource.TestCheckResourceAttr("pulse_state.s", "clear", ""),
					resource.TestCheckResourceAttr("pulse_state.s", "initial", "null"),
					resource.TestCheckResourceAttr("pulse_state.s", "visibility", "protected"),
					resource.TestCheckResourceAttr("pulse_state.s", "change_events", "true"),
					resource.TestCheckResourceAttr("pulse_state.s", "backfill", "last"),
					resource.TestCheckResourceAttr("pulse_state.s", "enabled", "true"),
					resource.TestCheckResourceAttr("pulse_state.s", "window.#", "0"),
					resource.TestCheckResourceAttr("pulse_state.s", "read_path", "/api/v1/states/"+name),
					capture("pulse_state.s", "id", &id),
				),
			},
			{Config: stateConfig(name, ""), ConfigPlanChecks: expectNoop("pulse_state.s")},
			// Rules, JSON initial value, TTL and flags change in place.
			{
				Config: stateConfig(name, `
  description   = "Is the thing on?"
  set           = "subject == 'evt.tf.`+name+`.on'"
  clear         = "subject == 'evt.tf.`+name+`.off'"
  value         = "{'on': true}"
  initial       = jsonencode({ on = false })
  ttl_seconds   = 3600
  public_times  = false
  change_events = false
`),
				ConfigPlanChecks: expectUpdate("pulse_state.s"),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID("pulse_state.s", &id),
					resource.TestCheckResourceAttr("pulse_state.s", "ttl_seconds", "3600"),
					resource.TestCheckResourceAttr("pulse_state.s", "change_events", "false"),
					resource.TestCheckResourceAttr("pulse_state.s", "initial", `{"on":false}`),
				),
			},
			// The same JSON written differently is not a change.
			{
				Config: stateConfig(name, `
  description   = "Is the thing on?"
  set           = "subject == 'evt.tf.`+name+`.on'"
  clear         = "subject == 'evt.tf.`+name+`.off'"
  value         = "{'on': true}"
  initial       = "{ \"on\": false }"
  ttl_seconds   = 3600
  change_events = false
`),
				ConfigPlanChecks: expectNoop("pulse_state.s"),
			},
			// Public, a window, a replay backfill.
			{
				Config: stateConfig(name, `
  visibility       = "public"
  public_times     = true
  value            = "window.w.count"
  backfill         = "replay"
  backfill_seconds = 3600
  window {
    name             = "w"
    duration_seconds = 600
    where            = "true"
  }
`),
				ConfigPlanChecks: expectUpdate("pulse_state.s"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulse_state.s", "visibility", "public"),
					resource.TestCheckResourceAttr("pulse_state.s", "backfill", "replay"),
					resource.TestCheckResourceAttr("pulse_state.s", "backfill_seconds", "3600"),
					resource.TestCheckResourceAttr("pulse_state.s", "window.#", "1"),
					resource.TestCheckResourceAttr("pulse_state.s", "window.0.name", "w"),
					resource.TestCheckResourceAttr("pulse_state.s", "window.0.key", ""),
				),
			},
			// Add a second window, change the first, then reorder them.
			{
				Config: stateConfig(name, stateTwoWindows("w", 1200, "d", 3600)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulse_state.s", "window.#", "2"),
					resource.TestCheckResourceAttr("pulse_state.s", "window.0.duration_seconds", "1200"),
					resource.TestCheckResourceAttr("pulse_state.s", "window.1.name", "d"),
				),
			},
			{
				Config:           stateConfig(name, stateTwoWindows("d", 3600, "w", 1200)),
				ConfigPlanChecks: expectUpdate("pulse_state.s"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulse_state.s", "window.0.name", "d"),
					resource.TestCheckResourceAttr("pulse_state.s", "window.1.name", "w"),
				),
			},
			// Rename in place: same ID, new read path.
			{
				Config:           stateConfig(renamed, stateTwoWindows("d", 3600, "w", 1200)),
				ConfigPlanChecks: expectUpdate("pulse_state.s"),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID("pulse_state.s", &id),
					resource.TestCheckResourceAttr("pulse_state.s", "read_path", "/api/v1/states/"+renamed),
				),
			},
			{ResourceName: "pulse_state.s", ImportState: true, ImportStateVerify: true},
			{ResourceName: "pulse_state.s", ImportState: true, ImportStateId: renamed, ImportStateVerify: true},
			// A server-side validation error (bad expression) surfaces at apply.
			{
				Config:      stateConfig(renamed, `set = "1 +"`),
				ExpectError: regexpMust(`422`),
			},
			// Deleted out of band → re-created.
			{
				PreConfig: oob(t, func(ctx context.Context, c *client.Client) error {
					s, err := c.GetState(ctx, id)
					if err != nil {
						return err
					}
					return c.DeleteState(ctx, id, s.Name)
				}),
				Config:           stateConfig(renamed, ""),
				ConfigPlanChecks: expectRecreate("pulse_state.s"),
			},
		},
	})
}

func sameID(name string, id *string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttrWith(name, "id", func(v string) error {
		if v != *id {
			return fmt.Errorf("id changed from %s to %s", *id, v)
		}
		return nil
	})
}

func stateTwoWindows(n1 string, d1 int, n2 string, d2 int) string {
	return fmt.Sprintf(`
  value = "window.%[1]s.count"
  window {
    name             = %[1]q
    duration_seconds = %[2]d
  }
  window {
    name             = %[3]q
    duration_seconds = %[4]d
    key              = "payload?.k"
  }
`, n1, d1, n2, d2)
}

func TestAccStateDataSource(t *testing.T) {
	testAccPreCheck(t)
	name := randName("sd")
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: stateConfig(name, `
  initial = jsonencode(0)
  value   = "window.w.count"
  window {
    name             = "w"
    duration_seconds = 60
  }
`) + `
data "pulse_state" "by_name" {
  name = pulse_state.s.name
}
data "pulse_state" "by_id" {
  id = pulse_state.s.id
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair("data.pulse_state.by_name", "id", "pulse_state.s", "id"),
				resource.TestCheckResourceAttrPair("data.pulse_state.by_id", "name", "pulse_state.s", "name"),
				resource.TestCheckResourceAttrPair("data.pulse_state.by_id", "read_path", "pulse_state.s", "read_path"),
				resource.TestCheckResourceAttr("data.pulse_state.by_id", "active", "false"),
				resource.TestCheckResourceAttr("data.pulse_state.by_id", "current_value", "0"),
				resource.TestCheckResourceAttr("data.pulse_state.by_id", "window.#", "1"),
				resource.TestCheckResourceAttr("data.pulse_state.by_id", "window_status.#", "1"),
				resource.TestCheckResourceAttr("data.pulse_state.by_id", "window_status.0.name", "w"),
				resource.TestCheckResourceAttr("data.pulse_state.by_id", "window_status.0.count", "0"),
			),
		}},
	})
}
