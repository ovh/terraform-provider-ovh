package ovh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"sort"
	"strings"

	"github.com/ovh/terraform-provider-ovh/v2/ovh/helpers"
	ovhtypes "github.com/ovh/terraform-provider-ovh/v2/ovh/types"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/ovh/go-ovh/ovh"
)

// vrackServicesBGPPlanCodePrefix identifies the BGP option plan codes of a vRack Services
// (e.g. bgp-beta-vrack-services, bgp-beta-vrack-services-eu).
const vrackServicesBGPPlanCodePrefix = "bgp-"

var _ resource.ResourceWithConfigure = (*vrackServicesResource)(nil)
var _ resource.ResourceWithImportState = (*vrackServicesResource)(nil)
var _ resource.ResourceWithModifyPlan = (*vrackServicesResource)(nil)

func NewVrackServicesResource() resource.Resource {
	return &vrackServicesResource{}
}

type vrackServicesResource struct {
	config *Config
}

func (r *vrackServicesResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vrackservices"
}

func (d *vrackServicesResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

	d.config = config
}

func (d *vrackServicesResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = VrackServicesResourceSchema(ctx)
	resp.Schema.Version = vrackServicesSchemaVersion
}

func (d *vrackServicesResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}

// ModifyPlan rejects a change of the subscribed BGP option: Update only orders or terminates it.
// On destroy, it warns when service endpoints are still configured.
func (r *vrackServicesResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// Nothing to compare on create
	if req.State.Raw.IsNull() {
		return
	}

	// On destroy, the service endpoints are removed before the termination (see Delete): warn about it
	if req.Plan.Raw.IsNull() {
		var targetSpec VrackServicesTargetSpecValue
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("target_spec"), &targetSpec)...)
		if resp.Diagnostics.HasError() {
			return
		}

		if count := vrackServicesServiceEndpointsCount(targetSpec); count > 0 {
			resp.Diagnostics.AddWarning(
				"vRack Services still has service endpoints",
				fmt.Sprintf("The %d service endpoint(s) of this vRack Services will be removed before its termination. "+
					"The managed services attached to them will lose their private connectivity.", count),
			)
		}
		return
	}

	var statePlanOptions, planPlanOptions ovhtypes.TfListNestedValue[PlanOptionValue]
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("plan_option"), &statePlanOptions)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("plan_option"), &planPlanOptions)...)
	if resp.Diagnostics.HasError() {
		return
	}

	stateBGPOption := bgpPlanOption(statePlanOptions)
	planBGPOption := bgpPlanOption(planPlanOptions)
	if stateBGPOption == nil || planBGPOption == nil {
		return
	}

	changes := bgpPlanOptionChanges(*stateBGPOption, *planBGPOption)
	if len(changes) == 0 {
		return
	}

	resp.Diagnostics.AddAttributeError(
		path.Root("plan_option"),
		"BGP option cannot be changed in place",
		fmt.Sprintf("Changing %s of the subscribed BGP option is not supported. "+
			"Remove the BGP option from plan_option, apply, then add the new one.",
			strings.Join(changes, ", ")),
	)
}

