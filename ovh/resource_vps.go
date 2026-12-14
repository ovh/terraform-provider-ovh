package ovh

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/ovhwrap"
	ovhtypes "github.com/ovh/terraform-provider-ovh/v2/ovh/types"
)

var (
	_ resource.ResourceWithConfigure      = (*vpsResource)(nil)
	_ resource.ResourceWithImportState    = (*vpsResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*vpsResource)(nil)
	_ resource.ResourceWithValidateConfig = (*vpsResource)(nil)
)

// vpsPollDelay and vpsPollInterval pace the waits for the order and for the
// VPS. The tests shorten them.
var (
	vpsPollDelay    = 10 * time.Second
	vpsPollInterval = 30 * time.Second
)

// vpsSettingsPendingHint ends the error of a setting Create could not apply
// once the VPS was delivered.
const vpsSettingsPendingHint = "The VPS is delivered and kept in the state. " +
	"Terraform marks the resource as tainted: run terraform untaint on it, so that the next apply does not terminate the VPS and order a new one, " +
	"then terraform apply to apply the settings left."

// vpsDeliveryPendingHint ends the errors of Create after the payment: a
// delivery that did not end in time, an interruption, or an API error.
const vpsDeliveryPendingHint = "The order is paid and kept in the state (order.order_id). " +
	"Terraform marks the resource as tainted: run terraform untaint on it, so that the next apply does not order a new VPS. " +
	"The next plan or apply checks the delivery again."

// NewVPSResource returns the ovh_vps resource.
func NewVPSResource() resource.Resource {
	return &vpsResource{}
}

type vpsResource struct {
	config *Config
}

func (r *vpsResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vps"
}

func (r *vpsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	config, ok := req.ProviderData.(*Config)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *Config, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}
	r.config = config
}

func (r *vpsResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version:     1,
		Description: "Orders and manages a VPS.",
		Attributes:  vpsResourceAttributes(),
	}
}

// ImportState imports a VPS by its service name. The Read that follows fills
// the state.
func (r *vpsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ValidateConfig refuses send_password_by_email set to false without an SSH
// key: API v1 only applies doNotSendPassword with a key, and the password would
// be the only way to log in.
func (r *vpsResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	installation := path.Root("installation")
	var send types.Bool
	var sshKey ovhtypes.TfStringValue
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, installation.AtName("send_password_by_email"), &send)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, installation.AtName("ssh_key"), &sshKey)...)
	// An empty key is no key.
	if resp.Diagnostics.HasError() || send.IsNull() || send.IsUnknown() || send.ValueBool() ||
		sshKey.IsUnknown() || (!sshKey.IsNull() && sshKey.ValueString() != "") {
		return
	}
	resp.Diagnostics.AddAttributeError(installation.AtName("send_password_by_email"),
		"SSH key needed",
		"Setting send_password_by_email to false needs installation.ssh_key: without an SSH key, the password is the only way to log in",
	)
}

// ModifyPlan, when the VPS is to be created, checks in the catalog that it can
// be ordered: Terraform plans a replacement with a null state, and a
// replacement that cannot be ordered must fail before Delete terminates the
// VPS. Values unknown at plan time are checked by Create. An image_id can only
// be checked once the VPS is delivered. When the VPS exists, see
// modifyUpdatePlan.
func (r *vpsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	if !req.State.Raw.IsNull() {
		r.modifyUpdatePlan(ctx, req, resp)
		return
	}
	var config VPSResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	known := func(value attr.Value) bool { return value != nil && !value.IsNull() && !value.IsUnknown() }
	if r.config == nil || !known(config.PlanCode) ||
		!known(vpsAttributeAt(config.Location, "region")) ||
		(!known(vpsAttributeAt(config.Installation, "from", "image_name")) && !known(vpsAttributeAt(config.Installation, "from", "image_id"))) {
		return
	}
	_, diags := r.checkOrderable(ctx, &config)
	resp.Diagnostics.Append(diags...)
}

// Create orders the VPS, waits for its delivery, then applies the settings the
// order does not take (applyChanges), all within the create timeout. The
// installation settings reinstall the VPS once delivered: installation_pending
// is set from the order until the reinstallation is done, so that the next
// plan reinstalls the VPS when Create ends before.
func (r *vpsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, data VPSResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// One deadline for the order, the delivery and the settings.
	deadline := time.Now().Add(data.timeout("create", vpsCreateTimeout))

	order, diags := r.orderFor(ctx, &data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := orderCreate(order, r.config, "vps", false, 0); err != nil {
		resp.Diagnostics.AddError("Error ordering the VPS", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, vpsPrivateNotReadYet, []byte("true"))...)
	// Terraform installs the VPS: a null key or script in the state means
	// none. The installation the order does not take is pending until the
	// reinstallation that applies it.
	flags := vpsPrivateFlags{installationKnown: true, installationPending: data.installationAfterOrder()}
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, vpsPrivateInstallationKnown, []byte("true"))...)
	if flags.installationPending {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, vpsPrivateInstallationPending, []byte("true"))...)
	}

	// Saved before the delivery, so that a timeout keeps the order.
	duration, pricingMode := data.orderTerms()
	options, ok := vpsAttributeAt(data.Order, "options").(types.Set)
	if !ok || options.IsUnknown() {
		options = types.SetNull(types.StringType)
	}
	data.Order = types.ObjectValueMust(vpsOrderAttrTypes(), map[string]attr.Value{
		"duration":     tfStr(duration),
		"pricing_mode": tfStr(pricingMode),
		"order_id":     types.Int64Value(order.Order.OrderId.ValueInt64()),
		"options":      options,
	})
	resp.Diagnostics.Append(vpsSetState(ctx, &resp.State, &data, tftypes.NewValue(req.Plan.Raw.Type(), nil))...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(vpsTellToUntaint(r.deliver(ctx, &data, &resp.State, deadline), vpsDeliveryPendingHint)...)
	resp.Diagnostics.Append(vpsForgetNotReadYet(ctx, &data, resp.Private)...)
	if resp.Diagnostics.HasError() {
		return
	}

	changes := vpsPlannedChanges(plan, data, flags)
	if changes.empty() {
		return
	}
	prior := resp.State.Raw.Copy()
	resp.Diagnostics.Append(vpsTellToUntaint(r.applyChanges(ctx, &data, plan, changes, deadline, resp.Private), vpsSettingsPendingHint)...)
	resp.Diagnostics.Append(vpsSetState(ctx, &resp.State, &data, prior)...)
}

