package ovh

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/ovh/go-ovh/ovh"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/helpers"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/types"
	ovhtypes "github.com/ovh/terraform-provider-ovh/v2/ovh/types"
)

var (
	_ resource.ResourceWithConfigure   = (*vpsResource)(nil)
	_ resource.ResourceWithImportState = (*vpsResource)(nil)
)

func NewVpsResource() resource.Resource {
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
	resp.Schema = VpsResourceSchema(ctx)
}

func (r *vpsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Here we force the attribute "plan" to an empty array because it won't be fetched by the Read function.
	// If we don't do this, Terraform always shows a diff on the following plans (null => []), due to the
	// plan modifier RequiresReplace that initializes the attribute to its zero-value (an empty array).
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("plan"), ovhtypes.TfListNestedValue[PlanValue]{
		ListValue: basetypes.NewListValueMust(PlanValue{}.Type(ctx), make([]attr.Value, 0)),
	})...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("service_name"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}

func (r *vpsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data VpsModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create order and wait for service to be delivered
	order := data.ToOrder()
	if err := orderCreate(order, r.config, "vps", true, defaultOrderTimeout); err != nil {
		resp.Diagnostics.AddError("failed to create order", err.Error())
	}

	// Find service name from order
	orderID := order.Order.OrderId.ValueInt64()
	plans := []PlanValue{}
	resp.Diagnostics.Append(data.Plan.ElementsAs(ctx, &plans, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	serviceName, err := serviceNameFromOrder(r.config.OVHClient, orderID, plans[0].PlanCode.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("failed to retrieve service name", err.Error())
	}
	data.ServiceName = types.TfStringValue{
		StringValue: basetypes.NewStringValue(serviceName),
	}

	// Save early data into Terraform state, to make sure a reapply will not reorder a new VPS
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)

	// Update resource
	endpoint := "/vps/" + url.PathEscape(data.ServiceName.ValueString())
	if err := r.config.OVHClient.Put(endpoint, data.ToUpdate(), nil); err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error calling Put %s", endpoint),
			err.Error(),
		)
		return
	}

	// Update install options if needed
	if installOptionsHasBeenSet(data) {
		// Wait for any running VPS tasks to complete before rebuild
		if err := r.waitForVPSTasks(ctx, data.ServiceName.ValueString()); err != nil {
			resp.Diagnostics.AddError("Error waiting for VPS tasks", err.Error())
			return
		}

		endpoint := "/vps/" + url.PathEscape(data.ServiceName.ValueString()) + "/rebuild"
		if err := r.config.OVHClient.Post(endpoint, data.ToInstallOptions(), nil); err != nil {
			resp.Diagnostics.AddError(
				fmt.Sprintf("Error calling Post %s", endpoint),
				err.Error(),
			)
			return
		}

		// Wait for reinstallation to complete by polling the task returned by rebuild
		err := r.waitForVPSReinstall(ctx, data.ServiceName.ValueString())
		if err != nil {
			resp.Diagnostics.AddError(
				"Error fetching updated resource",
				err.Error(),
			)
			return
		}
	}

	// Read updated resource
	responseData, err := r.waitForVPSUpdate(ctx, serviceName, &data)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error fetching updated resource",
			err.Error(),
		)
		return
	}

	data.MergeWith(responseData)
	data.ID = data.ServiceName

	// Save data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *vpsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data VpsModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Read resource
	responseData, err := r.waitForVPSUpdate(ctx, data.ServiceName.ValueString(), &data)
	if err != nil {
		if helpers.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error fetching resource",
			err.Error(),
		)
		return
	}

	data.MergeWith(responseData)

	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *vpsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data, planData VpsModel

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

	// Update resource
	endpoint := "/vps/" + url.PathEscape(data.ServiceName.ValueString())
	if err := r.config.OVHClient.Put(endpoint, planData.ToUpdate(), nil); err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error calling Put %s", endpoint),
			err.Error(),
		)
		return
	}

	// Update install options if needed
	if installOptionsHasChanged(planData, data) {
		errorSummary, errorDetails := validateInstallOptions(planData, data)
		if errorSummary != "" {
			resp.Diagnostics.AddError(errorSummary, errorDetails)
			return
		}

		// Wait for any running VPS tasks to complete before rebuild
		if err := r.waitForVPSTasks(ctx, data.ServiceName.ValueString()); err != nil {
			resp.Diagnostics.AddError("Error waiting for VPS tasks", err.Error())
			return
		}

		endpoint := "/vps/" + url.PathEscape(data.ServiceName.ValueString()) + "/rebuild"
		if err := r.config.OVHClient.Post(endpoint, planData.ToInstallOptions(), nil); err != nil {
			resp.Diagnostics.AddError(
				fmt.Sprintf("Error calling Post %s", endpoint),
				err.Error(),
			)
			return
		}

		// Wait for reinstallation to complete by polling the task returned by rebuild
		err := r.waitForVPSReinstall(ctx, data.ServiceName.ValueString())
		if err != nil {
			resp.Diagnostics.AddError(
				"Error fetching updated resource",
				err.Error(),
			)
			return
		}
	}

	// Read updated resource
	responseData, err := r.waitForVPSUpdate(ctx, data.ServiceName.ValueString(), &planData)
	if err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error fetching updated resource %s", endpoint),
			err.Error(),
		)
		return
	}

	responseData.MergeWith(&planData)
	responseData.MergeWith(&data)

	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &responseData)...)
}