func (r *vrackServicesResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data VrackServicesModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create order and wait for service to be delivered
	order := data.ToOrder()
	if err := orderCreate(order, r.config, "vrackServices", true, defaultOrderTimeout); err != nil {
		resp.Diagnostics.AddError("failed to create order", err.Error())
		return
	}

	// Find service name from order
	orderID := order.Order.OrderId.ValueInt64()
	plans := []PlanValue{}
	resp.Diagnostics.Append(data.Plan.ElementsAs(ctx, &plans, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Retrieve service name
	serviceName, err := serviceNameFromOrder(r.config.OVHClient, orderID, plans[0].PlanCode.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("failed to retrieve service name", err.Error())
		return
	}
	data.Id = ovhtypes.TfStringValue{
		StringValue: basetypes.NewStringValue(serviceName),
	}

	// The vRack Services is delivered: save its ID so that a failure of the next steps leaves
	// a resource Terraform can still destroy.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), data.Id)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := "/v2/vrackServices/resource/" + url.PathEscape(data.Id.ValueString())

	// The BGP option ordered alongside the vRack Services may be delivered after it
	if bgpPlanOption(data.PlanOption) != nil {
		if err := waitForVrackServicesBGP(ctx, r.config, endpoint); err != nil {
			resp.Diagnostics.AddError("failed to wait for BGP option delivery", err.Error())
			return
		}
	}

	// Read created resource to get the Checksum for update
	var createdData VrackServicesModel
	if err := r.config.OVHClient.GetWithContext(ctx, endpoint, &createdData); err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error calling Get %s", endpoint),
			err.Error(),
		)
		return
	}
	data.Checksum = ovhtypes.TfStringValue{
		StringValue: basetypes.NewStringValue(createdData.Checksum.ValueString()),
	}

	// Update resource
	updateData := data.ToUpdate()
	updateData.TargetSpec.Bgp = bgpTargetSpecToUpdate(data.TargetSpec.Bgp, &createdData)
	setDhcpTargetSpecToUpdate(updateData, data.TargetSpec.Services, &createdData)
	if err := r.config.OVHClient.Put(endpoint, updateData, nil); err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error calling Put %s", endpoint),
			err.Error(),
		)
		return
	}

	// Wait for update
	if err := helpers.WaitForAPIv2ResourceStatusReady(ctx, r.config.OVHClient, endpoint); err != nil {
		resp.Diagnostics.AddError("Error waiting for resource to be ready", err.Error())
		return
	}

	// Fetch up-to-date service info
	var responseData VrackServicesModel
	if err := r.config.OVHClient.Get(endpoint, &responseData); err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error calling Get %s", endpoint), err.Error())
		return
	}

	data.MergeWith(&responseData, true)

	// Save data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *vrackServicesResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data, responseData VrackServicesModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := "/v2/vrackServices/resource/" + url.PathEscape(data.Id.ValueString())
	if err := r.config.OVHClient.GetWithContext(ctx, endpoint, &responseData); err != nil {
		if helpers.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error calling Get %s", endpoint),
			err.Error(),
		)
		return
	}

	refreshVrackServicesState(&data, &responseData)

	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *vrackServicesResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var responseData, data, planData VrackServicesModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &planData)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := "/v2/vrackServices/resource/" + url.PathEscape(data.Id.ValueString())

	// Order or terminate the BGP option before touching the target specification:
	// targetSpec.bgp can only be set while the option is subscribed.
	checksum := data.Checksum
	stateBGPOption := bgpPlanOption(data.PlanOption)
	planBGPOption := bgpPlanOption(planData.PlanOption)
	switch {
	case planBGPOption != nil && stateBGPOption == nil:
		if err := r.orderBGPOption(ctx, data.Id.ValueString(), planData.OvhSubsidiary.ValueString(), *planBGPOption); err != nil {
			resp.Diagnostics.AddError("failed to order BGP option", err.Error())
			return
		}
	case planBGPOption == nil && stateBGPOption != nil:
		if err := r.terminateBGPOption(ctx, data.Id.ValueString()); err != nil {
			resp.Diagnostics.AddError("failed to terminate BGP option", err.Error())
			return
		}
	}

	if !planData.TargetSpec.IsNull() && !planData.TargetSpec.IsUnknown() {
		var currentData VrackServicesModel
		if err := r.config.OVHClient.GetWithContext(ctx, endpoint, &currentData); err != nil {
			resp.Diagnostics.AddError(fmt.Sprintf("Error calling Get %s", endpoint), err.Error())
			return
		}

		// Ordering or terminating the BGP option changes the target specification, hence its checksum
		if (planBGPOption == nil) != (stateBGPOption == nil) {
			checksum = currentData.Checksum
		}

		updateData := planData.ToUpdate()
		updateData.Checksum = &checksum
		updateData.TargetSpec.Bgp = bgpTargetSpecToUpdate(planData.TargetSpec.Bgp, &currentData)
		setDhcpTargetSpecToUpdate(updateData, planData.TargetSpec.Services, &currentData)
		if err := r.config.OVHClient.Put(endpoint, updateData, nil); err != nil {
			resp.Diagnostics.AddError(
				fmt.Sprintf("Error calling Put %s", endpoint),
				err.Error(),
			)
			return
		}
	}

	// Wait for update
	if err := helpers.WaitForAPIv2ResourceStatusReady(ctx, r.config.OVHClient, endpoint); err != nil {
		resp.Diagnostics.AddError("Error waiting for resource to be ready", err.Error())
		return
	}

	// Fetch up-to-date service info
	if err := r.config.OVHClient.Get(endpoint, &responseData); err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error calling Get %s", endpoint), err.Error())
		return
	}

	responseData.MergeWith(&planData, false)

	// The API does not guarantee the order of the DHCP associations: follow the planned one
	if !responseData.TargetSpec.IsNull() && !responseData.TargetSpec.IsUnknown() {
		responseData.TargetSpec.Services.ServiceRange = reorderDhcpAssociations(
			responseData.TargetSpec.Services.ServiceRange,
			planData.TargetSpec.Services.ServiceRange,
		)
	}

	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &responseData)...)
}

