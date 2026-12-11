package provider

import (
	"context"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aurimasniekis/terraform-provider-pulse/internal/client"
)

func init() { registerResource(NewStateActionResource) }

var stateActionNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

var (
	_ resource.ResourceWithImportState    = (*stateActionResource)(nil)
	_ resource.ResourceWithValidateConfig = (*stateActionResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*stateActionResource)(nil)
)

type stateActionResource struct{ baseResource }

// NewStateActionResource returns the pulse_state_action resource.
func NewStateActionResource() resource.Resource { return &stateActionResource{} }

type stateActionModel struct {
	ID              types.String `tfsdk:"id"`
	StateID         types.String `tfsdk:"state_id"`
	ActionID        types.String `tfsdk:"action_id"`
	Name            types.String `tfsdk:"name"`
	Enabled         types.Bool   `tfsdk:"enabled"`
	Trigger         types.String `tfsdk:"trigger"`
	HeldSeconds     types.Int64  `tfsdk:"held_seconds"`
	Condition       types.String `tfsdk:"condition"`
	Target          types.String `tfsdk:"target"`
	HookID          types.String `tfsdk:"hook_id"`
	Severity        types.String `tfsdk:"severity"`
	IncludeValue    types.Bool   `tfsdk:"include_value"`
	CooldownSeconds types.Int64  `tfsdk:"cooldown_seconds"`
	HookMissing     types.Bool   `tfsdk:"hook_missing"`
}

func (r *stateActionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_state_action"
}

func (r *stateActionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An action of a [`pulse_state`](state.md): when the state is set, cleared or changes, or has held its " +
			"value for a while, Pulse calls an outbound webhook or sends an alert. Needs Pulse 0.2.0 or later.\n\n" +
			"The token needs `webhooks.write` for a webhook action and `alerts.write` for an alert action, besides `states.write`. " +
			"An action fires only for changes after it was created or last enabled: a backfill never fires it, and a change more than " +
			"5 minutes old when processed (a backlog after downtime) is skipped. Firings are queued with the change, so a restart " +
			"neither loses nor repeats one. The runtime counters (fired, suppressed, skipped) are on the dashboard and not part of " +
			"this resource. Import with `<state id>/<action id>`.",
		Attributes: map[string]schema.Attribute{
			"id": idAttribute("`<state_id>/<action_id>`."),
			"state_id": schema.StringAttribute{MarkdownDescription: "ID of the state (`pulse_state.x.id`). Changing it forces a new action.",
				Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"action_id": computedString("The action's ID."),
			"name": schema.StringAttribute{MarkdownDescription: "1-48 characters of `a-z0-9_-` that start with a letter or digit, unique within the state.", Required: true,
				Validators: []validator.String{stringvalidator.RegexMatches(stateActionNameRE, "must be 1-48 characters of a-z, 0-9, '_' or '-', starting with a letter or digit")}},
			"enabled": schema.BoolAttribute{MarkdownDescription: "Fire the action (default true). Enabling a disabled action re-arms it: " +
				"it fires only for changes from then on.", Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"trigger": schema.StringAttribute{MarkdownDescription: "`set` (cleared to set), `clear` (set to cleared), `change` (every " +
				"change of active or value) or `held` (set with the same value for `held_seconds`).", Required: true,
				Validators: []validator.String{stringvalidator.OneOf("set", "clear", "change", "held")}},
			"held_seconds": schema.Int64Attribute{MarkdownDescription: "For `held` only: how long the state keeps its value, 10 s to 7 days " +
				"(604800).", Optional: true, Validators: []validator.Int64{int64validator.Between(10, 604800)}},
			"condition": schema.StringAttribute{MarkdownDescription: "Optional boolean expression over `state`, `prev`, `trigger` and " +
				"`cause`; the action fires only when it is true.", Optional: true, Computed: true, Default: stringdefault.StaticString("")},
			"target": schema.StringAttribute{MarkdownDescription: "`webhook` (deliver to an outbound webhook) or `alert` (notify through the " +
				"alert notifiers and history).", Required: true, Validators: []validator.String{stringvalidator.OneOf("webhook", "alert")}},
			"hook_id": schema.StringAttribute{MarkdownDescription: "For `webhook`: the ID of a [`pulse_outbound_webhook`](outbound_webhook.md). " +
				"The webhook's own filter does not apply: the action decides what is delivered.", Optional: true},
			"severity": schema.StringAttribute{MarkdownDescription: "For `alert`: `info`, `warning` (the default) or `critical`.",
				Optional: true, Computed: true, Validators: []validator.String{stringvalidator.OneOf("info", "warning", "critical")}},
			"include_value": schema.BoolAttribute{MarkdownDescription: "Include the state's value in the delivery or alert text (default true). " +
				"Turn it off for a state whose value is sensitive.", Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"cooldown_seconds": schema.Int64Attribute{MarkdownDescription: "Firings within this long after the previous one are suppressed " +
				"(0 to 86400, default 0).", Optional: true, Computed: true, Default: int64default.StaticInt64(0),
				Validators: []validator.Int64{int64validator.Between(0, 86400)}},
			"hook_missing": schema.BoolAttribute{MarkdownDescription: "True for a webhook action whose outbound webhook was deleted: its " +
				"deliveries are dropped.", Computed: true},
		},
	}
}

func (r *stateActionResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m stateActionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !m.Trigger.IsUnknown() {
		held := m.Trigger.ValueString() == "held"
		if held && m.HeldSeconds.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("held_seconds"), "Missing held_seconds", "trigger = \"held\" needs held_seconds.")
		}
		if !held && !m.HeldSeconds.IsNull() && !m.HeldSeconds.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root("held_seconds"), "Unexpected held_seconds", "held_seconds is only for trigger = \"held\".")
		}
	}
	if m.Target.IsUnknown() {
		return
	}
	switch m.Target.ValueString() {
	case "webhook":
		if m.HookID.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("hook_id"), "Missing hook_id", "A webhook action needs hook_id.")
		}
		if !m.Severity.IsNull() && !m.Severity.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root("severity"), "Unexpected severity", "severity is only for an alert action.")
		}
	case "alert":
		if !m.HookID.IsNull() && !m.HookID.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root("hook_id"), "Unexpected hook_id", "hook_id is only for a webhook action.")
		}
	}
}

