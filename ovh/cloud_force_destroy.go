package ovh

import (
	"bytes"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// cloudForceDestroyQuery is the only place that sends force=true: without it, the API answers 409 while the resource is
// used, and what uses it can be managed in another state.
func cloudForceDestroyQuery(forceDestroy types.Bool) string {
	if forceDestroy.ValueBool() {
		return "?force=true"
	}
	return ""
}

// cloudForceDestroyAttribute has no default value: one would plan an update of every resource already in a state.
// effect completes "Whether a destroy or a replacement of the resource also ...".
func cloudForceDestroyAttribute(effect string) schema.BoolAttribute {
	description := "Whether a destroy or a replacement of the resource also " + effect +
		", even when they are not managed by this configuration. When unset or false, the destroy fails while they exist. " +
		"Apply the change before the destroy: the value in the state is the one used."
	return schema.BoolAttribute{
		Optional:            true,
		Description:         description,
		MarkdownDescription: description,
	}
}

// onlyForceDestroyChanged tells that an update has nothing to send: force_destroy is not an API field.
func onlyForceDestroyChanged(planned, prior types.Bool, plannedPayload, priorPayload any) bool {
	if planned.Equal(prior) {
		return false
	}
	plannedBody, err := json.Marshal(plannedPayload)
	if err != nil {
		return false
	}
	priorBody, err := json.Marshal(priorPayload)
	return err == nil && bytes.Equal(plannedBody, priorBody)
}
