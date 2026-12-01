package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aurimasniekis/terraform-provider-pulse/internal/client"
)

func init() { registerResource(NewStateResource) }

// Limits the server enforces (internal/states in pulsed); mirrored here for plan-time errors.
var (
	stateNameRE       = regexp.MustCompile(`^[a-z0-9_-]+(\.[a-z0-9_-]+){0,3}$`)
	stateWindowNameRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	stateTokenRE      = regexp.MustCompile(`^[a-z0-9_-]+$`)
)

const (
	stateMaxNameBytes    = 128
	stateMaxFilters      = 8
	stateMaxExprBytes    = 2048
	stateMaxInitialBytes = 4096
	stateMaxWindows      = 4
	stateMinTTL          = 10
	stateMaxTTL          = 30 * 24 * 3600
	stateMinWindowSecs   = 60
	stateMaxWindowSecs   = 7 * 24 * 3600
	stateMinBackfillSec  = 60
	stateMaxBackfillSec  = 7 * 24 * 3600
)

var (
	_ resource.ResourceWithImportState    = (*stateResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*stateResource)(nil)
	_ resource.ResourceWithValidateConfig = (*stateResource)(nil)
)

type stateResource struct{ baseResource }

// NewStateResource returns the pulse_state resource.
func NewStateResource() resource.Resource { return &stateResource{} }

type stateModel struct {
	ID              types.String         `tfsdk:"id"`
	Name            types.String         `tfsdk:"name"`
	Description     types.String         `tfsdk:"description"`
	Filters         types.List           `tfsdk:"filters"`
	Set             types.String         `tfsdk:"set"`
	Clear           types.String         `tfsdk:"clear"`
	Value           types.String         `tfsdk:"value"`
	Initial         jsontypes.Normalized `tfsdk:"initial"`
	TTLSeconds      types.Int64          `tfsdk:"ttl_seconds"`
	Visibility      types.String         `tfsdk:"visibility"`
	PublicTimes     types.Bool           `tfsdk:"public_times"`
	ChangeEvents    types.Bool           `tfsdk:"change_events"`
	Backfill        types.String         `tfsdk:"backfill"`
	BackfillSeconds types.Int64          `tfsdk:"backfill_seconds"`
	Enabled         types.Bool           `tfsdk:"enabled"`
	Windows         types.List           `tfsdk:"window"`
	ReadPath        types.String         `tfsdk:"read_path"`
}

type stateWindowModel struct {
	Name            types.String `tfsdk:"name"`
	DurationSeconds types.Int64  `tfsdk:"duration_seconds"`
	Where           types.String `tfsdk:"where"`
	Value           types.String `tfsdk:"value"`
	Key             types.String `tfsdk:"key"`
}

var stateWindowAttrTypes = map[string]attr.Type{
	"name": types.StringType, "duration_seconds": types.Int64Type,
	"where": types.StringType, "value": types.StringType, "key": types.StringType,
}

var stateWindowObjectType = types.ObjectType{AttrTypes: stateWindowAttrTypes}

func (r *stateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_state"
}

