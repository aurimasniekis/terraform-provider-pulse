package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aurimasniekis/terraform-provider-pulse/internal/client"
)

func init() {
	registerDataSource(NewMCPAppDataSource)
	registerDataSource(NewMCPToolsDataSource)
}

// mcpAppDataSource looks up an MCP app that registered over OAuth.
type mcpAppDataSource struct{ baseDataSource }

var _ datasource.DataSourceWithConfigValidators = (*mcpAppDataSource)(nil)

// NewMCPAppDataSource returns the pulse_mcp_app data source.
func NewMCPAppDataSource() datasource.DataSource { return &mcpAppDataSource{} }

type mcpAppDataModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	ClientURI    types.String `tfsdk:"client_uri"`
	RedirectURIs types.List   `tfsdk:"redirect_uris"`
	Tools        types.Set    `tfsdk:"tools"`
}

func (d *mcpAppDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mcp_app"
}

func (d *mcpAppDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name"))}
}

func (d *mcpAppDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An MCP app that registered itself over OAuth (Pulse 0.2.0 and later). Apps cannot be created with " +
			"Terraform: look one up to manage its tool allowlist with [`pulse_mcp_app_tools`](../resources/mcp_app_tools.md). " +
			"Look it up by `id` (the client ID) or by `name`; the name is what the app called itself and is not unique, so a name " +
			"that matches several apps is an error.",
		Attributes: map[string]schema.Attribute{
			"id":            schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "The app's client ID."},
			"name":          schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: "The name the app gave itself (not verified)."},
			"client_uri":    schema.StringAttribute{Computed: true, MarkdownDescription: "The app's own URL, when it gave one (not verified)."},
			"redirect_uris": schema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Where the app's OAuth flow returns to."},
			"tools": schema.SetAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "The only MCP tools the app may use; " +
				"null when every tool is allowed."},
		},
	}
}

func (d *mcpAppDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m mcpAppDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := d.client.GetMCPSettings(ctx)
	if err != nil {
		apiError(&resp.Diagnostics, "Cannot read MCP apps", err)
		return
	}
	var found []client.MCPApp
	for _, a := range s.Apps {
		if (!m.ID.IsNull() && a.ID == m.ID.ValueString()) || (!m.Name.IsNull() && a.Name == m.Name.ValueString()) {
			found = append(found, a)
		}
	}
	switch {
	case len(found) == 0:
		resp.Diagnostics.AddError("MCP app not found", "No registered MCP app matches. Apps appear after they register over OAuth; "+
			"OAuth for MCP apps may also be off on this server.")
		return
	case len(found) > 1:
		resp.Diagnostics.AddError("MCP app name is not unique", "Several apps are called that; look the app up by id instead.")
		return
	}
	a := found[0]
	m.ID, m.Name, m.ClientURI = types.StringValue(a.ID), types.StringValue(a.Name), types.StringValue(a.ClientURI)
	m.RedirectURIs = listOf(a.RedirectURIs)
	m.Tools = toolsSet(a.Tools)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// mcpToolsDataSource lists the MCP tools an allowlist may name.
type mcpToolsDataSource struct{ baseDataSource }

// NewMCPToolsDataSource returns the pulse_mcp_tools data source.
func NewMCPToolsDataSource() datasource.DataSource { return &mcpToolsDataSource{} }

type mcpToolsDataModel struct {
	ID    types.String `tfsdk:"id"`
	Names types.Set    `tfsdk:"names"`
	Tools types.List   `tfsdk:"tools"`
}

var mcpToolAttrTypes = map[string]attr.Type{"name": types.StringType, "does": types.StringType, "needs": types.StringType}

func (d *mcpToolsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mcp_tools"
}

func (d *mcpToolsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Every MCP tool the server offers (Pulse 0.2.0 and later), the names an allowlist " +
			"([`pulse_mcp_app_tools`](../resources/mcp_app_tools.md), [`pulse_mcp_token_tools`](../resources/mcp_token_tools.md)) may use.",
		Attributes: map[string]schema.Attribute{
			"id":    schema.StringAttribute{Computed: true, MarkdownDescription: "Always `mcp_tools`."},
			"names": schema.SetAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "The tool names."},
			"tools": schema.ListAttribute{Computed: true, MarkdownDescription: "Each tool with what it does and the grant it needs.",
				ElementType: types.ObjectType{AttrTypes: mcpToolAttrTypes}},
		},
	}
}

func (d *mcpToolsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	s, err := d.client.GetMCPSettings(ctx)
	if err != nil {
		apiError(&resp.Diagnostics, "Cannot read MCP tools", err)
		return
	}
	names := make([]string, 0, len(s.Tools))
	objs := make([]attr.Value, 0, len(s.Tools))
	for _, t := range s.Tools {
		names = append(names, t.Name)
		objs = append(objs, types.ObjectValueMust(mcpToolAttrTypes, map[string]attr.Value{"name": types.StringValue(t.Name),
			"does": types.StringValue(t.Does), "needs": types.StringValue(t.Needs)}))
	}
	m := mcpToolsDataModel{ID: types.StringValue("mcp_tools"), Names: setOf(names),
		Tools: types.ListValueMust(types.ObjectType{AttrTypes: mcpToolAttrTypes}, objs)}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