func (r *vrackServicesResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data VrackServicesModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// A terminated vRack Services keeps its managed services attached, and cannot be updated anymore:
	// release them first, so they can be attached to another vRack Services.
	// This is a best-effort cleanup: an expired or suspended vRack Services refuses any update
	// (460 "This service is expired"), and must still be terminated.
	endpoint := "/v2/vrackServices/resource/" + url.PathEscape(data.Id.ValueString())
	if err := r.removeServiceEndpoints(ctx, endpoint); err != nil {
		log.Printf("[WARN] Failed to remove the service endpoints of %s before its termination: %s", data.Id.ValueString(), err)
		resp.Diagnostics.AddWarning(
			"failed to remove service endpoints before termination",
			"The vRack Services is terminated anyway. Its managed services stay attached to it until it is deleted: "+err.Error(),
		)
	}

	// A subscribed BGP option is terminated along with the vRack Services
	if err := orderTerminateServiceByResourceName(r.config, data.Id.ValueString()); err != nil {
		resp.Diagnostics.AddError("failed to delete resource", err.Error())
		return
	}
}

// removeServiceEndpoints removes every service endpoint of the remote vRack Services, keeping the rest
// of its target specification. It relies on the remote target specification, not on the Terraform
// state, so that service endpoints added outside Terraform are removed as well.
//   - Nothing is sent when the vRack Services does not exist anymore or has no service endpoint.
func (r *vrackServicesResource) removeServiceEndpoints(ctx context.Context, endpoint string) error {
	var remote VrackServicesModel
	if err := r.config.OVHClient.GetWithContext(ctx, endpoint, &remote); err != nil {
		var apiErr *ovh.APIError
		if errors.As(err, &apiErr) && apiErr.Code == 404 {
			return nil
		}
		return fmt.Errorf("calling Get %s: %w", endpoint, err)
	}

	if vrackServicesServiceEndpointsCount(remote.TargetSpec) == 0 {
		return nil
	}

	// A new target specification is only accepted in status READY (e.g. once detached from its vRack)
	if err := helpers.WaitForAPIv2ResourceStatusReady(ctx, r.config.OVHClient, endpoint); err != nil {
		return fmt.Errorf("waiting for resource to be ready: %w", err)
	}
	if err := r.config.OVHClient.GetWithContext(ctx, endpoint, &remote); err != nil {
		return fmt.Errorf("calling Get %s: %w", endpoint, err)
	}

	log.Printf("[DEBUG] Will remove the service endpoints of %s before its termination", remote.Id.ValueString())
	updateData := remote.ToUpdate()
	serviceRanges := withoutVrackServicesServiceEndpoints(remote.TargetSpec.Services.ServiceRange)
	updateData.TargetSpec.Services.ServiceRange = &serviceRanges
	if err := r.config.OVHClient.Put(endpoint, updateData, nil); err != nil {
		return fmt.Errorf("calling Put %s: %w", endpoint, err)
	}

	if err := helpers.WaitForAPIv2ResourceStatusReady(ctx, r.config.OVHClient, endpoint); err != nil {
		return fmt.Errorf("waiting for resource to be ready: %w", err)
	}

	return nil
}

