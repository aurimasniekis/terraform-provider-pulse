package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aurimasniekis/terraform-provider-pulse/internal/client"
)

func init() { registerDataSource(NewStateDataSource) }

var _ datasource.DataSourceWithConfigValidators = (*stateDataSource)(nil)

type stateDataSource struct{ baseDataSource }

// NewStateDataSource returns the pulse_state data source.
func NewStateDataSource() datasource.DataSource { return &stateDataSource{} }

type stateDataModel struct {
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
	Active          types.Bool           `tfsdk:"active"`
	CurrentValue    jsontypes.Normalized `tfsdk:"current_value"`
	Since           types.String         `tfsdk:"since"`
	ChangedAt       types.String         `tfsdk:"changed_at"`
	ExpiresAt       types.String         `tfsdk:"expires_at"`
	Matched         types.Int64          `tfsdk:"matched"`
	Errors          types.Int64          `tfsdk:"errors"`
	LastError       types.String         `tfsdk:"last_error"`
	Revision        types.Int64          `tfsdk:"revision"`
	WindowStatus    types.List           `tfsdk:"window_status"`
}

var stateWindowStatusAttrTypes = map[string]attr.Type{
	"name": types.StringType, "duration_seconds": types.Int64Type, "count": types.Int64Type, "sum": types.Float64Type,
	"min": types.Float64Type, "max": types.Float64Type, "avg": types.Float64Type, "distinct": types.Int64Type,
	"partial": types.BoolType, "overflow": types.Int64Type, "complete_from": types.StringType,
}

func (d *stateDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_state"
}

func (d *stateDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name"))}
}

func (d *stateDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: desc, Computed: true}
	}
	num := func(desc string) schema.Int64Attribute {
		return schema.Int64Attribute{MarkdownDescription: desc, Computed: true}
	}
	flag := func(desc string) schema.BoolAttribute {
		return schema.BoolAttribute{MarkdownDescription: desc, Computed: true}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a state by ID or name and returns its definition and its current value, for example to " +
			"hand the read URL to another tool. Reading needs an administrator, operator, auditor or viewer token.",
		Attributes: map[string]schema.Attribute{
			"id":               schema.StringAttribute{MarkdownDescription: "State ID. Set exactly one of `id` and `name`.", Optional: true, Computed: true},
			"name":             schema.StringAttribute{MarkdownDescription: "State name.", Optional: true, Computed: true},
			"description":      str("Description."),
			"filters":          schema.ListAttribute{MarkdownDescription: "Subject filters.", ElementType: types.StringType, Computed: true},
			"set":              str("Set expression."),
			"clear":            str("Clear expression."),
			"value":            str("Value expression."),
			"initial":          schema.StringAttribute{MarkdownDescription: "Value reported while cleared (JSON).", Computed: true, CustomType: jsontypes.NormalizedType{}},
			"ttl_seconds":      num("Seconds after which a set state clears itself; 0 for never."),
			"visibility":       str("`protected` or `public`."),
			"public_times":     flag("Whether public responses include timestamps."),
			"change_events":    flag("Whether changes are published as `evt.pulse.state.changed.<name>` events."),
			"backfill":         str("`last`, `replay` or `none`."),
			"backfill_seconds": num("Replay range of a `replay` backfill; 0 for the default."),
			"enabled":          flag("Whether the state is evaluated."),
			"read_path":        str("The read path, `/api/v1/states/<name>`."),
			"active":           flag("Whether the state is currently set."),
			"current_value":    schema.StringAttribute{MarkdownDescription: "The current value as JSON (the initial value while cleared).", Computed: true, CustomType: jsontypes.NormalizedType{}},
			"since":            str("When the state last became set or cleared (RFC 3339); empty when never."),
			"changed_at":       str("When the value last changed (RFC 3339); empty when never."),
			"expires_at":       str("When a set state clears itself (RFC 3339); empty without a TTL or while cleared."),
			"matched":          num("Events evaluated."),
			"errors":           num("Evaluation errors."),
			"last_error":       str("The last evaluation error (never payload contents); empty when none."),
			"revision":         num("Grows with every committed change of `active` or the value."),
			"window": schema.ListNestedAttribute{MarkdownDescription: "The state's windows.", Computed: true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"name": str("Window name."), "duration_seconds": num("Window length."),
					"where": str("Filter expression."), "value": str("Number expression."), "key": str("Distinct key expression."),
				}}},
			"window_status": schema.ListNestedAttribute{MarkdownDescription: "The live aggregate of each window.", Computed: true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"name": str("Window name."), "duration_seconds": num("Window length."), "count": num("Events in the window."),
					"sum":           schema.Float64Attribute{MarkdownDescription: "Sum of the window's number expression.", Computed: true},
					"min":           schema.Float64Attribute{MarkdownDescription: "Minimum; null when empty.", Computed: true},
					"max":           schema.Float64Attribute{MarkdownDescription: "Maximum; null when empty.", Computed: true},
					"avg":           schema.Float64Attribute{MarkdownDescription: "Average; null when empty.", Computed: true},
					"distinct":      num("Distinct keys seen."),
					"partial":       flag("The window does not cover its whole duration yet or history was discarded."),
					"overflow":      num("Distinct keys evicted at the cap."),
					"complete_from": str("From when the window is complete (RFC 3339); empty when it is complete or a backfill is pending."),
				}}},
		},
	}
}

