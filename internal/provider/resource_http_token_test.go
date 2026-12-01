package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/aurimasniekis/terraform-provider-pulse/internal/client"
)

func TestAccHTTPToken(t *testing.T) {
	testAccPreCheck(t)
	name := randName("tok")
	var id string
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkGone(t, "pulse_http_token", func(ctx context.Context, c *client.Client, a map[string]string) error {
			_, err := c.GetHTTPToken(ctx, a["id"])
			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: httpTokenConfig(name, `{ action = "publish", subject = "evt.ci.>" }`, `["192.0.2.0/24", "2001:db8::/32"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulse_http_token.t", "status", "active"),
					resource.TestCheckResourceAttr("pulse_http_token.t", "cidrs.#", "2"),
					resource.TestMatchResourceAttr("pulse_http_token.t", "secret", regexpMust(`^pulse_`)),
					capture("pulse_http_token.t", "id", &id),
				),
			},
			{Config: httpTokenConfig(name, `{ action = "publish", subject = "evt.ci.>" }`, `["192.0.2.0/24", "2001:db8::/32"]`),
				ConfigPlanChecks: expectNoop("pulse_http_token.t")},
			{ResourceName: "pulse_http_token.t", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"secret"}},
			// Tokens cannot be edited: a grant change replaces the token (and frees the name for the new one).
			{
				Config:           httpTokenConfig(name, `{ action = "subscribe", subject = "evt.ci.>" }`, `[]`),
				ConfigPlanChecks: expectReplace("pulse_http_token.t"),
				Check:            resource.TestCheckResourceAttr("pulse_http_token.t", "cidrs.#", "0"),
			},
			{
				PreConfig: oob(t, func(ctx context.Context, c *client.Client) error {
					tok, err := c.ListHTTPTokens(ctx)
					if err != nil {
						return err
					}
					for _, x := range tok {
						if x.Name == name && x.Status == "active" {
							return c.RevokeHTTPToken(ctx, x.ID)
						}
					}
					return fmt.Errorf("token %s not found", name)
				}),
				Config:           httpTokenConfig(name, `{ action = "subscribe", subject = "evt.ci.>" }`, `[]`),
				ConfigPlanChecks: expectRecreate("pulse_http_token.t"),
			},
		},
	})
}

func TestAccHTTPTokenValidation(t *testing.T) {
	testAccPreCheck(t)
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: httpTokenConfig(randName("tok"), `{ action = "publish", subject = "evt.ci.>" }`, `["192.0.2.10/24"]`),
				ExpectError: regexpMust(`canonical form`)},
			{Config: httpTokenConfig(randName("tok"), `{ action = "durable", subject = "evt.ci.>", name = "x" }`, `[]`),
				ExpectError: regexpMust(`value must be one of`)},
		},
	})
}

func TestAccHTTPTokenStateGrants(t *testing.T) {
	testAccPreCheck(t)
	name := randName("tok")
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// A never-expiring token with a narrow publish grant and a state read grant: no expiry, no expires_in_days.
			{
				Config: neverExpiresTokenConfig(name, `{ action = "publish", subject = "evt.car.driving.started" },
    { action = "state", subject = "car.driving" }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulse_http_token.t", "status", "active"),
					resource.TestCheckResourceAttr("pulse_http_token.t", "never_expires", "true"),
					resource.TestCheckResourceAttr("pulse_http_token.t", "grants.#", "2"),
					resource.TestCheckNoResourceAttr("pulse_http_token.t", "expires_at"),
					resource.TestCheckNoResourceAttr("pulse_http_token.t", "expires_in_days"),
					resource.TestMatchResourceAttr("pulse_http_token.t", "secret", regexpMust(`^pulse_`)),
				),
			},
			{
				Config: neverExpiresTokenConfig(name, `{ action = "publish", subject = "evt.car.driving.started" },
    { action = "state", subject = "car.driving" }`),
				ConfigPlanChecks: expectNoop("pulse_http_token.t"),
			},
			{ResourceName: "pulse_http_token.t", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"secret"}},
		},
	})
}

// TestAccHTTPTokenUnknownNeverExpires: never_expires comes from another resource, so it is unknown at plan time.
func TestAccHTTPTokenUnknownNeverExpires(t *testing.T) {
	testAccPreCheck(t)
	name := randName("tok")
	cfg := func(v string) string {
		return fmt.Sprintf(`
resource "terraform_data" "flag" {
  input = %s
}

resource "pulse_http_token" "t" {
  name          = %q
  never_expires = terraform_data.flag.output
  grants        = [{ action = "publish", subject = "evt.car.driving.started" }]
}
`, v, name)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg("true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulse_http_token.t", "never_expires", "true"),
					resource.TestCheckNoResourceAttr("pulse_http_token.t", "expires_at"),
					resource.TestCheckNoResourceAttr("pulse_http_token.t", "expires_in_days"),
				),
			},
			{
				Config: cfg("false"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulse_http_token.t", "never_expires", "false"),
					resource.TestCheckResourceAttr("pulse_http_token.t", "expires_in_days", "365"),
					resource.TestCheckResourceAttrSet("pulse_http_token.t", "expires_at"),
				),
			},
		},
	})
}