// bgpPlanOption returns the BGP option among the given plan options, nil when absent.
func bgpPlanOption(planOptions ovhtypes.TfListNestedValue[PlanOptionValue]) *PlanOptionValue {
	if planOptions.IsNull() || planOptions.IsUnknown() {
		return nil
	}

	for _, elem := range planOptions.Elements() {
		option := elem.(PlanOptionValue)
		if strings.HasPrefix(option.PlanCode.ValueString(), vrackServicesBGPPlanCodePrefix) {
			return &option
		}
	}

	return nil
}

// bgpPlanOptionChanges returns the attributes of the BGP option that differ between the state
// and the plan. An attribute unknown at plan time is not compared.
func bgpPlanOptionChanges(state, plan PlanOptionValue) []string {
	attributes := []struct {
		name        string
		state, plan ovhtypes.TfStringValue
	}{
		{"plan_code", state.PlanCode, plan.PlanCode},
		{"duration", state.Duration, plan.Duration},
		{"pricing_mode", state.PricingMode, plan.PricingMode},
	}

	var changes []string
	for _, attribute := range attributes {
		if attribute.plan.IsUnknown() {
			continue
		}
		if attribute.state.ValueString() != attribute.plan.ValueString() {
			changes = append(changes, attribute.name)
		}
	}

	return changes
}

// orderBGPOption orders the BGP option on a delivered vRack Services and waits for its delivery.
// Nothing is ordered when the option is already subscribed (e.g. ordered outside of Terraform).
func (r *vrackServicesResource) orderBGPOption(ctx context.Context, serviceName, ovhSubsidiary string, option PlanOptionValue) error {
	endpoint := "/v2/vrackServices/resource/" + url.PathEscape(serviceName)

	var vrackServices VrackServicesModel
	if err := r.config.OVHClient.GetWithContext(ctx, endpoint, &vrackServices); err != nil {
		return fmt.Errorf("calling Get %s: %w", endpoint, err)
	}
	if !vrackServices.CurrentState.Bgp.IsNull() {
		log.Printf("[DEBUG] BGP option already subscribed on %s, nothing to order", serviceName)
		return nil
	}

	if err := orderServiceOption(ctx, r.config, "vrackServices", serviceName, ovhSubsidiary, option); err != nil {
		return err
	}

	return waitForVrackServicesBGP(ctx, r.config, endpoint)
}

// terminateBGPOption requests the termination of the BGP option of a vRack Services.
//   - Like a vRack Services deletion, it returns once the termination is confirmed: the BGP is
//     suspended then deleted later, when Agora processes the termination.
//   - Nothing is terminated when the option is not subscribed anymore.
func (r *vrackServicesResource) terminateBGPOption(ctx context.Context, serviceName string) error {
	endpoint := "/v2/vrackServices/resource/" + url.PathEscape(serviceName)

	var vrackServices VrackServicesModel
	if err := r.config.OVHClient.GetWithContext(ctx, endpoint, &vrackServices); err != nil {
		return fmt.Errorf("calling Get %s: %w", endpoint, err)
	}
	if vrackServices.CurrentState.Bgp.IsNull() {
		log.Printf("[DEBUG] BGP option not subscribed on %s, nothing to terminate", serviceName)
		return nil
	}

	// The BGP option service is named after the BGP identifier
	return orderTerminateServiceByResourceName(r.config, vrackServices.CurrentState.Bgp.Id.ValueString())
}

// waitForVrackServicesBGP waits until the vRack Services is READY with its BGP option delivered.
// It stops right away on a fatal API error or when the resource is in status ERROR.
func waitForVrackServicesBGP(ctx context.Context, config *Config, endpoint string) error {
	err := retry.RetryContext(ctx, defaultOrderTimeout, func() *retry.RetryError {
		var vrackServices VrackServicesModel
		if err := config.OVHClient.GetWithContext(ctx, endpoint, &vrackServices); err != nil {
			if helpers.IsFatalAPIError(err) {
				return retry.NonRetryableError(fmt.Errorf("calling Get %s: %w", endpoint, err))
			}
			return retry.RetryableError(fmt.Errorf("calling Get %s: %w", endpoint, err))
		}

		// A failed delivery may leave the resource in ERROR without any BGP
		if vrackServices.ResourceStatus.ValueString() == "ERROR" {
			return retry.NonRetryableError(errors.New("resource is in status ERROR"))
		}

		if vrackServices.CurrentState.Bgp.IsNull() {
			return retry.RetryableError(errors.New("waiting for BGP option delivery"))
		}

		return nil
	})
	if err != nil {
		return err
	}

	return helpers.WaitForAPIv2ResourceStatusReady(ctx, config.OVHClient, endpoint)
}

