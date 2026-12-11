package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aurimasniekis/terraform-provider-pulse/internal/client"
)

func init() {
	registerResource(NewMCPAppToolsResource)
	registerResource(NewMCPTokenToolsResource)
}

// toolsAttribute is the optional tool allowlist; null is every tool.
func toolsAttribute() schema.SetAttribute {
	return schema.SetAttribute{MarkdownDescription: "The only MCP tools allowed, 1 to 64 names. Leave it out to allow every tool.",
		ElementType: types.StringType, Optional: true,
		Validators: []validator.Set{setvalidator.SizeBetween(1, 64), setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))}}
}

// toolsSet converts Pulse's allowlist (empty is every tool) to the attribute (null is every tool).
func toolsSet(tools []string) types.Set {
	if len(tools) == 0 {
		return types.SetNull(types.StringType)
	}
	return setOf(tools)
}

type mcpAppToolsResource struct{ baseResource }

var _ resource.ResourceWithImportState = (*mcpAppToolsResource)(nil)

// NewMCPAppToolsResource returns the pulse_mcp_app_tools resource.
func NewMCPAppToolsResource() resource.Resource { return &mcpAppToolsResource{} }

type mcpAppToolsModel struct {
	ID    types.String `tfsdk:"id"`
	AppID types.String `tfsdk:"app_id"`
	Name  types.String `tfsdk:"name"`
	Tools types.Set    `tfsdk:"tools"`
}

func (r *mcpAppToolsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mcp_app_tools"
}

func (r *mcpAppToolsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The MCP tools an MCP app may list and call (Pulse 0.2.0 and later). This only narrows what the " +
			"holder can do: every tool still checks the grants of the connection or token. Without `tools`, every tool is allowed " +
			"(the default).\n\n" +
			"The resource creates nothing: MCP apps register themselves over OAuth. It sets the allowlist of something that exists, and fails when it does not. " +
			"Destroying it leaves the allowlist as it is, so a restriction is never widened by removing the resource; set " +
			"`tools` to nothing (leave it out) and apply to allow every tool again. Import with the app ID.\n\n" +
			"Needs the `clients.write` permission. The tool names are listed by the [`pulse_mcp_tools`](../data-sources/mcp_tools.md) data source.",
		Attributes: map[string]schema.Attribute{
			"id": idAttribute("The app ID."),
			"app_id": schema.StringAttribute{Required: true, MarkdownDescription: "The app's client ID (`data.pulse_mcp_app.x.id`). Changing it forces a new resource.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}, Validators: []validator.String{stringvalidator.LengthAtLeast(1)}},
			"name":  computedString("The name of the app."),
			"tools": toolsAttribute(),
		},
	}
}

func (m *mcpAppToolsModel) fill(id, name string, tools []string) {
	m.ID, m.AppID, m.Name = types.StringValue(id), types.StringValue(id), types.StringValue(name)
	m.Tools = toolsSet(tools)
}

func (r *mcpAppToolsResource) apply(ctx context.Context, plan *mcpAppToolsModel, diags *diag.Diagnostics, summary string) {
	id := plan.AppID.ValueString()
	if _, err := r.client.GetMCPApp(ctx, id); err != nil {
		apiError(diags, summary, err)
		return
	}
	if err := r.client.SetMCPAppTools(ctx, id, stringsOf(ctx, plan.Tools, diags)); err != nil {
		apiError(diags, summary, err)
		return
	}
	cur, err := r.client.GetMCPApp(ctx, id)
	if err != nil {
		apiError(diags, summary, err)
		return
	}
	plan.fill(cur.ID, cur.Name, cur.Tools)
}

func (r *mcpAppToolsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan mcpAppToolsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics, "Cannot set the tools of the app")
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *mcpAppToolsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state mcpAppToolsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cur, err := r.client.GetMCPApp(ctx, state.AppID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "Cannot read the app", err)
		return
	}
	state.fill(cur.ID, cur.Name, cur.Tools)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *mcpAppToolsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan mcpAppToolsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics, "Cannot set the tools of the app")
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete only forgets the resource: an allowlist is never widened by removing it from the configuration.
func (r *mcpAppToolsResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}

func (r *mcpAppToolsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("app_id"), req.ID)...)
}

type mcpTokenToolsResource struct{ baseResource }

var _ resource.ResourceWithImportState = (*mcpTokenToolsResource)(nil)

// NewMCPTokenToolsResource returns the pulse_mcp_token_tools resource.
func NewMCPTokenToolsResource() resource.Resource { return &mcpTokenToolsResource{} }

type mcpTokenToolsModel struct {
	ID      types.String `tfsdk:"id"`
	TokenID types.String `tfsdk:"token_id"`
	Name    types.String `tfsdk:"name"`
	Tools   types.Set    `tfsdk:"tools"`
}

func (r *mcpTokenToolsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mcp_token_tools"
}

func (r *mcpTokenToolsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The MCP tools an HTTP token used as an MCP bearer token may list and call (Pulse 0.2.0 and later). This only narrows what the " +
			"holder can do: every tool still checks the grants of the connection or token. Without `tools`, every tool is allowed " +
			"(the default).\n\n" +
			"The resource creates nothing: HTTP tokens have their own resource. It sets the allowlist of something that exists, and fails when it does not. " +
			"Destroying it leaves the allowlist as it is, so a restriction is never widened by removing the resource; set " +
			"`tools` to nothing (leave it out) and apply to allow every tool again. Import with the token ID.\n\n" +
			"Needs the `clients.write` permission. The tool names are listed by the [`pulse_mcp_tools`](../data-sources/mcp_tools.md) data source.",
		Attributes: map[string]schema.Attribute{
			"id": idAttribute("The token ID."),
			"token_id": schema.StringAttribute{Required: true, MarkdownDescription: "ID of an active HTTP token (`pulse_http_token.x.id`). Changing it forces a new resource.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}, Validators: []validator.String{stringvalidator.LengthAtLeast(1)}},
			"name":  computedString("The name of the token."),
			"tools": toolsAttribute(),
		},
	}
}

func (m *mcpTokenToolsModel) fill(id, name string, tools []string) {
	m.ID, m.TokenID, m.Name = types.StringValue(id), types.StringValue(id), types.StringValue(name)
	m.Tools = toolsSet(tools)
}

func (r *mcpTokenToolsResource) apply(ctx context.Context, plan *mcpTokenToolsModel, diags *diag.Diagnostics, summary string) {
	id := plan.TokenID.ValueString()
	if _, err := r.client.GetMCPToken(ctx, id); err != nil {
		apiError(diags, summary, err)
		return
	}
	if err := r.client.SetMCPTokenTools(ctx, id, stringsOf(ctx, plan.Tools, diags)); err != nil {
		apiError(diags, summary, err)
		return
	}
	cur, err := r.client.GetMCPToken(ctx, id)
	if err != nil {
		apiError(diags, summary, err)
		return
	}
	plan.fill(cur.ID, cur.Name, cur.Tools)
}

func (r *mcpTokenToolsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan mcpTokenToolsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics, "Cannot set the tools of the token")
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *mcpTokenToolsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state mcpTokenToolsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cur, err := r.client.GetMCPToken(ctx, state.TokenID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "Cannot read the token", err)
		return
	}
	state.fill(cur.ID, cur.Name, cur.Tools)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *mcpTokenToolsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan mcpTokenToolsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, &resp.Diagnostics, "Cannot set the tools of the token")
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete only forgets the resource: an allowlist is never widened by removing it from the configuration.
func (r *mcpTokenToolsResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}

func (r *mcpTokenToolsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("token_id"), req.ID)...)
}