func (r *stateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A state: a named value that Pulse keeps up to date from the events matching its filters, readable " +
			"over HTTP at `/api/v1/states/<name>` (needs pulsed 0.1.9 or later).\n\n" +
			"The expressions (`set`, `clear`, `value` and the window expressions) are expr-lang programs that Pulse compiles " +
			"when the state is saved; the provider does not parse them, so a syntax error appears at apply time as a 422.\n\n" +
			"**A public state is an exposure decision**: with `visibility = \"public\"` anyone on the internet can read its " +
			"value without a token (the server must allow public states with `PULSE_STATES_PUBLIC=true`). Copy only the fields " +
			"you want to show in `value`, never the whole `payload`. Making a state public, editing one that stays " +
			"public, or changing a public state back to protected needs a recent authentication on the server side; a personal access token counts as one.\n\n" +
			"Unless `change_events` is `false`, every change is also published as a stored event " +
			"`evt.pulse.state.changed.<name>`, which every client or token whose `subscribe` grants cover that subject can " +
			"read, whatever the state's visibility.\n\n" +
			"Destroying the resource deletes the state and its value. Import with the state ID or name.",
		Attributes: map[string]schema.Attribute{
			"id": idAttribute("State ID."),
			"name": schema.StringAttribute{MarkdownDescription: "The state's name: 1 to 4 dot-separated tokens of lowercase letters, " +
				"digits, `_` and `-`, at most 128 bytes, not `pulse` and not starting with `pulse.`. It is part of the read URL; " +
				"changing it renames the state in place (the URL changes, the value is kept).", Required: true,
				Validators: []validator.String{stateNameValidator{}}},
			"description": schema.StringAttribute{MarkdownDescription: "Description (at most 512 bytes).", Optional: true, Computed: true,
				Default: stringdefault.StaticString(""), Validators: []validator.String{stringvalidator.LengthAtMost(512)}},
			"filters": schema.ListAttribute{MarkdownDescription: "One to eight subject filters under `evt.` (`*` matches one token, " +
				"a final `>` the rest), for example `[\"evt.car.driving.*\"]`. A filter inside `evt.pulse.state.>` is refused. " +
				"Order is kept.", ElementType: types.StringType, Required: true,
				Validators: []validator.List{listvalidator.SizeBetween(1, stateMaxFilters), listvalidator.UniqueValues(),
					listvalidator.ValueStringsAre(stateFilterValidator{})}},
			"set": schema.StringAttribute{MarkdownDescription: "Boolean expression: when true for an event, the state becomes (or stays) " +
				"set. Default `true`, which suits states that simply follow the last event or an aggregate.", Optional: true,
				Computed: true, Default: stringdefault.StaticString("true"),
				Validators: []validator.String{stringvalidator.LengthAtLeast(1), stringvalidator.LengthAtMost(stateMaxExprBytes)}},
			"clear": schema.StringAttribute{MarkdownDescription: "Boolean expression: when true the state becomes cleared and reports " +
				"`initial`. Wins over `set`. Empty: events never clear it (only `ttl_seconds` or a reset does).", Optional: true,
				Computed: true, Default: stringdefault.StaticString(""), Validators: []validator.String{stringvalidator.LengthAtMost(stateMaxExprBytes)}},
			"value": schema.StringAttribute{MarkdownDescription: "Expression for the value while the state is set (any JSON value). " +
				"Empty: `null`. Keep it to chosen fields, especially for public states.", Optional: true, Computed: true,
				Default: stringdefault.StaticString(""), Validators: []validator.String{stringvalidator.LengthAtMost(stateMaxExprBytes)}},
			"initial": schema.StringAttribute{MarkdownDescription: "The value reported while the state is cleared or was never set, as a " +
				"JSON string (use `jsonencode()`), at most 4 KiB. Default `null`. Compared as JSON, so formatting and key order " +
				"do not matter.", Optional: true, Computed: true, CustomType: jsontypes.NormalizedType{},
				Default: stringdefault.StaticString("null"), PlanModifiers: []planmodifier.String{keepEquivalentJSON{}}},
			"ttl_seconds": schema.Int64Attribute{MarkdownDescription: "A set state clears itself this long after the last event that " +
				"set it: 0 (never) or 10 to 2592000 (30 days).", Optional: true, Computed: true, Default: int64default.StaticInt64(0),
				Validators: []validator.Int64{int64validator.Any(int64validator.OneOf(0),
					int64validator.Between(stateMinTTL, stateMaxTTL))}},
			"visibility": schema.StringAttribute{MarkdownDescription: "`protected` (default): reading needs a token with a `state` grant. " +
				"`public`: anyone can read the value; needs `PULSE_STATES_PUBLIC=true` on the server.", Optional: true, Computed: true,
				Default: stringdefault.StaticString("protected"), Validators: []validator.String{stringvalidator.OneOf("protected", "public")}},
			"public_times": schema.BoolAttribute{MarkdownDescription: "Public responses include `since`, `changed_at` and `expires_at`. " +
				"Default `false`.", Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
			"change_events": schema.BoolAttribute{MarkdownDescription: "Publish every change as a stored event " +
				"`evt.pulse.state.changed.<name>` in the EVENTS stream. Default `true`. Set `false` for a protected state whose value " +
				"must stay behind its `state` grant: those events are readable by every `subscribe` grant covering the subject.",
				Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"backfill": schema.StringAttribute{MarkdownDescription: "How history seeds the value on create and when filters or rules change: " +
				"`last` (default, the newest event per matching subject), `replay` (replays a time range, which a counter needs) or " +
				"`none`. Windows are always rebuilt from the stream.", Optional: true, Computed: true,
				Default: stringdefault.StaticString("last"), Validators: []validator.String{stringvalidator.OneOf("last", "replay", "none")}},
			"backfill_seconds": schema.Int64Attribute{MarkdownDescription: "With `backfill = \"replay\"`: how far back to replay, 60 to " +
				"604800 (7 days). 0 (default): the longest window, or 24 hours without windows. Must be 0 for the other modes.",
				Optional: true, Computed: true, Default: int64default.StaticInt64(0),
				Validators: []validator.Int64{int64validator.Any(int64validator.OneOf(0),
					int64validator.Between(stateMinBackfillSec, stateMaxBackfillSec))}},
			"enabled": schema.BoolAttribute{MarkdownDescription: "Evaluate the state. A disabled state ignores events and keeps its value. " +
				"Default `true`.", Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"read_path": schema.StringAttribute{MarkdownDescription: "The read path on the public listener, " +
				"`/api/v1/states/<name>`.", Computed: true},
		},
		Blocks: map[string]schema.Block{
			"window": schema.ListNestedBlock{
				MarkdownDescription: "A sliding aggregate over the matching events that the expressions read as " +
					"`window.<name>.count`, `.sum`, `.min`, `.max`, `.avg` and `.distinct`. Up to four per state, in order. " +
					"Reordering windows is a plan difference but does not rebuild them: Pulse matches windows by name.",
				Validators: []validator.List{listvalidator.SizeAtMost(stateMaxWindows), stateWindowNamesUnique{}},
				NestedObject: schema.NestedBlockObject{Attributes: map[string]schema.Attribute{
					"name": schema.StringAttribute{MarkdownDescription: "Window name, unique in the state: a lowercase letter, then up to 31 " +
						"of `a-z`, `0-9` and `_`.", Required: true,
						Validators: []validator.String{stringvalidator.RegexMatches(stateWindowNameRE,
							"must start with a lowercase letter, then up to 31 of a-z, 0-9, '_'")}},
					"duration_seconds": schema.Int64Attribute{MarkdownDescription: "Window length: a multiple of 60 from 60 to 604800 (7 days).",
						Required: true, Validators: []validator.Int64{int64validator.Between(stateMinWindowSecs, stateMaxWindowSecs),
							multipleOf60{}}},
					"where": schema.StringAttribute{MarkdownDescription: "Boolean expression: only events for which it is true are added. " +
						"Empty: all matching events.", Optional: true, Computed: true, Default: stringdefault.StaticString(""),
						Validators: []validator.String{stringvalidator.LengthAtMost(stateMaxExprBytes)}},
					"value": schema.StringAttribute{MarkdownDescription: "Number expression added to the window's `sum`, `min`, `max` and " +
						"`avg`. Empty: only `count` is meaningful.", Optional: true, Computed: true,
						Default: stringdefault.StaticString(""), Validators: []validator.String{stringvalidator.LengthAtMost(stateMaxExprBytes)}},
					"key": schema.StringAttribute{MarkdownDescription: "String expression whose distinct values are counted in `distinct`. " +
						"Empty: no distinct count.", Optional: true, Computed: true, Default: stringdefault.StaticString(""),
						Validators: []validator.String{stringvalidator.LengthAtMost(stateMaxExprBytes)}},
				}},
			},
		},
	}
}

// ValidateConfig checks the rules that span attributes.
func (r *stateResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var backfill types.String
	var seconds types.Int64
	var initial jsontypes.Normalized
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("backfill"), &backfill)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("backfill_seconds"), &seconds)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("initial"), &initial)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !backfill.IsUnknown() && !seconds.IsUnknown() && !seconds.IsNull() && seconds.ValueInt64() != 0 &&
		(backfill.IsNull() || backfill.ValueString() != "replay") {
		resp.Diagnostics.AddAttributeError(path.Root("backfill_seconds"), "backfill_seconds needs backfill = \"replay\"",
			"backfill_seconds is the range of a replay backfill; leave it 0 for the other modes.")
	}
	if !initial.IsUnknown() && !initial.IsNull() {
		// The size is measured compacted, so indentation and other whitespace do not count against the limit.
		var compacted bytes.Buffer
		if err := json.Compact(&compacted, []byte(initial.ValueString())); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("initial"), "initial is not valid JSON", err.Error())
		} else if compacted.Len() > stateMaxInitialBytes {
			resp.Diagnostics.AddAttributeError(path.Root("initial"), "initial is too large", "At most 4 KiB of JSON.")
		}
	}
}