// vpsPrivateNotReadYet is the key of the resource private state that holds
// []byte("true") from the order of the VPS by Create until its first read: a
// VPS not found then is not served by API v1 yet, and is kept in the state.
// A state migrated from the former resource, or imported, never holds it: its
// VPS, not found, was deleted.
const vpsPrivateNotReadYet = "not_read_yet"

// vpsForgetNotReadYet removes vpsPrivateNotReadYet from private, the resource
// private state of the framework (whose type is internal to it), once data
// holds a read of the VPS.
func vpsForgetNotReadYet(ctx context.Context, data *VPSResourceModel, private interface {
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}) diag.Diagnostics {
	if data.CurrentState.IsNull() || data.CurrentState.IsUnknown() {
		return nil
	}
	return private.SetKey(ctx, vpsPrivateNotReadYet, nil)
}

// installationAfterOrder tells whether the configuration installs the VPS
// otherwise than the order does, which takes only an image name: a
// reinstallation once it is delivered applies it. Values unknown at plan time
// are known here.
func (m *VPSResourceModel) installationAfterOrder() bool {
	set := func(value attr.Value) bool { return value != nil && !value.IsNull() && !value.IsUnknown() }
	// An empty key or script is no key and no script, as the order installs.
	nonEmpty := func(value attr.Value) bool { s := vpsKnownString(value); return s != nil && *s != "" }
	send, _ := vpsAttributeAt(m.Installation, "send_password_by_email").(types.Bool)
	return set(vpsAttributeAt(m.Installation, "from", "image_id")) ||
		nonEmpty(vpsAttributeAt(m.Installation, "ssh_key")) ||
		nonEmpty(vpsAttributeAt(m.Installation, "post_installation_script")) ||
		(set(send) && !send.ValueBool())
}

// vpsTellToUntaint adds hint, which tells to untaint the resource, to the
// errors of diags that do not already tell what to do with the resource. After the payment, Terraform
// marks the resource as tainted on any error: without terraform untaint, the
// next apply terminates the VPS and orders a new one.
func vpsTellToUntaint(diags diag.Diagnostics, hint string) diag.Diagnostics {
	out := make(diag.Diagnostics, 0, len(diags))
	for _, d := range diags {
		if d.Severity() != diag.SeverityError ||
			strings.Contains(d.Detail(), "terraform untaint") || strings.Contains(d.Detail(), "terraform state rm") {
			out = append(out, d)
			continue
		}
		detail := strings.TrimSpace(d.Detail() + "\n\n" + hint)
		if withPath, ok := d.(diag.DiagnosticWithPath); ok {
			out = append(out, diag.NewAttributeErrorDiagnostic(withPath.Path(), d.Summary(), detail))
			continue
		}
		out = append(out, diag.NewErrorDiagnostic(d.Summary(), detail))
	}
	return out
}

