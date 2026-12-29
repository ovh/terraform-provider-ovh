package ovh

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	ovhtypes "github.com/ovh/terraform-provider-ovh/v2/ovh/types"
)

// Terraform plans the new key again without prior state on replacement.
// Require an explicit choice before the API default can downgrade an HSM key.
func requireOkmsReplacementLevel(diags *diag.Diagnostics) {
	diags.AddAttributeError(path.Root("protection_level"), "Explicit protection level required",
		`Replacing an HSM key without a protection level would default to SOFTWARE. Set protection_level to "HSM" to keep hardware protection or "SOFTWARE" to change it.`)
}

func (r *okmsServiceKeyResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var state, config OkmsServiceKeyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || state.ProtectionLevel.ValueString() != "HSM" {
		return
	}
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Only configured changes to optional creation parameters require replacement.
	replacement := !config.OkmsId.Equal(state.OkmsId) || !config.Type.Equal(state.Type) ||
		!config.Operations.Equal(state.Operations) ||
		(!config.Size.IsNull() && !config.Size.Equal(state.Size)) ||
		(!config.Curve.IsNull() && !config.Curve.Equal(state.Curve)) ||
		(!config.Context.IsNull() && !config.Context.Equal(state.Context))
	if config.ProtectionLevel.IsUnknown() || (config.ProtectionLevel.IsNull() && replacement) {
		requireOkmsReplacementLevel(&resp.Diagnostics)
	}
}

func (r *okmsServiceKeyJwkResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var config OkmsServiceKeyJwkResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !req.State.Raw.IsNull() {
		if config.ProtectionLevel.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root("protection_level"), "Unknown protection level",
				"Resolve the protection level before replacing an imported key.")
			return
		}
		if config.ProtectionLevel.IsNull() {
			var state, plan OkmsServiceKeyJwkResourceModel
			resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
			resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
			if resp.Diagnostics.HasError() {
				return
			}
			// Compare planned keys so the computed kid is preserved on an in-place update.
			if state.ProtectionLevel.ValueString() == "HSM" && (!config.OkmsId.Equal(state.OkmsId) ||
				!plan.Keys.Equal(state.Keys) || (!config.Context.IsNull() && !config.Context.Equal(state.Context))) {
				requireOkmsReplacementLevel(&resp.Diagnostics)
			}
		}
	}

	if config.ProtectionLevel.ValueString() != "HSM" {
		return
	}
	validateOkmsPublicJWK(config.Keys, !req.State.Raw.IsNull(), &resp.Diagnostics)
}

func validateOkmsPublicJWK(keys ovhtypes.TfListNestedValue[JwkFullValue], replacing bool, diags *diag.Diagnostics) {
	// A first creation can wait for computed inputs. A replacement could
	// otherwise destroy the old key before Terraform resolves those inputs.
	if keys.IsUnknown() {
		if replacing {
			diags.AddAttributeError(path.Root("keys"), "Unknown HSM import", "Resolve the public JWK before replacing the existing key.")
		}
		return
	}
	for i, element := range keys.Elements() {
		key, ok := element.(JwkFullValue)
		if !ok || key.IsNull() || key.IsUnknown() || key.Kty.IsUnknown() {
			if !replacing && (element.IsUnknown() || key.Kty.IsUnknown()) {
				continue
			}
			diags.AddAttributeError(path.Root("keys").AtListIndex(i), "Unknown HSM import", "Specify a public RSA or EC key before importing into an HSM.")
			continue
		}
		if key.Kty.ValueString() == "oct" || !key.K.IsNull() || !key.D.IsNull() || !key.Dp.IsNull() ||
			!key.Dq.IsNull() || !key.P.IsNull() || !key.Q.IsNull() || !key.Qi.IsNull() {
			diags.AddAttributeError(path.Root("keys").AtListIndex(i), "HSM import requires a public JWK",
				"Only public RSA and EC keys can be imported directly into an HSM. Symmetric and private keys require a wrapped import.")
		}
	}
}