// ModifyPlan keeps read_path in step with the name.
func (r *stateResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var name types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("name"), &name)...)
	if resp.Diagnostics.HasError() || name.IsUnknown() || name.IsNull() {
		return
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("read_path"), stateReadPath(name.ValueString()))...)
}

func stateReadPath(name string) string { return "/api/v1/states/" + name }

func stateWindowsList(ws []client.StateWindow) types.List {
	vals := make([]attr.Value, 0, len(ws))
	for _, w := range ws {
		vals = append(vals, types.ObjectValueMust(stateWindowAttrTypes, map[string]attr.Value{
			"name": types.StringValue(w.Name), "duration_seconds": types.Int64Value(w.DurationSeconds),
			"where": types.StringValue(w.Where), "value": types.StringValue(w.Value), "key": types.StringValue(w.Key),
		}))
	}
	return types.ListValueMust(stateWindowObjectType, vals)
}

func (m *stateModel) fill(s *client.State) {
	m.ID = types.StringValue(s.ID)
	m.Name = types.StringValue(s.Name)
	m.Description = types.StringValue(s.Description)
	m.Filters = listOf(s.Filters)
	m.Set = types.StringValue(s.Set)
	m.Clear = types.StringValue(s.Clear)
	m.Value = types.StringValue(s.Value)
	initial := string(s.Initial)
	if strings.TrimSpace(initial) == "" {
		initial = "null"
	}
	m.Initial = jsontypes.NewNormalizedValue(initial)
	m.TTLSeconds = types.Int64Value(s.TTLSeconds)
	m.Visibility = types.StringValue(s.Visibility)
	m.PublicTimes = types.BoolValue(s.PublicTimes)
	m.ChangeEvents = types.BoolValue(s.ChangeEvents)
	m.Backfill = types.StringValue(s.Backfill)
	m.BackfillSeconds = types.Int64Value(s.BackfillSeconds)
	m.Enabled = types.BoolValue(s.Enabled)
	m.Windows = stateWindowsList(s.Windows)
	m.ReadPath = types.StringValue(stateReadPath(s.Name))
}