func stateTime(t time.Time) types.String {
	if t.IsZero() || t.Year() <= 1 {
		return types.StringValue("")
	}
	return types.StringValue(t.UTC().Format(time.RFC3339))
}

func optFloat(f *float64) types.Float64 {
	if f == nil {
		return types.Float64Null()
	}
	return types.Float64Value(*f)
}

func (d *stateDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg stateDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var s *client.State
	var err error
	if !cfg.ID.IsNull() {
		s, err = d.client.GetState(ctx, cfg.ID.ValueString())
	} else {
		s, err = d.client.FindState(ctx, cfg.Name.ValueString())
	}
	if err != nil {
		apiError(&resp.Diagnostics, "Cannot read state", err)
		return
	}
	var rm stateModel
	rm.fill(s)
	m := stateDataModel{ID: rm.ID, Name: rm.Name, Description: rm.Description, Filters: rm.Filters, Set: rm.Set, Clear: rm.Clear,
		Value: rm.Value, Initial: rm.Initial, TTLSeconds: rm.TTLSeconds, Visibility: rm.Visibility, PublicTimes: rm.PublicTimes,
		ChangeEvents: rm.ChangeEvents, Backfill: rm.Backfill, BackfillSeconds: rm.BackfillSeconds, Enabled: rm.Enabled,
		Windows: rm.Windows, ReadPath: rm.ReadPath}
	cur := s.Current
	m.Active = types.BoolValue(cur.Active)
	cv := string(cur.Value)
	if cv == "" {
		cv = "null"
	}
	m.CurrentValue = jsontypes.NewNormalizedValue(cv)
	m.Since, m.ChangedAt, m.ExpiresAt = stateTime(cur.Since), stateTime(cur.ChangedAt), stateTime(cur.ExpiresAt)
	m.Matched, m.Errors, m.Revision = types.Int64Value(cur.Matched), types.Int64Value(cur.Errors), types.Int64Value(cur.Revision)
	m.LastError = types.StringValue(cur.LastError)
	infos := make([]attr.Value, 0, len(s.WindowStatus))
	for _, w := range s.WindowStatus {
		infos = append(infos, types.ObjectValueMust(stateWindowStatusAttrTypes, map[string]attr.Value{
			"name": types.StringValue(w.Name), "duration_seconds": types.Int64Value(w.DurationSeconds), "count": types.Int64Value(w.Count),
			"sum": types.Float64Value(w.Sum), "min": optFloat(w.Min), "max": optFloat(w.Max), "avg": optFloat(w.Avg),
			"distinct": types.Int64Value(w.Distinct), "partial": types.BoolValue(w.Partial), "overflow": types.Int64Value(w.Overflow),
			"complete_from": stateTime(w.CompleteFrom),
		}))
	}
	m.WindowStatus = types.ListValueMust(types.ObjectType{AttrTypes: stateWindowStatusAttrTypes}, infos)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