// bgpTargetSpecToUpdate returns the targetSpec.bgp to send, given the remote vRack Services:
//   - the API rejects removing targetSpec.bgp while the BGP option is subscribed, so an unset
//     target_spec.bgp keeps the remote one;
//   - unset (computed) attributes of a configured target_spec.bgp keep their remote value.
func bgpTargetSpecToUpdate(planned TargetSpecBgpValue, remote *VrackServicesModel) *TargetSpecBgpWritableValue {
	remoteBGP := remote.TargetSpec.Bgp

	if planned.IsNull() || planned.IsUnknown() {
		if remoteBGP.IsNull() || remoteBGP.IsUnknown() {
			return nil
		}
		return remoteBGP.ToUpdate()
	}

	if !remoteBGP.IsNull() && !remoteBGP.IsUnknown() {
		if planned.AllowedPrefixes.IsUnknown() {
			planned.AllowedPrefixes = remoteBGP.AllowedPrefixes
		} else if !planned.AllowedPrefixes.IsNull() {
			if planned.AllowedPrefixes.Ipv4.IsUnknown() {
				planned.AllowedPrefixes.Ipv4 = remoteBGP.AllowedPrefixes.Ipv4
			}
			if planned.AllowedPrefixes.Ipv6.IsUnknown() {
				planned.AllowedPrefixes.Ipv6 = remoteBGP.AllowedPrefixes.Ipv6
			}
		}
		if planned.BgpRange.IsUnknown() {
			planned.BgpRange = remoteBGP.BgpRange
		}
		if planned.ClientAsn.IsUnknown() {
			planned.ClientAsn = remoteBGP.ClientAsn
		}
		if planned.InfrastructureAsn.IsUnknown() {
			planned.InfrastructureAsn = remoteBGP.InfrastructureAsn
		}
	}

	return planned.ToUpdate()
}

// refreshVrackServicesState updates the prior state read by Terraform with the remote vRack Services.
func refreshVrackServicesState(data, responseData *VrackServicesModel) {
	priorServiceRanges := data.TargetSpec.Services.ServiceRange

	data.MergeWith(responseData, true)

	// targetSpec.services.serviceRange[].dhcp changes outside Terraform when a dedicated server
	// leaves the vRack: the remote one is stored, in the order of the prior state, so that a
	// configured association removed by the API shows as a change to apply.
	if !data.TargetSpec.IsNull() && !data.TargetSpec.IsUnknown() {
		data.TargetSpec.Services.ServiceRange = reorderDhcpAssociations(
			dhcpTargetSpecFromRemote(data.TargetSpec.Services.ServiceRange, responseData),
			priorServiceRanges,
		)
	}

	// targetSpec.bgp only changes outside Terraform through the BGP option lifecycle (delivery,
	// termination), so the remote one is always right.
	if !data.TargetSpec.IsNull() && !data.TargetSpec.IsUnknown() && !responseData.TargetSpec.Bgp.IsUnknown() {
		data.TargetSpec.Bgp = responseData.TargetSpec.Bgp
	}
}

// MarshalJSON sends a null or unknown DHCP target specification as null.
// Service ranges are sent as is, not through ToUpdate: without it, such a value would be sent as
// an object whose fields are all null, which the API rejects.
func (v TargetSpecServicesServiceRangeDhcpValue) MarshalJSON() ([]byte, error) {
	if v.IsNull() || v.IsUnknown() {
		return []byte("null"), nil
	}

	type jsonValue TargetSpecServicesServiceRangeDhcpValue

	return json.Marshal(jsonValue(v))
}

