package ovh

import (
	"context"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ovhtypes "github.com/ovh/terraform-provider-ovh/v2/ovh/types"
)

// roleDefaultsToData plans the role of a volume the configuration gives none,
// but only when volumes is set in the configuration.
//
// It is DATA, except for the volume the instance boots from when no other entry
// is given BOOT: the API keeps the stored BOOT role when an update leaves it out,
// so it stays BOOT in the plan.
// Planning DATA there would be a change the API ignores, and read as a different
// boot volume it would replace an instance that cannot be recreated.
//
// A schema Default cannot be used: the framework applies it to the elements of
// volumes taken from the state when the configuration leaves volumes out,
// turning a BOOT volume into DATA in the plan.
func roleDefaultsToData() planmodifier.String { return roleDefaultsToDataModifier{} }

type roleDefaultsToDataModifier struct{}

func (roleDefaultsToDataModifier) Description(context.Context) string {
	return "Defaults the role of a configured volume to DATA, or BOOT for the current boot volume"
}

func (m roleDefaultsToDataModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (roleDefaultsToDataModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}
	var volumes types.List
	if d := req.Config.GetAttribute(ctx, path.Root("volumes"), &volumes); d.HasError() || volumes.IsNull() {
		return
	}
	resp.PlanValue = types.StringValue(instanceVolumeRoleData)

	var id ovhtypes.TfStringValue
	if d := req.Config.GetAttribute(ctx, req.Path.ParentPath().AtName("id"), &id); d.HasError() || knownString(id) == "" {
		return
	}
	var stateVolumes types.List
	if d := req.State.GetAttribute(ctx, path.Root("volumes"), &stateVolumes); d.HasError() {
		return
	}
	// Another configured entry already holds BOOT: the boot moves there, and this
	// one is a data volume. Keeping it BOOT would send two BOOT roles.
	for _, ref := range volumesToAPI(volumes) {
		if ref.Role == instanceVolumeRoleBoot && ref.Id != id.ValueString() {
			return
		}
	}
	for _, boot := range bootVolumeIds(stateVolumes) {
		if boot == id.ValueString() {
			resp.PlanValue = types.StringValue(instanceVolumeRoleBoot)
		}
	}
}

// keepStateUnlessConfigured keeps the state value of an attribute the
// configuration leaves out, null included. UseStateForUnknown skips a null state,
// so a null image_id stays unknown once the framework has marked it.
func keepStateUnlessConfigured() planmodifier.String { return keepStateUnlessConfiguredModifier{} }

type keepStateUnlessConfiguredModifier struct{}

func (keepStateUnlessConfiguredModifier) Description(context.Context) string {
	return "Keeps the state value, null included, when the configuration leaves the attribute out"
}

func (m keepStateUnlessConfiguredModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (keepStateUnlessConfiguredModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || !req.ConfigValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

// instanceUpdatePlanned tells whether the plan changes a mutable attribute of the
// instance, or the instance is OUT_OF_SYNC.
//
// It differs from isUpdatePlanned on one point. Once any attribute differs from
// the state, the framework marks
// every computed attribute the configuration leaves out as unknown, and the plan
// modifiers then restore them one by one, in no fixed order. An unknown that
// comes from there is not a change the user asked for, so it does not count.
func instanceUpdatePlanned(state tfsdk.State, plan tfsdk.Plan, config tfsdk.Config) bool {
	var sm, pm, cm map[string]tftypes.Value
	if state.Raw.As(&sm) != nil || plan.Raw.As(&pm) != nil || config.Raw.As(&cm) != nil {
		return true
	}
	if s, ok := sm["resource_status"]; ok {
		var v string
		if s.As(&v) == nil && v == "OUT_OF_SYNC" {
			return true
		}
	}
	attrs := append(append(append([]string{}, instanceMutableAttrs.Strings...), instanceMutableAttrs.Lists...), instanceMutableAttrs.CustomStringLists...)
	for _, name := range attrs {
		p := pm[name]
		if !p.IsKnown() && cm[name].IsNull() {
			continue
		}
		if !p.Equal(sm[name]) {
			return true
		}
	}
	return false
}

// instanceKeepStateUnlessUpdate marks a computed instance attribute unknown when
// an update is planned, and keeps its state value otherwise.
func instanceKeepStateUnlessUpdate() planmodifier.String {
	return instanceKeepStateString{}
}

type instanceKeepStateString struct{}

func (instanceKeepStateString) Description(context.Context) string {
	return "Unknown when an update is planned, the state value otherwise"
}

func (m instanceKeepStateString) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (instanceKeepStateString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		return
	}
	if instanceUpdatePlanned(req.State, req.Plan, req.Config) {
		resp.PlanValue = types.StringUnknown()
		return
	}
	resp.PlanValue = req.StateValue
}

// instanceKeepStateObject is instanceKeepStateUnlessUpdate for an object.
func instanceKeepStateObject() planmodifier.Object { return instanceKeepStateObjectModifier{} }

type instanceKeepStateObjectModifier struct{}

func (instanceKeepStateObjectModifier) Description(context.Context) string {
	return "Unknown when an update is planned, the state value otherwise"
}

func (m instanceKeepStateObjectModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (instanceKeepStateObjectModifier) PlanModifyObject(ctx context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		return
	}
	if instanceUpdatePlanned(req.State, req.Plan, req.Config) {
		resp.PlanValue = types.ObjectUnknown(req.StateValue.AttributeTypes(ctx))
		return
	}
	resp.PlanValue = req.StateValue
}