// waitForVPSTasks polls /vps/{serviceName}/tasks until no tasks are in "todo" or "doing" state.
// This prevents the 403 "Action not available while there are running tasks on the VPS" error
// when calling /rebuild while deliverVm or another task is still running.
func (r *vpsResource) waitForVPSTasks(ctx context.Context, serviceName string) error {
	type taskList []int64

	err := retry.RetryContext(ctx, 30*time.Minute, func() *retry.RetryError {
		var todoTasks, doingTasks taskList

		// Check for todo tasks
		endpoint := "/vps/" + url.PathEscape(serviceName) + "/tasks?state=todo"
		if err := r.config.OVHClient.Get(endpoint, &todoTasks); err != nil {
			return retry.NonRetryableError(fmt.Errorf("error calling GET %s: %w", endpoint, err))
		}

		// Check for doing tasks
		endpoint = "/vps/" + url.PathEscape(serviceName) + "/tasks?state=doing"
		if err := r.config.OVHClient.Get(endpoint, &doingTasks); err != nil {
			return retry.NonRetryableError(fmt.Errorf("error calling GET %s: %w", endpoint, err))
		}

		if len(todoTasks) == 0 && len(doingTasks) == 0 {
			return nil
		}

		return retry.RetryableError(fmt.Errorf("waiting for %d todo and %d doing VPS tasks to complete", len(todoTasks), len(doingTasks)))
	})

	return err
}

// waitForVPSReinstall polls the task returned by POST /vps/{serviceName}/rebuild
// until it reaches "done" state. This ensures we wait for the actual reinstall
// task to complete, not just the VPS state to become "running".
func (r *vpsResource) waitForVPSReinstall(ctx context.Context, serviceName string) error {
	type vpsTask struct {
		ID       int64  `json:"id"`
		State    string `json:"state"`
		Type     string `json:"type"`
		Progress int    `json:"progress"`
		Date     string `json:"date"`
	}

	err := retry.RetryContext(ctx, 30*time.Minute, func() *retry.RetryError {
		var task vpsTask
		endpoint := "/vps/" + url.PathEscape(serviceName) + "/tasks?state=doing"
		if err := r.config.OVHClient.Get(endpoint, &task); err != nil {
			// If the tasks endpoint returns 404 or empty, the task may be done
			var tasks []vpsTask
			endpoint = "/vps/" + url.PathEscape(serviceName) + "/tasks"
			if err := r.config.OVHClient.Get(endpoint, &tasks); err != nil {
				return retry.NonRetryableError(fmt.Errorf("error calling GET %s: %w", endpoint, err))
			}
			// Look for a reinstallVm task
			found := false
			for _, t := range tasks {
				if t.Type == "reinstallVm" {
					found = true
					task = t
					break
				}
			}
			if !found {
				// No reinstall task found, assume done
				return nil
			}
		}

		if task.State == "done" {
			return nil
		}
		if task.State == "error" || task.State == "cancelled" {
			return retry.NonRetryableError(fmt.Errorf("VPS reinstall task %d failed with state: %s", task.ID, task.State))
		}

		return retry.RetryableError(fmt.Errorf("waiting for VPS reinstall task %d to complete (state: %s)", task.ID, task.State))
	})

	return err
}