func (r *vpsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data VPSResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if data.Id.IsNull() {
		if vpsAttributeNull(data.Order, "order_id") {
			// Nothing was ordered.
			resp.State.RemoveResource(ctx)
			return
		}
		// The order was not delivered when Create gave up waiting.
		resp.Diagnostics.Append(r.checkDelivery(ctx, &data, &resp.State)...)
		resp.Diagnostics.Append(vpsForgetNotReadYet(ctx, &data, resp.Private)...)
		return
	}

	found, diags := r.refresh(ctx, &data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !found {
		notReadYet, privateDiags := req.Private.GetKey(ctx, vpsPrivateNotReadYet)
		resp.Diagnostics.Append(privateDiags...)
		if notReadYet != nil && !vpsAttributeNull(data.Order, "order_id") {
			// Ordered by Create and never read: API v1 does not serve it
			// yet. Removing it would make the next apply order a new VPS.
			orderIdValue, _ := vpsAttributeAt(data.Order, "order_id").(types.Int64)
			resp.Diagnostics.Append(vpsNotReadableYet(orderIdValue.ValueInt64(), data.Id.ValueString()))
			return
		}
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	resp.Diagnostics.Append(vpsForgetNotReadYet(ctx, &data, resp.Private)...)
}

// modifyUpdatePlan, when the plan reinstalls the VPS, warns that its disk is
// erased, and checks that the VPS can be installed from the image. The image
// the configuration does not set (image_id or image_name) is planned null: the
// VPS is reinstalled from the configured one, and the state does not keep the
// other one of the former image. So is the script the configuration leaves
// out: the reinstallation does not run it. While the installation requested at the
// order is pending, current_state is planned unknown, so that Terraform calls
// Update, which reinstalls the VPS.
//
// When the reinstallation depends on a value unknown at plan time, it warns
// that the apply may reinstall the VPS, and plans unknown the image the
// configuration does not set: the plan made at apply time sets it null when it
// reinstalls the VPS, or keeps it.
func (r *vpsResource) modifyUpdatePlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	var plan, state, config VPSResourceModel
	resp.Diagnostics.Append(resp.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	flags, diags := vpsReadPrivate(ctx, req.Private)
	resp.Diagnostics.Append(diags...)
	// An order not delivered yet: Update refuses any change. A replacement:
	// Terraform plans the new VPS again from a null state, and the VPS of the
	// state is terminated, not reinstalled.
	if resp.Diagnostics.HasError() || state.Id.IsNull() || vpsReplaced(plan, state) {
		return
	}
	resp.Diagnostics.Append(vpsWarnOrderChanged(state.Id.ValueString(), config.Order, state.Order)...)
	certain := vpsPlannedChanges(plan, state, flags).Rebuild != nil
	possible := vpsInstallationChanged(plan.Installation, state.Installation, config.Installation, flags.installationKnown)
	if !certain && !possible {
		return
	}

	from := path.Root("installation").AtName("from")
	configured := func(name string) bool {
		value := vpsAttributeAt(config.Installation, "from", name)
		return value != nil && !value.IsNull()
	}
	other := vpsTfStringPtr(nil)
	if !certain {
		other = ovhtypes.TfStringValue{StringValue: types.StringUnknown()}
	}
	switch {
	case configured("image_name") && !configured("image_id"):
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, from.AtName("image_id"), other)...)
	case configured("image_id") && !configured("image_name"):
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, from.AtName("image_name"), other)...)
	}
	// A script left out of the configuration is not sent with the
	// reinstallation (vpsRebuild.keepConfiguredScript): the state must not
	// keep it, or setting it back would plan no reinstallation. Unknown when
	// the reinstallation is only possible, as the image above.
	script := path.Root("installation").AtName("post_installation_script")
	if prior := vpsKnownString(vpsAttributeAt(state.Installation, "post_installation_script")); prior != nil && *prior != "" {
		if value := vpsAttributeAt(config.Installation, "post_installation_script"); value == nil || value.IsNull() {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, script, other)...)
		}
	}
	resp.Diagnostics.Append(resp.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.Id.ValueString()
	switch {
	case flags.installationPending:
		resp.Diagnostics.AddWarning("The VPS is reinstalled",
			"The installation requested when the VPS was ordered is not applied yet: this apply reinstalls the VPS, which erases its disk")
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("current_state"), types.ObjectUnknown(vpsCurrentStateAttrTypes()))...)
	case certain:
		resp.Diagnostics.AddWarning("The VPS is reinstalled", fmt.Sprintf("This apply reinstalls VPS %s, which erases its disk", id))
	default:
		resp.Diagnostics.AddWarning("The VPS may be reinstalled",
			fmt.Sprintf("This apply may reinstall VPS %s, which erases its disk: installation depends on values known only at apply time", id))
		// Update checks the image, if it reinstalls the VPS.
		return
	}

	rebuild := vpsPlannedChanges(plan, state, flags).Rebuild
	if r.config == nil || (rebuild.ImageId == nil && rebuild.ImageName == nil) {
		// An image unknown at plan time is checked by Update.
		return
	}
	_, diags = vpsRebuildImageId(ctx, r.config.OVHClient, id, rebuild)
	resp.Diagnostics.Append(diags...)
}