// input builds the API body from the plan.
func (m *stateModel) input(ctx context.Context, diags *diag.Diagnostics) client.StateInput {
	in := client.StateInput{
		Name: m.Name.ValueString(), Description: m.Description.ValueString(), Filters: stringsOf(ctx, m.Filters, diags),
		Set: m.Set.ValueString(), Clear: m.Clear.ValueString(), Value: m.Value.ValueString(),
		Initial: json.RawMessage(m.Initial.ValueString()), TTLSeconds: m.TTLSeconds.ValueInt64(),
		Visibility: m.Visibility.ValueString(), PublicTimes: m.PublicTimes.ValueBool(), ChangeEvents: m.ChangeEvents.ValueBool(),
		Backfill: m.Backfill.ValueString(), BackfillSeconds: m.BackfillSeconds.ValueInt64(), Enabled: m.Enabled.ValueBool(),
		Windows: []client.StateWindow{},
	}
	if m.Initial.IsNull() || m.Initial.IsUnknown() || m.Initial.ValueString() == "" {
		in.Initial = json.RawMessage("null")
	}
	var ws []stateWindowModel
	if !m.Windows.IsNull() && !m.Windows.IsUnknown() {
		diags.Append(m.Windows.ElementsAs(ctx, &ws, false)...)
	}
	for _, w := range ws {
		in.Windows = append(in.Windows, client.StateWindow{Name: w.Name.ValueString(), DurationSeconds: w.DurationSeconds.ValueInt64(),
			Where: w.Where.ValueString(), Value: w.Value.ValueString(), Key: w.Key.ValueString()})
	}
	return in
}