// MarshalJSON marshals the writable fields only.
// Without it, the MarshalJSON of TargetSpecServicesServiceRangeDhcpValue would be promoted through
// the embedded pointer, which is nil, and marshalling would panic.
func (v TargetSpecServicesServiceRangeDhcpWritableValue) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		DedicatedServerInterfaceAssociations *ovhtypes.TfListNestedValue[TargetSpecServicesServiceRangeDhcpDedicatedServerInterfaceAssociationsValue] `json:"dedicatedServerInterfaceAssociations,omitempty"`
		DisplayName                          *ovhtypes.TfStringValue                                                                                  `json:"displayName,omitempty"`
	}{
		DedicatedServerInterfaceAssociations: v.DedicatedServerInterfaceAssociations,
		DisplayName:                          v.DisplayName,
	})
}

// vrackServicesServiceRangeKey identifies a service range of a target specification.
// A service range whose CIDR or subnet changes is deleted and created again by the API.
type vrackServicesServiceRangeKey struct {
	cidr       string
	subnetCidr string
}

func newVrackServicesServiceRangeKey(serviceRange TargetSpecServicesServiceRangeValue) vrackServicesServiceRangeKey {
	return vrackServicesServiceRangeKey{
		cidr:       serviceRange.Cidr.ValueString(),
		subnetCidr: serviceRange.SubnetCidr.ValueString(),
	}
}

// vrackServicesServiceEndpointsCount returns the number of service endpoints of a target specification.
func vrackServicesServiceEndpointsCount(targetSpec VrackServicesTargetSpecValue) int {
	if targetSpec.IsNull() || targetSpec.IsUnknown() || targetSpec.Services.IsNull() || targetSpec.Services.IsUnknown() {
		return 0
	}

	count := 0
	for _, serviceRange := range vrackServicesServiceRanges(targetSpec.Services.ServiceRange) {
		if serviceRange.ServiceEndpoints.IsNull() || serviceRange.ServiceEndpoints.IsUnknown() {
			continue
		}
		count += len(serviceRange.ServiceEndpoints.Elements())
	}

	return count
}

// withoutVrackServicesServiceEndpoints returns the given service ranges without any service endpoint.
func withoutVrackServicesServiceEndpoints(serviceRanges ovhtypes.TfListNestedValue[TargetSpecServicesServiceRangeValue]) ovhtypes.TfListNestedValue[TargetSpecServicesServiceRangeValue] {
	type endpoint = TargetSpecServicesServiceRangeServiceEndpointsValue

	res := vrackServicesServiceRanges(serviceRanges)
	for idx := range res {
		res[idx].ServiceEndpoints = ovhtypes.TfListNestedValue[endpoint]{
			ListValue: basetypes.NewListValueMust(endpoint{}.Type(context.Background()), []attr.Value{}),
		}
	}

	return newVrackServicesServiceRangeList(res)
}

func vrackServicesServiceRanges(serviceRanges ovhtypes.TfListNestedValue[TargetSpecServicesServiceRangeValue]) []TargetSpecServicesServiceRangeValue {
	if serviceRanges.IsNull() || serviceRanges.IsUnknown() {
		return nil
	}

	elems := serviceRanges.Elements()
	res := make([]TargetSpecServicesServiceRangeValue, 0, len(elems))
	for _, elem := range elems {
		res = append(res, elem.(TargetSpecServicesServiceRangeValue))
	}

	return res
}

func newVrackServicesServiceRangeList(serviceRanges []TargetSpecServicesServiceRangeValue) ovhtypes.TfListNestedValue[TargetSpecServicesServiceRangeValue] {
	elems := make([]attr.Value, 0, len(serviceRanges))
	for _, serviceRange := range serviceRanges {
		elems = append(elems, serviceRange)
	}

	return ovhtypes.TfListNestedValue[TargetSpecServicesServiceRangeValue]{
		ListValue: basetypes.NewListValueMust(TargetSpecServicesServiceRangeValue{}.Type(context.Background()), elems),
	}
}

