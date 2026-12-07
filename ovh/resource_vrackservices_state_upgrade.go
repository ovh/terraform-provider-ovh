package ovh

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// vrackServicesSchemaVersion is the version of the ovh_vrackservices state layout:
//   - 0: each subnet holds its service range and its service endpoints
//   - 1: the service ranges are listed in services.service_range, each one linked to its subnet
//     by subnet_cidr and holding the service endpoints
const vrackServicesSchemaVersion = 1

var _ resource.ResourceWithUpgradeState = (*vrackServicesResource)(nil)

func (r *vrackServicesResource) UpgradeState(_ context.Context) map[int64]resource.StateUpgrader {
	return map[int64]resource.StateUpgrader{
		0: {StateUpgrader: upgradeVrackServicesStateV0},
	}
}

// upgradeVrackServicesStateV0 upgrades a state from version 0 to version 1:
//   - the service ranges move from the subnets to services.service_range
//   - the attributes that left the schema are dropped
//   - the attributes added by version 1 stay null, the next refresh reads them from the API
func upgradeVrackServicesStateV0(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
	const summary = "Unable to upgrade the vRack Services state"

	if req.RawState == nil || req.RawState.JSON == nil {
		resp.Diagnostics.AddError(summary, "The prior state is not available in JSON.")
		return
	}

	upgraded, err := moveVrackServicesStateServiceRanges(req.RawState.JSON)
	if err != nil {
		resp.Diagnostics.AddError(summary, err.Error())
		return
	}

	rawState := tfprotov6.RawState{JSON: upgraded}
	state, err := rawState.UnmarshalWithOpts(
		resp.State.Schema.Type().TerraformType(ctx),
		tfprotov6.UnmarshalOpts{ValueFromJSONOpts: tftypes.ValueFromJSONOpts{IgnoreUndefinedAttributes: true}},
	)
	if err != nil {
		resp.Diagnostics.AddError(summary, err.Error())
		return
	}

	resp.State.Raw = state
}

// moveVrackServicesStateServiceRanges moves the service ranges of a JSON state out of the subnets,
// in target_spec and in current_state.
func moveVrackServicesStateServiceRanges(rawState []byte) ([]byte, error) {
	// Numbers are kept as written, not converted to float64
	decoder := json.NewDecoder(bytes.NewReader(rawState))
	decoder.UseNumber()

	var state map[string]any
	if err := decoder.Decode(&state); err != nil {
		return nil, err
	}

	for _, attribute := range []string{"target_spec", "current_state"} {
		spec, ok := state[attribute].(map[string]any)
		if !ok {
			continue
		}

		subnets, _ := spec["subnets"].([]any)
		serviceRanges := make([]any, 0, len(subnets))
		for _, subnet := range subnets {
			subnetAttributes, _ := subnet.(map[string]any)
			serviceRange, ok := subnetAttributes["service_range"].(map[string]any)
			if !ok {
				continue
			}

			serviceRange["subnet_cidr"] = subnetAttributes["cidr"]
			serviceRange["service_endpoints"] = subnetAttributes["service_endpoints"]
			serviceRanges = append(serviceRanges, serviceRange)
		}

		if len(serviceRanges) > 0 {
			spec["services"] = map[string]any{"service_range": serviceRanges}
		}
	}

	return json.Marshal(state)
}