// vpsWarnOrderChanged warns when the configuration changes an order setting of
// a VPS already ordered: the order settings are only used to order the VPS, so
// Update only records them (vpsChangeWithoutEffect). Only a setting the
// configuration sets, known, counts: the defaults of duration and pricing_mode
// do not, so that a VPS imported without an order block does not warn. A null
// state counts as different.
func vpsWarnOrderChanged(id string, config, state types.Object) diag.Diagnostics {
	var changed []string
	for _, name := range []string{"options", "duration", "pricing_mode"} {
		value := vpsAttributeAt(config, name)
		if value == nil || value.IsNull() || value.IsUnknown() {
			continue
		}
		if prior := vpsAttributeAt(state, name); prior == nil || !value.Equal(prior) {
			changed = append(changed, "order."+name)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	verb := "changes"
	if len(changed) > 1 {
		verb = "change"
	}
	detail := fmt.Sprintf("%s %s after VPS %s is ordered: the order settings are used only to order the VPS, so this apply orders nothing and changes nothing on the VPS.",
		vpsJoinNames(changed), verb, id)
	if changed[0] == "order.options" {
		detail += " Order an option from the OVHcloud Control Panel."
	}
	var diags diag.Diagnostics
	diags.AddAttributeWarning(path.Root("order"), "The order settings are not applied", detail)
	return diags
}

// vpsJoinNames joins names as an English list: "a", "a and b", "a, b and c".
func vpsJoinNames(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// vpsReplaced tells whether the plan replaces the VPS of state: plan_code or
// location.region, known in the state, differs in the plan, the test of
// vpsRequiresReplaceIfPriorKnown. The resource ModifyPlan cannot read the
// replacement the attribute plan modifiers ask for.
func vpsReplaced(plan, state VPSResourceModel) bool {
	differs := func(planned, prior attr.Value) bool {
		return prior != nil && !prior.IsNull() && !prior.IsUnknown() && (planned == nil || !planned.Equal(prior))
	}
	return differs(plan.PlanCode, state.PlanCode) ||
		differs(vpsAttributeAt(plan.Location, "region"), vpsAttributeAt(state.Location, "region"))
}

// Update applies the changes of the plan through the API v1 actions
// (applyChanges), within the update timeout. Changes without effect
// (vpsChangeWithoutEffect) are only recorded. The state is set even on an
// error: it holds the steps done.
func (r *vpsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, data, config VPSResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	flags, diags := vpsReadPrivate(ctx, req.Private)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	changes := vpsPlannedChanges(plan, data, flags)
	changes.Rebuild.keepConfiguredScript(config.Installation)
	if changes.empty() {
		raw, err := vpsResolveUnknowns(req.Plan.Raw, req.State.Raw)
		if err != nil {
			resp.Diagnostics.AddError("Error updating the state of the VPS", err.Error())
			return
		}
		resp.State.Raw = raw
		return
	}
	if data.Id.IsNull() {
		resp.Diagnostics.AddError(
			"The VPS is not delivered yet",
			fmt.Sprintf("The VPS of order %s is not delivered yet, so it cannot be updated. "+
				"Run terraform untaint on the resource if Terraform marked it as tainted, and apply again once the VPS is delivered.",
				vpsAttributeAt(data.Order, "order_id")),
		)
		return
	}

	deadline := time.Now().Add(plan.timeout("update", vpsUpdateTimeout))
	resp.Diagnostics.Append(r.applyChanges(ctx, &data, plan, changes, deadline, resp.Private)...)
	resp.Diagnostics.Append(vpsSetState(ctx, &resp.State, &data, req.State.Raw)...)
}

func (r *vpsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data VPSResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if data.Id.IsNull() {
		resp.Diagnostics.AddError(
			"The VPS is not delivered yet",
			fmt.Sprintf("The VPS of order %s is not delivered yet, so it cannot be terminated. "+
				"Run terraform untaint on the resource and wait for its delivery with terraform apply, "+
				"or, if the order was cancelled, remove the resource from the state with terraform state rm.",
				vpsAttributeAt(data.Order, "order_id")),
		)
		return
	}

	id := data.Id.ValueString()
	base := "/vps/" + url.PathEscape(id)
	terminate := func() (string, error) {
		endpoint := base + "/terminate"
		if err := r.config.OVHClient.PostWithContext(ctx, endpoint, nil, nil); err != nil {
			if status := vpsAPIStatus(err); status == http.StatusNotFound || status == vpsV1StatusExpired {
				return "", nil
			}
			return "", fmt.Errorf("calling POST %s: %w", endpoint, err)
		}
		return id, nil
	}
	confirm := func(token string) error {
		endpoint := base + "/confirmTermination"
		if err := r.config.OVHClient.PostWithContext(ctx, endpoint, &ConfirmTerminationOpts{Token: token}, nil); err != nil {
			return fmt.Errorf("calling POST %s: %w", endpoint, err)
		}
		return nil
	}

	if err := orderDeleteWithTimeout(ctx, r.config, data.timeout("delete", vpsDeleteTimeout), terminate, confirm); err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error terminating VPS %s", id), err.Error())
	}
}

// orderTerms returns the duration and the pricing mode of the order, or their
// defaults.
func (m *VPSResourceModel) orderTerms() (duration, pricingMode string) {
	duration, pricingMode = vpsDefaultDuration, vpsDefaultPricingMode
	if value, ok := vpsAttributeAt(m.Order, "duration").(ovhtypes.TfStringValue); ok && !value.IsNull() && !value.IsUnknown() {
		duration = value.ValueString()
	}
	if value, ok := vpsAttributeAt(m.Order, "pricing_mode").(ovhtypes.TfStringValue); ok && !value.IsNull() && !value.IsUnknown() {
		pricingMode = value.ValueString()
	}
	return duration, pricingMode
}

// orderFor checks the plan code, the region and the image against the order
// catalog of the subsidiary of the account, and returns the order of the VPS.
// Nothing is ordered yet.
func (r *vpsResource) orderFor(ctx context.Context, m *VPSResourceModel) (*OrderModel, diag.Diagnostics) {
	checked := *m
	if checked.Order.IsUnknown() {
		// At apply time, an unknown order is one the configuration leaves out:
		// no option is ordered.
		checked.Order = types.ObjectNull(vpsOrderAttrTypes())
	}
	orderable, diags := r.checkOrderable(ctx, &checked)
	if diags.HasError() {
		return nil, diags
	}
	duration, pricingMode := m.orderTerms()
	order, orderDiags := vpsOrderModel(ctx, orderable.planCode, orderable.datacenter, orderable.imageName, duration, pricingMode, orderable.subsidiary, orderable.options)
	diags.Append(orderDiags...)
	return order, diags
}

// vpsOrderable is what the order of a VPS takes, once checked in the catalog.
type vpsOrderable struct {
	subsidiary, planCode, datacenter, imageName string
	options                                     []string
}

// orderOptions returns the plan codes of order.options that are known, and
// whether all of them are: an order, a set or a plan code unknown at plan
// time is left to Create. A null order or set holds no option. The plan codes
// are sorted, so that the cart takes them in a stable order.
func (m *VPSResourceModel) orderOptions() (options []string, known bool) {
	if m.Order.IsUnknown() {
		return nil, false
	}
	set, ok := vpsAttributeAt(m.Order, "options").(types.Set)
	if !ok || set.IsNull() {
		return nil, true
	}
	if set.IsUnknown() {
		return nil, false
	}
	known = true
	for _, element := range set.Elements() {
		option, ok := element.(types.String)
		switch {
		case !ok || option.IsUnknown():
			known = false
		case !option.IsNull():
			options = append(options, option.ValueString())
		}
	}
	slices.Sort(options)
	return options, known
}

// checkOrderable checks in the order catalog of the subsidiary of the account
// that the plan code of m can be ordered in its region with its image and its
// options, and that its options hold one of each mandatory addon family,
// without ordering. ModifyPlan and Create share it.
func (r *vpsResource) checkOrderable(ctx context.Context, m *VPSResourceModel) (*vpsOrderable, diag.Diagnostics) {
	var diags diag.Diagnostics
	client := r.config.OVHClient

	subsidiary, err := getOVHSubsidiary(ctx, client)
	if err != nil {
		diags.AddError("Error reading the subsidiary of your account", err.Error())
		return nil, diags
	}
	planCode := m.PlanCode.ValueString()
	offer, err := vpsOrderOfferFor(ctx, client, subsidiary, planCode)
	if err != nil {
		diags.AddAttributeError(path.Root("plan_code"), "Error reading the VPS order catalog", err.Error())
		return nil, diags
	}
	locations, err := newVPSV1Backend(r.config).locations.get(ctx, client)
	if err != nil {
		diags.AddError("Error reading the regions",
			fmt.Sprintf("Ordering a VPS reads the regions to find the datacenter of its region: %s", err))
		return nil, diags
	}

	region := vpsStringAt(m.Location, "region")
	datacenter, ok := vpsDatacenterCodeForRegion(region, locations, offer.Datacenters)
	if !ok {
		diags.AddAttributeError(path.Root("location").AtName("region"),
			"Region not available for this plan",
			fmt.Sprintf("Plan %s cannot be ordered in region %s. Possible regions: %s",
				planCode, region, strings.Join(vpsOrderableRegions(offer.Datacenters, locations), ", ")),
		)
	}
	imageName := vpsStringAt(m.Installation, "from", "image_name")
	switch {
	case imageName == "":
		// Installed from image_id: the catalog only knows image names.
		if _, ok := vpsOrderImageForImageId(offer.Images); !ok {
			diags.AddAttributeError(path.Root("plan_code"),
				"No image to order this plan with",
				fmt.Sprintf("The order catalog has no image without paid option for plan %s, to order the VPS with before installing it from image_id. Images of the plan: %s",
					planCode, strings.Join(offer.Images, ", ")),
			)
			break
		}
		imageName, _ = vpsOrderImageForImageId(offer.Images)
	case !slices.Contains(offer.Images, imageName):
		diags.AddAttributeError(path.Root("installation").AtName("from").AtName("image_name"),
			"Image not available for this plan",
			fmt.Sprintf("Plan %s cannot be ordered with image %q. Possible images: %s",
				planCode, imageName, strings.Join(offer.Images, ", ")),
		)
	}
	options, known := m.orderOptions()
	var unknown []string
	for _, option := range options {
		if !slices.Contains(offer.Options, option) {
			unknown = append(unknown, fmt.Sprintf("%q", option))
		}
	}
	if len(unknown) > 0 {
		possible := slices.Sorted(slices.Values(offer.Options))
		diags.AddAttributeError(path.Root("order").AtName("options"),
			"Option not available for this plan",
			fmt.Sprintf("Plan %s cannot be ordered with option %s. Possible options: %s",
				planCode, strings.Join(unknown, ", "), strings.Join(possible, ", ")),
		)
	}
	diags.Append(vpsCheckOrderFamilies(planCode, offer.Families, options, known, m.Options)...)
	if diags.HasError() {
		return nil, diags
	}
	return &vpsOrderable{subsidiary: subsidiary, planCode: planCode, datacenter: datacenter, imageName: imageName, options: options}, diags
}

// vpsCheckOrderFamilies checks the options ordered with a VPS of planCode
// against the addon families of the plan: at most one option of an exclusive
// family; and, once all the options are known (Create checks again), one
// option of each mandatory family but the image one (vpsOrderFamilyImage),
// and one of the automated backup family when options.auto_backup is set:
// otherwise the delivered VPS has no automated backup, and reads none.
func vpsCheckOrderFamilies(planCode string, families []vpsOrderFamily, options []string, known bool, requested types.Object) diag.Diagnostics {
	var diags diag.Diagnostics
	attribute := path.Root("order").AtName("options")
	ordered := func(family vpsOrderFamily) []string {
		var in []string
		for _, option := range options {
			if slices.Contains(family.Options, option) {
				in = append(in, fmt.Sprintf("%q", option))
			}
		}
		return in
	}
	sorted := func(family vpsOrderFamily) string {
		return strings.Join(slices.Sorted(slices.Values(family.Options)), ", ")
	}

	for _, family := range families {
		if in := ordered(family); family.Exclusive && len(in) > 1 {
			diags.AddAttributeError(attribute,
				"Too many options of one family",
				fmt.Sprintf("Plan %s takes one option of family %s at most, but order.options holds %s",
					planCode, family.Name, strings.Join(in, ", ")),
			)
		}
	}
	if !known {
		return diags
	}

	for _, family := range families {
		if family.Mandatory && family.Name != vpsOrderFamilyImage && len(ordered(family)) == 0 {
			diags.AddAttributeError(attribute,
				"Option required for this plan",
				fmt.Sprintf("Plan %s requires one option of family %s in order.options. Possible options: %s",
					planCode, family.Name, sorted(family)),
			)
		}
	}

	autoBackup := vpsAttributeAt(requested, "auto_backup")
	if autoBackup == nil || autoBackup.IsNull() || autoBackup.IsUnknown() {
		return diags
	}
	i := slices.IndexFunc(families, func(family vpsOrderFamily) bool { return family.Name == vpsOrderFamilyAutoBackup })
	switch {
	case i < 0:
		diags.AddAttributeError(path.Root("options").AtName("auto_backup"),
			"No automated backup for this plan",
			fmt.Sprintf("Plan %s has no automated backup option: remove options.auto_backup", planCode),
		)
	case families[i].Mandatory:
		// Told by the mandatory family check when missing.
	case len(ordered(families[i])) == 0:
		diags.AddAttributeError(path.Root("options").AtName("auto_backup"),
			"Automated backup not ordered",
			fmt.Sprintf("options.auto_backup needs the automated backup of the VPS: order one option of family %s in order.options, or remove options.auto_backup. Possible options: %s",
				vpsOrderFamilyAutoBackup, sorted(families[i])),
		)
	}
	return diags
}

// vpsOrderableRegions returns the regions of the datacenter codes, sorted; the
// code itself for a code that matches no single region.
func vpsOrderableRegions(codes []string, locations []vpsLocation) []string {
	regions := make([]string, 0, len(codes))
	for _, code := range codes {
		if region, ok := vpsRegionFromDatacenterCode(code, locations); ok {
			regions = append(regions, region)
			continue
		}
		regions = append(regions, code)
	}
	slices.Sort(regions)
	return slices.Compact(regions)
}

// deliver waits for the order of the VPS, then for the VPS to leave its
// transitional state, and reads it, all before deadline, the one of Create.
// Only Create waits: Read checks the delivery once (checkDelivery). It saves
// the state at each step: a timeout keeps the order and the id of the VPS.
func (r *vpsResource) deliver(ctx context.Context, data *VPSResourceModel, state *tfsdk.State, deadline time.Time) diag.Diagnostics {
	var diags diag.Diagnostics
	client := r.config.OVHClient

	if data.Id.IsNull() || data.Id.IsUnknown() {
		orderIdValue, _ := vpsAttributeAt(data.Order, "order_id").(types.Int64)
		orderID := orderIdValue.ValueInt64()
		err := vpsWaitOrderDelivered(ctx, client, orderID, time.Until(deadline))
		if vpsWaitStopped(err) {
			diags.AddError(fmt.Sprintf("VPS order %d is not delivered yet", orderID), vpsDeliveryPendingHint)
			return diags
		}
		var cancelled *vpsOrderCancelledError
		if errors.As(err, &cancelled) {
			diags.Append(cancelled.diagnostic())
			return diags
		}
		if err != nil {
			diags.AddError(fmt.Sprintf("Error waiting for the delivery of VPS order %d", orderID), err.Error())
			return diags
		}

		id, err := serviceNameFromOrder(client, orderID, data.PlanCode.ValueString())
		if err != nil {
			diags.AddError(fmt.Sprintf("Error reading the VPS of order %d", orderID), err.Error())
			return diags
		}
		data.Id = tfStr(id)
		diags.Append(state.Set(ctx, data)...)
		if diags.HasError() {
			return diags
		}
	}

	id := data.Id.ValueString()
	err := vpsWaitReady(ctx, client, id, time.Until(deadline))
	if vpsWaitStopped(err) {
		diags.AddError(fmt.Sprintf("VPS %s is not ready yet", id), vpsDeliveryPendingHint)
		return diags
	}
	if err != nil {
		diags.AddError(fmt.Sprintf("Error waiting for VPS %s", id), err.Error())
		return diags
	}

	found, refreshDiags := r.refresh(ctx, data)
	diags.Append(refreshDiags...)
	if diags.HasError() {
		return diags
	}
	if !found {
		diags.AddError(fmt.Sprintf("VPS %s not found", id), "The VPS of the order is not found after its delivery.")
		return diags
	}
	diags.Append(state.Set(ctx, data)...)
	return diags
}

// checkDelivery checks once, without waiting, whether the order of the VPS is
// delivered: a plan never blocks on it. Delivered, it sets the id and reads the
// VPS as it is; otherwise the state stays as it is, with a warning.
func (r *vpsResource) checkDelivery(ctx context.Context, data *VPSResourceModel, state *tfsdk.State) diag.Diagnostics {
	var diags diag.Diagnostics
	client := r.config.OVHClient
	orderIdValue, _ := vpsAttributeAt(data.Order, "order_id").(types.Int64)
	orderID := orderIdValue.ValueInt64()

	status, err := vpsOrderStatus(ctx, client, orderID)
	var cancelled *vpsOrderCancelledError
	switch {
	case errors.As(err, &cancelled):
		diags.Append(cancelled.diagnostic())
		return diags
	case err != nil || status != vpsOrderDelivered:
		// An API error counts as a delivery still pending, as for Create.
		state := status
		if err != nil {
			state = fmt.Sprintf("not readable (%s)", err)
		}
		diags.AddWarning(
			fmt.Sprintf("VPS order %d is being delivered", orderID),
			fmt.Sprintf("The status of the order is %s: the VPS is not in the state yet, plan or apply again later. "+
				"If Terraform marked the resource as tainted, run terraform untaint on it, so that the next apply does not order a new VPS.", state),
		)
		return diags
	}

	id, err := serviceNameFromOrder(client, orderID, data.PlanCode.ValueString())
	if err != nil {
		diags.AddError(fmt.Sprintf("Error reading the VPS of order %d", orderID), err.Error())
		return diags
	}
	data.Id = tfStr(id)

	found, refreshDiags := r.refresh(ctx, data)
	diags.Append(refreshDiags...)
	if diags.HasError() {
		return diags
	}
	if !found {
		// Kept, so that the next apply does not order a new VPS.
		diags.Append(vpsNotReadableYet(orderID, id))
	}
	diags.Append(state.Set(ctx, data)...)
	return diags
}

// vpsNotReadableYet is the warning of a VPS delivered that API v1 does not
// serve yet: it is kept in the state, never read.
func vpsNotReadableYet(orderID int64, id string) diag.Diagnostic {
	return diag.NewWarningDiagnostic(
		fmt.Sprintf("VPS %s cannot be read yet", id),
		fmt.Sprintf("Order %d is delivered, but GET /vps/%s does not find the VPS yet: its id is kept in the state, the next plan reads it.", orderID, id),
	)
}

// refresh reads the VPS of data.Id and merges it into data. found is false
// when the VPS no longer exists.
func (r *vpsResource) refresh(ctx context.Context, data *VPSResourceModel) (found bool, diags diag.Diagnostics) {
	id := data.Id.ValueString()
	srv, readDiags, err := newVPSV1Backend(r.config).read(ctx, id)
	diags.Append(readDiags...)
	switch {
	case errors.Is(err, errVPSNotFound):
		return false, diags
	case errors.Is(err, errVPSExpired):
		diags.AddError(
			fmt.Sprintf("VPS %s is expired", id),
			fmt.Sprintf("Renew the VPS to manage it again, or remove it from the state with terraform state rm. It stays in the state, so that Terraform does not order a new VPS: %s", err),
		)
		return true, diags
	case err != nil:
		diags.AddError(fmt.Sprintf("Error reading VPS %s", id), err.Error())
		return true, diags
	}

	var billing *ServiceBilling
	if data.billingNeeded() {
		billing, err = vpsBillingOf(ctx, r.config.OVHClient, id)
		if err != nil {
			diags.AddError(fmt.Sprintf("Error reading the billing of VPS %s", id), err.Error())
			return true, diags
		}
	}

	diags.Append(data.mergeRead(ctx, srv, billing)...)
	return true, diags
}

// vpsWaitOrderDelivered waits at most timeout for the order to be delivered.
// A cancelled order, or an answer 401 or 403 (the credentials cannot read the
// order: waiting does not change it), ends the wait with the error. Any other
// error is waited through: the order is paid.
func vpsWaitOrderDelivered(ctx context.Context, client *ovhwrap.Client, orderID int64, timeout time.Duration) error {
	conf := &retry.StateChangeConf{
		Pending: []string{"pending"},
		Target:  []string{vpsOrderDelivered},
		Refresh: func() (any, string, error) {
			status, err := vpsOrderStatus(ctx, client, orderID)
			var cancelled *vpsOrderCancelledError
			switch {
			case errors.As(err, &cancelled), vpsAuthRefused(err):
				return nil, "", err
			case err != nil:
				// Any other error (429, 5xx, network) does not end the wait:
				// the order is paid.
				log.Printf("[WARN] VPS order %d: %s", orderID, err)
				return err.Error(), "pending", nil
			case status == vpsOrderDelivered:
				return status, status, nil
			}
			return status, "pending", nil
		},
		Timeout:      timeout,
		Delay:        vpsPollDelay,
		PollInterval: vpsPollInterval,
	}
	_, err := conf.WaitForStateContext(ctx)
	return err
}

// vpsWaitReady waits at most timeout for the VPS to leave its transitional
// states (installing, rebooting...). A VPS API v1 does not know yet (404) is
// waited for too, and so is any other error (429, 5xx, network), but an answer
// 401 or 403, which ends the wait with the error: the credentials cannot read
// the VPS, waiting does not change it.
func vpsWaitReady(ctx context.Context, client *ovhwrap.Client, id string, timeout time.Duration) error {
	endpoint := "/vps/" + url.PathEscape(id)
	conf := &retry.StateChangeConf{
		Pending: []string{"unknown", "transitional"},
		Target:  []string{"ready"},
		Refresh: func() (any, string, error) {
			var vps vpsV1
			if err := client.GetWithContext(ctx, endpoint, &vps); err != nil {
				err = fmt.Errorf("calling GET %s: %w", endpoint, err)
				if vpsAuthRefused(err) {
					return nil, "", err
				}
				// Not known to API v1 yet (404), or a transient error: the VPS is
				// paid, so the wait goes on.
				log.Printf("[WARN] VPS %s: %s", id, err)
				return vps, "unknown", nil
			}
			if target, _ := vpsPowerStatesFromV1(vps.State); target == nil {
				return vps, "transitional", nil
			}
			return vps, "ready", nil
		},
		Timeout:      timeout,
		Delay:        vpsPollDelay,
		PollInterval: vpsPollInterval,
	}
	_, err := conf.WaitForStateContext(ctx)
	return err
}

// vpsAuthRefused tells whether err is an answer 401 or 403 of the API: the
// credentials are not allowed to call the route, and calling it again does not
// change it.
func vpsAuthRefused(err error) bool {
	status := vpsAPIStatus(err)
	return status == http.StatusUnauthorized || status == http.StatusForbidden
}

// vpsWaitStopped tells whether a wait ended on its timeout, or was interrupted:
// not on an error of the API, such as 401 or 403.
func vpsWaitStopped(err error) bool {
	var timeout *retry.TimeoutError
	return errors.As(err, &timeout) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}

// vpsOrderDelivered is the status of a delivered order.
const vpsOrderDelivered = "delivered"

// vpsOrderCancelledError is the error of an order cancelled, or being
// cancelled: a final status, the VPS will never be delivered.
type vpsOrderCancelledError struct {
	orderID int64
	status  string
}

func (e *vpsOrderCancelledError) Error() string {
	return fmt.Sprintf("VPS order %d is %s", e.orderID, e.status)
}

func (e *vpsOrderCancelledError) diagnostic() diag.Diagnostic {
	return diag.NewErrorDiagnostic(
		fmt.Sprintf("VPS order %d is cancelled", e.orderID),
		fmt.Sprintf("The status of the order is %s: no VPS will be delivered. "+
			"Remove the resource from the state with terraform state rm, then apply again to order a new VPS.", e.status),
	)
}

// vpsOrderStatus returns the status of the order: a *vpsOrderCancelledError
// for a cancelled order, the status otherwise.
func vpsOrderStatus(ctx context.Context, client *ovhwrap.Client, orderID int64) (string, error) {
	var status string
	endpoint := fmt.Sprintf("/me/order/%d/status", orderID)
	if err := client.GetWithContext(ctx, endpoint, &status); err != nil {
		return "", fmt.Errorf("calling GET %s: %w", endpoint, err)
	}
	if status == "cancelled" || status == "cancelling" {
		return status, &vpsOrderCancelledError{orderID: orderID, status: status}
	}
	return status, nil
}

// vpsSetState sets the state from data, the unknown values replaced by the
// ones of prior at the same path, or null; then reads data back from it.
func vpsSetState(ctx context.Context, state *tfsdk.State, data *VPSResourceModel, prior tftypes.Value) diag.Diagnostics {
	diags := state.Set(ctx, data)
	if diags.HasError() {
		return diags
	}
	raw, err := vpsResolveUnknowns(state.Raw, prior)
	if err != nil {
		diags.AddError("Error setting the state of the VPS", err.Error())
		return diags
	}
	state.Raw = raw
	diags.Append(state.Get(ctx, data)...)
	return diags
}

// vpsResolveUnknowns replaces each unknown value of raw by the known value of
// prior at the same path, or by null: a state holds no unknown value.
func vpsResolveUnknowns(raw, prior tftypes.Value) (tftypes.Value, error) {
	return tftypes.Transform(raw, func(p *tftypes.AttributePath, value tftypes.Value) (tftypes.Value, error) {
		if value.IsKnown() {
			return value, nil
		}
		if found, _, err := tftypes.WalkAttributePath(prior, p); err == nil {
			if priorValue, ok := found.(tftypes.Value); ok && priorValue.IsFullyKnown() {
				return priorValue, nil
			}
		}
		return tftypes.NewValue(value.Type(), nil), nil
	})
}

// vpsBillingOf returns the billing of the VPS: its plan code, and the duration
// and pricing mode of its renewal.
func vpsBillingOf(ctx context.Context, client *ovhwrap.Client, id string) (*ServiceBilling, error) {
	serviceId, err := serviceIdFromResourceName(client, id)
	if err != nil {
		return nil, err
	}

	var service Service
	endpoint := "/services/" + url.PathEscape(strconv.Itoa(serviceId))
	if err := client.GetWithContext(ctx, endpoint, &service); err != nil {
		return nil, fmt.Errorf("calling GET %s: %w", endpoint, err)
	}
	return &service.Billing, nil
}

// billingNeeded tells whether the state lacks a value that only the billing
// of the VPS holds, as after an import.
func (m *VPSResourceModel) billingNeeded() bool {
	return m.PlanCode.IsNull() ||
		vpsAttributeNull(m.Order, "duration") ||
		vpsAttributeNull(m.Order, "pricing_mode")
}

// mergeRead sets the model from a VPS read through API v1, and from its
// billing when not nil. The values API v1 cannot tell apart from the ones the
// configuration sets (plan code, region, image, installation settings, order)
// are only filled when null, as after an import.
func (m *VPSResourceModel) mergeRead(ctx context.Context, srv *VPSAPIServer, billing *ServiceBilling) diag.Diagnostics {
	var diags diag.Diagnostics

	var read VPSDataModel
	read.MergeWith(srv)

	m.Id = read.Id
	m.Iam = read.Iam
	m.DisplayName = read.DisplayName
	// Null in a transitional state (installing, rebooting...): the requested
	// power state is kept.
	if !read.PowerState.IsNull() {
		m.PowerState = read.PowerState
	}
	m.Options = read.Options
	m.CurrentState = read.CurrentState

	if vpsAttributeNull(m.Location, "region") {
		m.Location = read.Location
	}

	installation := map[string]attr.Value{
		"from":                     types.ObjectNull(vpsInstallationFromAttrTypes()),
		"ssh_key":                  vpsTfStringPtr(nil),
		"post_installation_script": vpsTfStringPtr(nil),
		"send_password_by_email":   types.BoolNull(),
	}
	if !m.Installation.IsNull() && !m.Installation.IsUnknown() {
		maps.Copy(installation, m.Installation.Attributes())
	}
	if from, _ := installation["from"].(types.Object); vpsAttributeNull(from, "image_id") && vpsAttributeNull(from, "image_name") {
		// The data source leaves its root installation.from null: the
		// image of the VPS is the target source the backend sets.
		installation["from"] = vpsInstallationObject(srv.TargetSpec.Installation.From).Attributes()["from"]
	}
	if installation["send_password_by_email"].IsNull() {
		installation["send_password_by_email"] = types.BoolValue(true)
	}
	var objectDiags diag.Diagnostics
	m.Installation, objectDiags = types.ObjectValue(vpsResourceInstallationAttrTypes(), installation)
	diags.Append(objectDiags...)

	if billing == nil {
		return diags
	}
	if m.PlanCode.IsNull() {
		m.PlanCode = vpsTfStringPtr(vpsNonEmpty(billing.Plan.Code))
	}
	order := map[string]attr.Value{
		"duration":     vpsTfStringPtr(nil),
		"pricing_mode": vpsTfStringPtr(nil),
		"order_id":     types.Int64Null(),
		"options":      types.SetNull(types.StringType),
	}
	if !m.Order.IsNull() && !m.Order.IsUnknown() {
		maps.Copy(order, m.Order.Attributes())
	}
	if order["duration"].IsNull() {
		order["duration"] = vpsTfStringPtr(vpsNonEmpty(billing.Pricing.Duration))
	}
	if order["pricing_mode"].IsNull() {
		order["pricing_mode"] = vpsTfStringPtr(vpsNonEmpty(billing.Pricing.PricingMode))
	}
	m.Order, objectDiags = types.ObjectValue(vpsOrderAttrTypes(), order)
	diags.Append(objectDiags...)

	return diags
}

// vpsAttributeNull tells whether the attribute of an object is null, the
// object being null or unknown included.
func vpsAttributeNull(object types.Object, name string) bool {
	if object.IsNull() || object.IsUnknown() {
		return true
	}
	value, ok := object.Attributes()[name]
	return !ok || value.IsNull()
}

// vpsAttributeAt returns the value at the path of names under the object, nil
// when the object or one of the objects on the way is null or unknown.
func vpsAttributeAt(object types.Object, names ...string) attr.Value {
	var value attr.Value = object
	for _, name := range names {
		parent, ok := value.(types.Object)
		if !ok || parent.IsNull() || parent.IsUnknown() {
			return nil
		}
		value = parent.Attributes()[name]
	}
	return value
}

// vpsStringAt returns the string at the path of names under the object, empty
// when it is not set.
func vpsStringAt(object types.Object, names ...string) string {
	value, _ := vpsAttributeAt(object, names...).(ovhtypes.TfStringValue)
	return value.ValueString()
}