func installOptionsHasChanged(planData, data VpsModel) bool {
	return planData.ImageId.ValueString() != data.ImageId.ValueString() ||
		planData.PublicSSHKey.ValueString() != data.PublicSSHKey.ValueString()
}

func installOptionsHasBeenSet(data VpsModel) bool {
	return !data.ImageId.IsNull() || !data.PublicSSHKey.IsNull()
}

func validateInstallOptions(planData VpsModel, stateData VpsModel) (string, string) {
	summary := "Invalid VPS install options"
	// image_id is mandatory to call /vps/{serviceName}/rebuild
	if installOptionsHasBeenSet(planData) && planData.ImageId.IsNull() {
		return summary, "To define a public_ssh_key value, you have to also set a value for image_id"
	}

	detailsNonNull := "You cannot set to null a previously non-null value (%s)"
	// cannot set to null a previously non-null value
	if !stateData.ImageId.IsNull() && planData.ImageId.IsNull() {
		return summary, fmt.Sprintf(detailsNonNull, "image_id")
	}

	if !stateData.PublicSSHKey.IsNull() && planData.PublicSSHKey.IsNull() {
		return summary, fmt.Sprintf(detailsNonNull, "public_ssh_key")
	}

	return "", ""
}

func (r *vpsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data VpsModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	serviceName := data.ServiceName.ValueString()

	terminate := func() (string, error) {
		log.Printf("[DEBUG] Will terminate vps %s", serviceName)
		endpoint := fmt.Sprintf("/vps/%s/terminate", url.PathEscape(serviceName))
		if err := r.config.OVHClient.Post(endpoint, nil, nil); err != nil {
			if errOvh, ok := err.(*ovh.APIError); ok && (errOvh.Code == 404 || errOvh.Code == 460) {
				return "", nil
			}
			return "", fmt.Errorf("calling Post %s:\n\t %q", endpoint, err)
		}
		return serviceName, nil
	}

	confirmTerminate := func(token string) error {
		log.Printf("[DEBUG] Will confirm termination of vps %s", serviceName)
		endpoint := fmt.Sprintf("/vps/%s/confirmTermination", url.PathEscape(serviceName))
		if err := r.config.OVHClient.Post(endpoint, &ConfirmTerminationOpts{Token: token}, nil); err != nil {
			return fmt.Errorf("calling Post %s:\n\t %q", endpoint, err)
		}
		return nil
	}

	if err := orderDelete(r.config, terminate, confirmTerminate); err != nil {
		resp.Diagnostics.AddError("failed to delete resource", err.Error())
		return
	}
}

// waitForVPSUpdate fetches the given VPS 20 times in a loop, sleeping 1 min between each fetch. It is done to ensure that
// field `netbootMode` has been updated since it is not done synchronously.
func (r *vpsResource) waitForVPSUpdate(ctx context.Context, serviceName string, planData *VpsModel) (*VpsModel, error) {
	var responseData VpsModel

	err := retry.RetryContext(ctx, 20*time.Minute, func() *retry.RetryError {
		// Read updated resource
		endpoint := "/vps/" + url.PathEscape(serviceName)
		if err := r.config.OVHClient.Get(endpoint, &responseData); err != nil {
			return retry.NonRetryableError(fmt.Errorf("error calling GET %s: %w", endpoint, err))
		}

		// Update is succesfull, return
		if responseData.NetbootMode == planData.NetbootMode ||
			planData.NetbootMode.IsNull() ||
			planData.NetbootMode.IsUnknown() {
			return nil
		}

		return retry.RetryableError(errors.New("waiting for netbootMode to have its expected value"))
	})

	if err != nil {
		return nil, err
	}

	return &responseData, nil
}