// ModifyPlan settles severity, which Pulse empties for a webhook action and defaults to warning for an alert. It reads
// the configuration: a severity that is not configured follows the target (also when removed from the configuration),
// an unknown one stays unknown and a configured one is left alone.
func (r *stateActionResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || req.Config.Raw.IsNull() {
		return
	}
	var cfg, m stateActionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || !cfg.Severity.IsNull() || m.Target.IsUnknown() {
		return
	}
	sev := "warning"
	if m.Target.ValueString() == "webhook" {
		sev = ""
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("severity"), sev)...)
}

func (m *stateActionModel) input() client.StateActionInput {
	return client.StateActionInput{Name: m.Name.ValueString(), Enabled: m.Enabled.ValueBool(), Trigger: m.Trigger.ValueString(),
		HeldSeconds: m.HeldSeconds.ValueInt64(), Condition: m.Condition.ValueString(), Target: m.Target.ValueString(),
		HookID: m.HookID.ValueString(), Severity: m.Severity.ValueString(), IncludeValue: m.IncludeValue.ValueBool(),
		CooldownSeconds: m.CooldownSeconds.ValueInt64()}
}

// fill copies the server's action. Pulse trims the condition, so a configured value that only differs by surrounding
// whitespace (a heredoc ends with a newline) is kept as the user wrote it.
func (m *stateActionModel) fill(stateID string, a *client.StateAction, prior types.String) {
	m.ID = types.StringValue(stateID + "/" + a.ID)
	m.StateID = types.StringValue(stateID)
	m.ActionID = types.StringValue(a.ID)
	m.Name = types.StringValue(a.Name)
	m.Enabled = types.BoolValue(a.Enabled)
	m.Trigger = types.StringValue(a.Trigger)
	if a.HeldSeconds > 0 {
		m.HeldSeconds = types.Int64Value(a.HeldSeconds)
	} else {
		m.HeldSeconds = types.Int64Null()
	}
	m.Condition = types.StringValue(a.Condition)
	if !prior.IsNull() && !prior.IsUnknown() && strings.TrimSpace(prior.ValueString()) == a.Condition {
		m.Condition = prior
	}
	m.Target = types.StringValue(a.Target)
	m.HookID = optString(a.HookID)
	m.Severity = types.StringValue(a.Severity)
	m.IncludeValue = types.BoolValue(a.IncludeValue)
	m.CooldownSeconds = types.Int64Value(a.CooldownSeconds)
	m.HookMissing = types.BoolValue(a.HookMissing)
}

func (r *stateActionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan stateActionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	a, err := r.client.CreateStateAction(ctx, plan.StateID.ValueString(), plan.input())
	if err != nil {
		apiError(&resp.Diagnostics, "Cannot create state action", err)
		return
	}
	plan.fill(plan.StateID.ValueString(), a, plan.Condition)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *stateActionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state stateActionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	a, err := r.client.GetStateAction(ctx, state.StateID.ValueString(), state.ActionID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "Cannot read state action", err)
		return
	}
	state.fill(state.StateID.ValueString(), a, state.Condition)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *stateActionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state stateActionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	a, err := r.client.UpdateStateAction(ctx, state.StateID.ValueString(), state.ActionID.ValueString(), plan.input())
	if err != nil {
		apiError(&resp.Diagnostics, "Cannot update state action", err)
		return
	}
	plan.fill(state.StateID.ValueString(), a, plan.Condition)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *stateActionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state stateActionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteStateAction(ctx, state.StateID.ValueString(), state.ActionID.ValueString()); err != nil && !client.IsNotFound(err) {
		apiError(&resp.Diagnostics, "Cannot delete state action", err)
	}
}

func (r *stateActionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := splitID(req.ID, 2, "<state id>/<action id>")
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("state_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("action_id"), parts[1])...)
}