// TestAccHTTPTokenExpiringStateGrants: an expiring token may read any state, including the pulse.* built-ins.
func TestAccHTTPTokenExpiringStateGrants(t *testing.T) {
	testAccPreCheck(t)
	name := randName("tok")
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: httpTokenConfig(name, `{ action = "state", subject = "pulse.*" }`, `[]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("pulse_http_token.t", "never_expires", "false"),
					resource.TestCheckResourceAttr("pulse_http_token.t", "expires_in_days", "365"),
					resource.TestCheckResourceAttrSet("pulse_http_token.t", "expires_at"),
				),
			},
		},
	})
}

// TestAccHTTPTokenStateGrantValidation: refusals the plan makes before any API call. Each one must match what the
// server would refuse (go-pulse internal/tokens CheckNeverExpiresScope and natsauth grant rules).
func TestAccHTTPTokenStateGrantValidation(t *testing.T) {
	testAccPreCheck(t)
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: neverExpiresTokenConfig(randName("tok"), `{ action = "state", subject = "car.>" }`),
				ExpectError: regexpMust(`may\s+not\s+contain\s+'>'`)},
			{Config: neverExpiresTokenConfig(randName("tok"), `{ action = "state", subject = "*.driving" }`),
				ExpectError: regexpMust(`must\s+start\s+with\s+a\s+literal\s+token`)},
			{Config: neverExpiresTokenConfig(randName("tok"), `{ action = "state", subject = "pulse.x" }`),
				ExpectError: regexpMust(`may\s+not\s+start\s+with\s+pulse`)},
			{Config: neverExpiresTokenConfig(randName("tok"), `{ action = "subscribe", subject = "evt.car.>" }`),
				ExpectError: regexpMust(`may\s+only\s+have\s+publish\s+and\s+state\s+grants`)},
			{Config: neverExpiresTokenConfig(randName("tok"), `{ action = "publish", subject = "evt.car.driving" }`),
				ExpectError: regexpMust(`needs\s+at\s+least\s+4\s+tokens`)},
			{Config: neverExpiresTokenConfig(randName("tok"), ``),
				ExpectError: regexpMust(`at\s+least\s+one\s+publish\s+or\s+state\s+grant`)},
			{Config: `
resource "pulse_http_token" "t" {
  name            = "` + randName("tok") + `"
  never_expires   = true
  expires_in_days = 30
  grants          = [{ action = "state", subject = "car.driving" }]
}
`, ExpectError: regexpMust(`cannot\s+be\s+set\s+for\s+a\s+never_expires\s+token`)},
			{Config: httpTokenConfig(randName("tok"), `{ action = "state", subject = "car.Driving" }`, `[]`),
				ExpectError: regexpMust(`invalid\s+state\s+name\s+token`)},
			{Config: httpTokenConfig(randName("tok"), `{ action = "state", subject = "car.driving", name = "x" }`, `[]`),
				ExpectError: regexpMust(`state\s+grants\s+take\s+no\s+stream\s+or\s+name`)},
			{Config: httpTokenConfig(randName("tok"), `{ action = "publish", subject = "_sys.alert.>" }`, `[]`),
				ExpectError: regexpMust(`alert\s+subjects\s+are\s+subscribe-only`)},
			{Config: httpTokenConfig(randName("tok"), `{ action = "publish", subject = "_sys.state.car.*" }`, `[]`),
				ExpectError: regexpMust(`state\s+change\s+notifications\s+are\s+subscribe-only`)},
			{Config: httpTokenConfig(randName("tok"), `{ action = "publish", subject = "evt.pulse.state.changed.>" }`, `[]`),
				ExpectError: regexpMust(`reserved\s+for\s+pulsed's\s+state\s+change\s+events`)},
		},
	})
}

func neverExpiresTokenConfig(name, grants string) string {
	return fmt.Sprintf(`
resource "pulse_http_token" "t" {
  name          = %q
  never_expires = true
  grants        = [%s]
}
`, name, grants)
}

func httpTokenConfig(name, grant, cidrs string) string {
	return fmt.Sprintf(`
resource "pulse_http_token" "t" {
  name   = %q
  grants = [%s]
  cidrs  = %s
}
`, name, grant, cidrs)
}
