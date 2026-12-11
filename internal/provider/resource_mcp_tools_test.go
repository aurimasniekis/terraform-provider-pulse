package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func mcpAppToolsConfig(appName, body string) string {
	return fmt.Sprintf(`
data "pulse_mcp_app" "a" {
  name = %q
}

resource "pulse_mcp_app_tools" "t" {
  app_id = data.pulse_mcp_app.a.id
%s
}
`, appName, body)
}

func TestAccMCPAppTools(t *testing.T) {
	testAccPreCheck(t)
	app := randName("app")
	id := registerMCPApp(t, app)
	const res = "pulse_mcp_app_tools.t"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: mcpAppToolsConfig(app, `  tools = ["whoami", "list_states", "read_state"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "id", id),
					resource.TestCheckResourceAttr(res, "name", app),
					resource.TestCheckResourceAttr(res, "tools.#", "3"),
					resource.TestCheckResourceAttr("data.pulse_mcp_app.a", "id", id),
					resource.TestCheckResourceAttr("data.pulse_mcp_app.a", "redirect_uris.#", "1"),
					func(*terraform.State) error {
						a, err := adminClient(t).GetMCPApp(context.Background(), id)
						if err != nil {
							return err
						}
						if len(a.Tools) != 3 {
							return fmt.Errorf("tools in Pulse: %v", a.Tools)
						}
						return nil
					},
				),
			},
			{
				Config:           mcpAppToolsConfig(app, `  tools = ["whoami"]`),
				ConfigPlanChecks: expectUpdate(res),
				Check:            resource.TestCheckResourceAttr(res, "tools.#", "1"),
			},
			{ResourceName: res, ImportState: true, ImportStateVerify: true, ImportStateId: id, ImportStateVerifyIdentifierAttribute: "id"},
			// Leaving tools out allows every tool again.
			{
				Config:           mcpAppToolsConfig(app, ""),
				ConfigPlanChecks: expectUpdate(res),
				Check:            resource.TestCheckNoResourceAttr(res, "tools.#"),
			},
			// A tool Pulse does not know is refused.
			{Config: mcpAppToolsConfig(app, `  tools = ["no_such_tool"]`), ExpectError: regexpMust(`not an MCP tool`)},
		},
	})
}

func TestAccMCPAppToolsMissing(t *testing.T) {
	testAccPreCheck(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: `resource "pulse_mcp_app_tools" "t" {
  app_id = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
  tools  = ["whoami"]
}`, ExpectError: regexpMust(`(?s)not found|404`)},
			{Config: `data "pulse_mcp_app" "a" {
  name = "no-such-app"
}`, ExpectError: regexpMust(`MCP app not found`)},
		},
	})
}

func TestAccMCPTokenTools(t *testing.T) {
	testAccPreCheck(t)
	name := randName("mcptok")
	cfg := func(body string) string {
		return httpTokenConfig(name, `{ action = "subscribe", subject = "evt.tfmcp.>" }`, `[]`) + fmt.Sprintf(`
resource "pulse_mcp_token_tools" "t" {
  token_id = pulse_http_token.t.id
%s
}
`, body)
	}
	const res = "pulse_mcp_token_tools.t"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg(`  tools = ["read_events", "search_events"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "name", name),
					resource.TestCheckResourceAttr(res, "tools.#", "2"),
					resource.TestCheckResourceAttrPair(res, "id", "pulse_http_token.t", "id"),
				),
			},
			{
				Config:           cfg(`  tools = ["read_events"]`),
				ConfigPlanChecks: expectUpdate(res),
				Check:            resource.TestCheckResourceAttr(res, "tools.#", "1"),
			},
			{ResourceName: res, ImportState: true, ImportStateVerify: true, ImportStateIdFunc: importID(res, "token_id"),
				ImportStateVerifyIdentifierAttribute: "id"},
			{Config: cfg(""), ConfigPlanChecks: expectUpdate(res), Check: resource.TestCheckNoResourceAttr(res, "tools.#")},
		},
	})
}

func TestAccMCPToolsDataSource(t *testing.T) {
	testAccPreCheck(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "pulse_mcp_tools" "all" {}`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.pulse_mcp_tools.all", "id", "mcp_tools"),
				resource.TestCheckTypeSetElemAttr("data.pulse_mcp_tools.all", "names.*", "whoami"),
				resource.TestCheckResourceAttrSet("data.pulse_mcp_tools.all", "tools.0.does"),
			),
		}},
	})
}