// remoteDhcpTargetSpecs returns the targetSpec DHCP of the remote vRack Services, by service range.
func remoteDhcpTargetSpecs(remote *VrackServicesModel) map[vrackServicesServiceRangeKey]TargetSpecServicesServiceRangeDhcpValue {
	res := make(map[vrackServicesServiceRangeKey]TargetSpecServicesServiceRangeDhcpValue)
	for _, serviceRange := range vrackServicesServiceRanges(remote.TargetSpec.Services.ServiceRange) {
		if !serviceRange.Dhcp.IsNull() && !serviceRange.Dhcp.IsUnknown() {
			res[newVrackServicesServiceRangeKey(serviceRange)] = serviceRange.Dhcp
		}
	}

	return res
}

// dhcpTargetSpecToUpdate returns the targetSpec.services.serviceRange to send, given the remote
// vRack Services, or nil when the planned one is not set:
//   - the API removes the DHCP configuration of a service range sent without dhcp, so an unset
//     dhcp keeps the remote one;
//   - an unset (computed) display_name or association list of a configured dhcp keeps its remote
//     value.
//
// The attributes of dhcp are all computed on purpose: Terraform plans the removal of an optional
// and computed attribute taken out of the configuration when its prior value holds attributes
// that are not computed, which would show a change on every plan.
func dhcpTargetSpecToUpdate(planned TargetSpecServicesValue, remote *VrackServicesModel) *ovhtypes.TfListNestedValue[TargetSpecServicesServiceRangeValue] {
	if planned.IsNull() || planned.IsUnknown() || planned.ServiceRange.IsNull() || planned.ServiceRange.IsUnknown() {
		return nil
	}

	remoteDhcps := remoteDhcpTargetSpecs(remote)

	serviceRanges := vrackServicesServiceRanges(planned.ServiceRange)
	for idx, serviceRange := range serviceRanges {
		remoteDhcp, hasRemoteDhcp := remoteDhcps[newVrackServicesServiceRangeKey(serviceRange)]

		switch {
		case serviceRange.Dhcp.IsNull() || serviceRange.Dhcp.IsUnknown():
			if hasRemoteDhcp {
				serviceRanges[idx].Dhcp = remoteDhcp
			} else {
				serviceRanges[idx].Dhcp = NewTargetSpecServicesServiceRangeDhcpValueNull()
			}
		default:
			if serviceRange.Dhcp.DisplayName.IsUnknown() && hasRemoteDhcp {
				serviceRanges[idx].Dhcp.DisplayName = remoteDhcp.DisplayName
			}

			if associations := serviceRange.Dhcp.DedicatedServerInterfaceAssociations; associations.IsNull() || associations.IsUnknown() {
				if hasRemoteDhcp {
					serviceRanges[idx].Dhcp.DedicatedServerInterfaceAssociations = remoteDhcp.DedicatedServerInterfaceAssociations
				} else {
					// The API requires the list
					serviceRanges[idx].Dhcp.DedicatedServerInterfaceAssociations = ovhtypes.TfListNestedValue[TargetSpecServicesServiceRangeDhcpDedicatedServerInterfaceAssociationsValue]{
						ListValue: basetypes.NewListValueMust(TargetSpecServicesServiceRangeDhcpDedicatedServerInterfaceAssociationsValue{}.Type(context.Background()), []attr.Value{}),
					}
				}
			}
		}
	}

	res := newVrackServicesServiceRangeList(serviceRanges)

	return &res
}

// setDhcpTargetSpecToUpdate sets the service ranges of the update payload, see dhcpTargetSpecToUpdate.
func setDhcpTargetSpecToUpdate(updateData *VrackServicesWritableModel, planned TargetSpecServicesValue, remote *VrackServicesModel) {
	if updateData.TargetSpec == nil || updateData.TargetSpec.Services == nil {
		return
	}

	if serviceRanges := dhcpTargetSpecToUpdate(planned, remote); serviceRanges != nil {
		updateData.TargetSpec.Services.ServiceRange = serviceRanges
	}
}