func (r *stateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan stateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := plan.input(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := r.client.CreateState(ctx, in)
	if err != nil {
		apiError(&resp.Diagnostics, "Cannot create state", err)
		return
	}
	plan.fill(s)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *stateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state stateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := r.client.GetState(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "Cannot read state", err)
		return
	}
	state.fill(s)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *stateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state stateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := plan.input(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	cur, err := r.client.GetState(ctx, id)
	if err != nil {
		apiError(&resp.Diagnostics, "Cannot read state", err)
		return
	}
	s, err := r.client.UpdateState(ctx, id, cur.Version, in)
	if err != nil {
		apiError(&resp.Diagnostics, "Cannot update state", err)
		return
	}
	plan.fill(s)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *stateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state stateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, name := state.ID.ValueString(), state.Name.ValueString()
	// The server checks the confirmation against the stored name, which may have been renamed out of band.
	if cur, err := r.client.GetState(ctx, id); err == nil {
		name = cur.Name
	} else if client.IsNotFound(err) {
		return
	}
	if err := r.client.DeleteState(ctx, id, name); err != nil && !client.IsNotFound(err) {
		apiError(&resp.Diagnostics, "Cannot delete state", err)
	}
}

func (r *stateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	s, err := r.client.GetState(ctx, req.ID)
	if client.IsNotFound(err) || client.HasStatus(err, http.StatusUnprocessableEntity) {
		s, err = r.client.FindState(ctx, req.ID)
	}
	if err != nil {
		apiError(&resp.Diagnostics, "Cannot import state "+req.ID, err)
		return
	}
	var m stateModel
	m.fill(s)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// keepEquivalentJSON keeps the prior state's JSON text when the planned one is the same JSON written differently
// (whitespace, key order), so formatting alone never plans a change.
type keepEquivalentJSON struct{}

func (keepEquivalentJSON) Description(context.Context) string {
	return "Keeps the stored JSON text when the configured JSON is equivalent."
}
func (m keepEquivalentJSON) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}
func (keepEquivalentJSON) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.PlanValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}
	eq, diags := jsontypes.NewNormalizedValue(req.PlanValue.ValueString()).StringSemanticEquals(ctx, jsontypes.NewNormalizedValue(req.StateValue.ValueString()))
	if !diags.HasError() && eq {
		resp.PlanValue = req.StateValue
	}
}

// Validators.

// validateStateFilter mirrors the server's subject filter rules for states.
func validateStateFilter(f string) error {
	if f != "evt.>" {
		if !strings.HasPrefix(f, "evt.") {
			return fmt.Errorf("a filter must start with \"evt.\"")
		}
		toks := strings.Split(f, ".")
		for i, t := range toks {
			if (t != ">" || i != len(toks)-1) && t != "*" && !stateTokenRE.MatchString(t) {
				return fmt.Errorf("bad token %q: use a-z, 0-9, '_', '-', '*', or a final '>'", t)
			}
		}
	}
	if f == "evt.pulse.state" || strings.HasPrefix(f, "evt.pulse.state.") {
		return fmt.Errorf("filters inside evt.pulse.state.> are refused: that subject carries state change events")
	}
	return nil
}

type stateFilterValidator struct{}

func (stateFilterValidator) Description(context.Context) string {
	return "a subject filter under evt., not inside evt.pulse.state.>"
}
func (v stateFilterValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}
func (stateFilterValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if err := validateStateFilter(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid state filter", err.Error())
	}
}

type stateNameValidator struct{}

func (stateNameValidator) Description(context.Context) string {
	return "1 to 4 dot-separated tokens of a-z, 0-9, '_', '-'; not pulse or pulse.*"
}
func (v stateNameValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}
func (stateNameValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	n := req.ConfigValue.ValueString()
	switch {
	case len(n) > stateMaxNameBytes || !stateNameRE.MatchString(n):
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid state name",
			"A name is 1 to 4 dot-separated tokens of lowercase letters, digits, '_' and '-', at most 128 bytes.")
	case n == "pulse" || strings.HasPrefix(n, "pulse."):
		resp.Diagnostics.AddAttributeError(req.Path, "Reserved state name", "The name pulse and names starting with \"pulse.\" are reserved.")
	}
}

type multipleOf60 struct{}

func (multipleOf60) Description(context.Context) string               { return "a multiple of 60" }
func (v multipleOf60) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }
func (multipleOf60) ValidateInt64(_ context.Context, req validator.Int64Request, resp *validator.Int64Response) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if req.ConfigValue.ValueInt64()%60 != 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid window duration", "duration_seconds must be a multiple of 60.")
	}
}

type stateWindowNamesUnique struct{}

func (stateWindowNamesUnique) Description(context.Context) string { return "window names are unique" }
func (v stateWindowNamesUnique) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}
func (stateWindowNamesUnique) ValidateList(ctx context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var ws []stateWindowModel
	resp.Diagnostics.Append(req.ConfigValue.ElementsAs(ctx, &ws, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	seen := map[string]bool{}
	for i, w := range ws {
		if w.Name.IsNull() || w.Name.IsUnknown() {
			continue
		}
		if seen[w.Name.ValueString()] {
			resp.Diagnostics.AddAttributeError(req.Path.AtListIndex(i).AtName("name"), "Duplicate window name",
				fmt.Sprintf("The window %q is defined twice; window names are unique within a state.", w.Name.ValueString()))
		}
		seen[w.Name.ValueString()] = true
	}
}