// dhcpTargetSpecFromRemote returns the given service ranges with the DHCP target specification
// of the remote vRack Services.
func dhcpTargetSpecFromRemote(serviceRanges ovhtypes.TfListNestedValue[TargetSpecServicesServiceRangeValue], remote *VrackServicesModel) ovhtypes.TfListNestedValue[TargetSpecServicesServiceRangeValue] {
	if serviceRanges.IsNull() || serviceRanges.IsUnknown() {
		return serviceRanges
	}

	remoteDhcps := remoteDhcpTargetSpecs(remote)

	res := vrackServicesServiceRanges(serviceRanges)
	for idx, serviceRange := range res {
		if remoteDhcp, ok := remoteDhcps[newVrackServicesServiceRangeKey(serviceRange)]; ok {
			res[idx].Dhcp = remoteDhcp
		} else {
			res[idx].Dhcp = NewTargetSpecServicesServiceRangeDhcpValueNull()
		}
	}

	return newVrackServicesServiceRangeList(res)
}

// reorderDhcpAssociations returns the given service ranges with their DHCP associations in the
// order of the reference service ranges, matched by UUID. The associations missing from the
// reference come last, in their original order.
// The API does not guarantee the order of the associations, while Terraform expects a list to
// keep the order of the configuration.
func reorderDhcpAssociations(serviceRanges, reference ovhtypes.TfListNestedValue[TargetSpecServicesServiceRangeValue]) ovhtypes.TfListNestedValue[TargetSpecServicesServiceRangeValue] {
	if serviceRanges.IsNull() || serviceRanges.IsUnknown() {
		return serviceRanges
	}

	type association = TargetSpecServicesServiceRangeDhcpDedicatedServerInterfaceAssociationsValue

	positions := make(map[vrackServicesServiceRangeKey]map[string]int)
	for _, serviceRange := range vrackServicesServiceRanges(reference) {
		associations := serviceRange.Dhcp.DedicatedServerInterfaceAssociations
		if serviceRange.Dhcp.IsNull() || serviceRange.Dhcp.IsUnknown() || associations.IsNull() || associations.IsUnknown() {
			continue
		}

		position := make(map[string]int)
		for idx, elem := range associations.Elements() {
			if _, ok := position[elem.(association).Uuid.ValueString()]; !ok {
				position[elem.(association).Uuid.ValueString()] = idx
			}
		}
		positions[newVrackServicesServiceRangeKey(serviceRange)] = position
	}

	res := vrackServicesServiceRanges(serviceRanges)
	for idx, serviceRange := range res {
		associations := serviceRange.Dhcp.DedicatedServerInterfaceAssociations
		position, ok := positions[newVrackServicesServiceRangeKey(serviceRange)]
		if !ok || serviceRange.Dhcp.IsNull() || serviceRange.Dhcp.IsUnknown() || associations.IsNull() || associations.IsUnknown() {
			continue
		}

		elems := associations.Elements()
		rank := func(elem attr.Value) int {
			if pos, ok := position[elem.(association).Uuid.ValueString()]; ok {
				return pos
			}
			return len(position) + len(elems)
		}
		sort.SliceStable(elems, func(i, j int) bool {
			return rank(elems[i]) < rank(elems[j])
		})

		res[idx].Dhcp.DedicatedServerInterfaceAssociations = ovhtypes.TfListNestedValue[association]{
			ListValue: basetypes.NewListValueMust(association{}.Type(context.Background()), elems),
		}
	}

	return newVrackServicesServiceRangeList(res)
}

// vrackServicesDhcpAssociationAttributeValidator rejects a DHCP association written without
// its uuid or its ip. The API requires both, but they are Computed in the schema, so Terraform
// would otherwise plan the missing one as unknown and the API would only refuse it at apply.
type vrackServicesDhcpAssociationAttributeValidator struct{}

var _ validator.String = vrackServicesDhcpAssociationAttributeValidator{}

func (v vrackServicesDhcpAssociationAttributeValidator) Description(_ context.Context) string {
	return "must be set in each dedicated server interface association"
}

func (v vrackServicesDhcpAssociationAttributeValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

// ValidateString only runs for the associations written in the configuration: an omitted dhcp
// or association list has no element to validate. A value unknown at plan time is accepted.
func (v vrackServicesDhcpAssociationAttributeValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}

	resp.Diagnostics.AddAttributeError(
		req.Path,
		"Missing attribute in the dedicated server interface association",
		"Each dedicated server interface association requires both uuid and ip.",
	)
}
