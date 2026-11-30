package ovh

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/objectvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/ovh/go-ovh/ovh"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/helpers"
	ovhtypes "github.com/ovh/terraform-provider-ovh/v2/ovh/types"
)

var (
	_ resource.Resource                = (*cloudStorageFileShareResource)(nil)
	_ resource.ResourceWithConfigure   = (*cloudStorageFileShareResource)(nil)
	_ resource.ResourceWithImportState = (*cloudStorageFileShareResource)(nil)

	_ resource.ResourceWithConfigValidators = (*cloudStorageFileShareResource)(nil)
)

func NewCloudStorageFileShareResource() resource.Resource {
	return &cloudStorageFileShareResource{}
}

type cloudStorageFileShareResource struct {
	config *Config
}

func (r *cloudStorageFileShareResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloud_storage_file_share"
}

func (r *cloudStorageFileShareResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *cloudStorageFileShareResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.Conflicting(
			path.MatchRoot("network"),
			path.MatchRoot("share_network_id"),
		),
		resourcevalidator.AtLeastOneOf(
			path.MatchRoot("network"),
			path.MatchRoot("share_network_id"),
			path.MatchRoot("create_from"),
		),
	}
}

var fileShareMutableAttrs = MutableAttrs{
	Strings: []string{"name", "description"},
	Int64s:  []string{"size"},
}

func (r *cloudStorageFileShareResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Creates a file storage share (NFS) in a public cloud project using the publicCloud API.",
		Attributes: map[string]schema.Attribute{
			"service_name": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Required:            true,
				Description:         "Service name of the resource representing the id of the cloud project",
				MarkdownDescription: "Service name of the resource representing the id of the cloud project",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Required:            true,
				Description:         "File share name",
				MarkdownDescription: "File share name",
			},
			"size": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Description:         "Size of the file share in GB. Required unless create_from is set; when omitted with create_from, the snapshot size is used",
				MarkdownDescription: "Size of the file share in GB. Required unless `create_from` is set; when omitted with `create_from`, the snapshot size is used",
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"region": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Required:            true,
				Description:         "Region where the file share will be created",
				MarkdownDescription: "Region where the file share will be created",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"protocol": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Required:            true,
				Description:         "File share protocol (NFS)",
				MarkdownDescription: "File share protocol (`NFS`)",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"share_type": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Optional:            true,
				Computed:            true,
				Description:         "File share type (e.g. STANDARD_1AZ). Required unless create_from is set; with create_from, the type of the snapshot's source file share is used",
				MarkdownDescription: "File share type (e.g. `STANDARD_1AZ`). Required unless `create_from` is set; with `create_from`, the type of the snapshot's source file share is used",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"share_network_id": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Optional:            true,
				Computed:            true,
				Description:         "ID of a pre-existing share network to attach the file share to. Conflicts with network; one of them is required unless create_from is set. With network, the ID of the share network the API reuses or creates. When omitted with create_from, the share network of the snapshot's source file share is used",
				MarkdownDescription: "ID of a pre-existing share network to attach the file share to. Conflicts with `network`; one of them is required unless `create_from` is set. With `network`, the ID of the share network the API reuses or creates. When omitted with `create_from`, the share network of the snapshot's source file share is used",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"network": schema.SingleNestedAttribute{
				Optional:            true,
				Computed:            true,
				Description:         "Private network and subnet of the file share's share network. The API reuses the share network it created for another file share on that subnet. Without one, it creates a share network on that subnet, named like the file share. Conflicts with share_network_id; one of them is required unless create_from is set. The share network is deleted with the last file share that uses it. When omitted with create_from, the network of the snapshot's source file share is used. Changing this value recreates the resource.",
				MarkdownDescription: "Private network and subnet of the file share's share network. The API reuses the share network it created for another file share on that subnet. Without one, it creates a share network on that subnet, named like the file share. Conflicts with `share_network_id`; one of them is required unless `create_from` is set. The share network is deleted with the last file share that uses it. When omitted with `create_from`, the network of the snapshot's source file share is used. **Changing this value recreates the resource.**",
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.Object{
					objectvalidator.AlsoRequires(path.MatchRelative().AtName("subnet_id")),
				},
				// RequiresReplace sits on each field, not on the object: an object-level
				// one would see the unknown computed id and replace when id is omitted.
				Attributes: map[string]schema.Attribute{
					"id": schema.StringAttribute{
						CustomType:          ovhtypes.TfStringType{},
						Optional:            true,
						Computed:            true,
						Description:         "ID of the private network of subnet_id. When omitted, the network of subnet_id is used",
						MarkdownDescription: "ID of the private network of `subnet_id`. When omitted, the network of `subnet_id` is used",
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
							stringplanmodifier.RequiresReplaceIfConfigured(),
						},
					},
					// Not Required, which AlsoRequires enforces instead: Terraform proposes a
					// null object when the prior one holds a non-computed attribute, and that
					// would drop the network a create_from share takes from its source.
					"subnet_id": schema.StringAttribute{
						CustomType:          ovhtypes.TfStringType{},
						Optional:            true,
						Computed:            true,
						Description:         "ID of the subnet of the share network to reuse or create. Required when network is set",
						MarkdownDescription: "ID of the subnet of the share network to reuse or create. Required when `network` is set",
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.RequiresReplace(),
						},
					},
				},
			},
			"create_from": schema.SingleNestedAttribute{
				Optional:            true,
				Description:         "Source to create the file share from. Changing this value recreates the resource.",
				MarkdownDescription: "Source to create the file share from. **Changing this value recreates the resource.**",
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.RequiresReplace(),
				},
				Attributes: map[string]schema.Attribute{
					"snapshot_id": schema.StringAttribute{
						CustomType:          ovhtypes.TfStringType{},
						Required:            true,
						Description:         "Identifier of an available file share snapshot of the same project and region to create the file share from",
						MarkdownDescription: "Identifier of an available file share snapshot of the same project and region to create the file share from",
					},
				},
			},
			"availability_zone": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Optional:            true,
				Computed:            true,
				Description:         "The availability zone where the file share will be created",
				MarkdownDescription: "The availability zone where the file share will be created",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"encryption": schema.SingleNestedAttribute{
				Optional:            true,
				Computed:            true,
				Description:         "Encryption configuration for the file share. Set at creation only; with create_from, the encryption of the snapshot's source file share is used. Changing this value recreates the resource.",
				MarkdownDescription: "Encryption configuration for the file share. Set at creation only; with `create_from`, the encryption of the snapshot's source file share is used. **Changing this value recreates the resource.**",
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.UseStateForUnknown(),
					objectplanmodifier.RequiresReplace(),
				},
				Attributes: map[string]schema.Attribute{
					"enabled": schema.BoolAttribute{
						Optional:            true,
						Computed:            true,
						Description:         "Whether the file share is encrypted at rest with LUKS",
						MarkdownDescription: "Whether the file share is encrypted at rest with LUKS",
						PlanModifiers: []planmodifier.Bool{
							boolplanmodifier.UseStateForUnknown(),
							boolplanmodifier.RequiresReplace(),
						},
					},
				},
			},
			"description": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Optional:            true,
				Computed:            true,
				Description:         "File share description",
				MarkdownDescription: "File share description",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"force_destroy": cloudForceDestroyAttribute("deletes the snapshots of the file storage"),
			"id": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Computed:            true,
				Description:         "File share ID",
				MarkdownDescription: "File share ID",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"checksum": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Computed:            true,
				Description:         "Computed hash representing the current target specification value",
				MarkdownDescription: "Computed hash representing the current target specification value",
				PlanModifiers: []planmodifier.String{
					UnknownDuringUpdateStringModifier(fileShareMutableAttrs),
				},
			},
			"created_at": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Computed:            true,
				Description:         "Creation date of the file share",
				MarkdownDescription: "Creation date of the file share",
			},
			"updated_at": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Computed:            true,
				Description:         "Last update date of the file share",
				MarkdownDescription: "Last update date of the file share",
				PlanModifiers: []planmodifier.String{
					UnknownDuringUpdateStringModifier(fileShareMutableAttrs),
				},
			},
			"resource_status": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Computed:            true,
				Description:         "File share readiness in the system (CREATING, DELETING, ERROR, OUT_OF_SYNC, READY, UPDATING)",
				MarkdownDescription: "File share readiness in the system (CREATING, DELETING, ERROR, OUT_OF_SYNC, READY, UPDATING)",
				PlanModifiers: []planmodifier.String{
					OutOfSyncPlanModifier(),
				},
			},
			"current_state": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "Current state of the file storage share",
				PlanModifiers: []planmodifier.Object{
					UnknownDuringUpdateObjectModifier(fileShareMutableAttrs),
				},
				Attributes: map[string]schema.Attribute{
					"location": schema.SingleNestedAttribute{
						Computed:    true,
						Description: "Current location",
						Attributes: map[string]schema.Attribute{
							"region": schema.StringAttribute{
								CustomType:          ovhtypes.TfStringType{},
								Computed:            true,
								Description:         "Region",
								MarkdownDescription: "Region",
							},
							"availability_zone": schema.StringAttribute{
								CustomType:          ovhtypes.TfStringType{},
								Computed:            true,
								Description:         "Availability zone",
								MarkdownDescription: "Availability zone",
							},
						},
					},
					"name": schema.StringAttribute{
						CustomType:          ovhtypes.TfStringType{},
						Computed:            true,
						Description:         "File share name",
						MarkdownDescription: "File share name",
					},
					"description": schema.StringAttribute{
						CustomType:          ovhtypes.TfStringType{},
						Computed:            true,
						Description:         "File share description",
						MarkdownDescription: "File share description",
					},
					"size": schema.Int64Attribute{
						Computed:            true,
						Description:         "Size of the file share in GB",
						MarkdownDescription: "Size of the file share in GB",
					},
					"status": schema.StringAttribute{
						CustomType:          ovhtypes.TfStringType{},
						Computed:            true,
						Description:         "File share status as reported by the infrastructure (AVAILABLE, CREATING, EXTENDING, ERROR, ...)",
						MarkdownDescription: "File share status as reported by the infrastructure (`AVAILABLE`, `CREATING`, `EXTENDING`, `ERROR`, ...)",
					},
					"protocol": schema.StringAttribute{
						CustomType:          ovhtypes.TfStringType{},
						Computed:            true,
						Description:         "File share protocol",
						MarkdownDescription: "File share protocol",
					},
					"share_type": schema.StringAttribute{
						CustomType:          ovhtypes.TfStringType{},
						Computed:            true,
						Description:         "File share type",
						MarkdownDescription: "File share type",
					},
					"share_network_id": schema.StringAttribute{
						CustomType:          ovhtypes.TfStringType{},
						Computed:            true,
						Description:         "ID of the share network the file share is attached to",
						MarkdownDescription: "ID of the share network the file share is attached to",
					},
					"encryption": schema.SingleNestedAttribute{
						Computed:            true,
						Description:         "Encryption configuration of the file share",
						MarkdownDescription: "Encryption configuration of the file share",
						Attributes: map[string]schema.Attribute{
							"enabled": schema.BoolAttribute{
								Computed:            true,
								Description:         "Whether the file share is encrypted at rest with LUKS",
								MarkdownDescription: "Whether the file share is encrypted at rest with LUKS",
							},
						},
					},
					"export_locations": schema.ListNestedAttribute{
						Computed:    true,
						Description: "Export locations for the file share",
						NestedObject: schema.NestedAttributeObject{
							Attributes: map[string]schema.Attribute{
								"path": schema.StringAttribute{
									CustomType:          ovhtypes.TfStringType{},
									Computed:            true,
									Description:         "Export path",
									MarkdownDescription: "Export path",
								},
								"preferred": schema.BoolAttribute{
									Computed:            true,
									Description:         "Whether this is the preferred export location",
									MarkdownDescription: "Whether this is the preferred export location",
								},
							},
						},
					},
					"capabilities": schema.ListNestedAttribute{
						Computed:    true,
						Description: "Action-availability flags derived from the file share status",
						NestedObject: schema.NestedAttributeObject{
							Attributes: map[string]schema.Attribute{
								"name": schema.StringAttribute{
									CustomType:          ovhtypes.TfStringType{},
									Computed:            true,
									Description:         "Capability name",
									MarkdownDescription: "Capability name",
								},
								"enabled": schema.BoolAttribute{
									Computed:            true,
									Description:         "Whether the capability is enabled",
									MarkdownDescription: "Whether the capability is enabled",
								},
								"reason": schema.StringAttribute{
									CustomType:          ovhtypes.TfStringType{},
									Computed:            true,
									Description:         "Reason why the capability is disabled",
									MarkdownDescription: "Reason why the capability is disabled",
								},
							},
						},
					},
					"attachments": schema.ListNestedAttribute{
						Computed:            true,
						Description:         "Instances that declare the file share in their shares list",
						MarkdownDescription: "Instances that declare the file share in their `shares` list",
						NestedObject: schema.NestedAttributeObject{
							Attributes: map[string]schema.Attribute{
								"id": schema.StringAttribute{
									CustomType:          ovhtypes.TfStringType{},
									Computed:            true,
									Description:         "Instance ID",
									MarkdownDescription: "Instance ID",
								},
								"access_level": schema.StringAttribute{
									CustomType:          ovhtypes.TfStringType{},
									Computed:            true,
									Description:         "Access level the instance declares for the file share (READ_WRITE, READ_ONLY)",
									MarkdownDescription: "Access level the instance declares for the file share (`READ_WRITE`, `READ_ONLY`)",
								},
							},
						},
					},
				},
			},
		},
	}
}

func (r *cloudStorageFileShareResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	splits := strings.Split(req.ID, "/")
	if len(splits) != 2 {
		resp.Diagnostics.AddError("Given ID is malformed", "ID must be formatted like the following: <service_name>/<file_share_id>")
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("service_name"), splits[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), splits[1])...)
}

func (r *cloudStorageFileShareResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data CloudStorageFileShareModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	createPayload := data.ToCreate(ctx)

	endpoint := "/v2/publicCloud/project/" + url.PathEscape(data.ServiceName.ValueString()) + "/storage/file/share"

	var responseData CloudStorageFileShareAPIResponse
	if err := r.config.OVHClient.Post(endpoint, createPayload, &responseData); err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error calling Post %s", endpoint),
			err.Error(),
		)
		return
	}

	attributesReplacedBySnapshotSource := data.attributesReplacedBySnapshotSource(&responseData)

	// Save state immediately so the resource ID is tracked even if the workflow fails
	data.MergeWith(ctx, &responseData)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)

	if len(attributesReplacedBySnapshotSource) > 0 {
		resp.Diagnostics.AddError(
			"Configured values replaced by the snapshot's source file share",
			"The file share was created from a snapshot and took these values from the snapshot's source file share: "+
				strings.Join(attributesReplacedBySnapshotSource, "; ")+
				". Remove these attributes from the configuration or set them to the source values.",
		)
		return
	}

	// Wait for file share to be READY
	_, err := r.waitForFileShareReady(ctx, data.ServiceName.ValueString(), responseData.Id)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error waiting for file storage share to be ready",
			err.Error(),
		)
		return
	}

	// Read final state
	endpoint = "/v2/publicCloud/project/" + url.PathEscape(data.ServiceName.ValueString()) + "/storage/file/share/" + url.PathEscape(responseData.Id)
	if err := r.config.OVHClient.Get(endpoint, &responseData); err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error calling Get %s", endpoint),
			err.Error(),
		)
		return
	}

	data.MergeWith(ctx, &responseData)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *cloudStorageFileShareResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data CloudStorageFileShareModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := "/v2/publicCloud/project/" + url.PathEscape(data.ServiceName.ValueString()) + "/storage/file/share/" + url.PathEscape(data.Id.ValueString())

	var responseData CloudStorageFileShareAPIResponse
	if err := r.config.OVHClient.Get(endpoint, &responseData); err != nil {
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

	data.MergeWith(ctx, &responseData)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *cloudStorageFileShareResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data, planData CloudStorageFileShareModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &planData)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	updatePayload := planData.ToUpdate(ctx, data.Checksum.ValueString())

	endpoint := "/v2/publicCloud/project/" + url.PathEscape(data.ServiceName.ValueString()) + "/storage/file/share/" + url.PathEscape(data.Id.ValueString())

	var responseData CloudStorageFileShareAPIResponse
	if !onlyForceDestroyChanged(planData.ForceDestroy, data.ForceDestroy, updatePayload, data.ToUpdate(ctx, data.Checksum.ValueString())) {
		if err := r.config.OVHClient.Put(endpoint, updatePayload, &responseData); err != nil {
			resp.Diagnostics.AddError(
				fmt.Sprintf("Error calling Put %s", endpoint),
				err.Error(),
			)
			return
		}

		// Wait for file share to be READY
		_, err := r.waitForFileShareReady(ctx, data.ServiceName.ValueString(), data.Id.ValueString())
		if err != nil {
			resp.Diagnostics.AddError(
				"Error waiting for file storage share to be ready after update",
				err.Error(),
			)
			return
		}
	}

	// Read final state
	if err := r.config.OVHClient.Get(endpoint, &responseData); err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error calling Get %s", endpoint),
			err.Error(),
		)
		return
	}

	planData.MergeWith(ctx, &responseData)

	resp.Diagnostics.Append(resp.State.Set(ctx, &planData)...)
}

func (r *cloudStorageFileShareResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data CloudStorageFileShareModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := "/v2/publicCloud/project/" + url.PathEscape(data.ServiceName.ValueString()) + "/storage/file/share/" + url.PathEscape(data.Id.ValueString())

	if err := r.config.OVHClient.Delete(endpoint+cloudForceDestroyQuery(data.ForceDestroy), nil); err != nil {
		if errOvh, ok := err.(*ovh.APIError); ok && errOvh.Code == 404 {
			return
		}
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error calling Delete %s", endpoint),
			err.Error(),
		)
		return
	}

	// Wait for deletion to complete
	stateConf := &retry.StateChangeConf{
		Pending: []string{"DELETING"},
		Target:  []string{"DELETED"},
		Refresh: func() (any, string, error) {
			res := &CloudStorageFileShareAPIResponse{}
			endpoint := "/v2/publicCloud/project/" + url.PathEscape(data.ServiceName.ValueString()) + "/storage/file/share/" + url.PathEscape(data.Id.ValueString())
			err := r.config.OVHClient.GetWithContext(ctx, endpoint, res)
			if err != nil {
				if errOvh, ok := err.(*ovh.APIError); ok && errOvh.Code == 404 {
					return res, "DELETED", nil
				}
				return res, "", err
			}
			return res, res.ResourceStatus, nil
		},
		Timeout:    20 * time.Minute,
		Delay:      10 * time.Second,
		MinTimeout: 5 * time.Second,
	}

	if _, err := stateConf.WaitForStateContext(ctx); err != nil {
		resp.Diagnostics.AddError(
			"Error waiting for file storage share to be deleted",
			err.Error(),
		)
	}
}

func (r *cloudStorageFileShareResource) waitForFileShareReady(ctx context.Context, serviceName, fileShareId string) (any, error) {
	stateConf := &retry.StateChangeConf{
		Pending: []string{"CREATING", "UPDATING", "PENDING", "OUT_OF_SYNC"},
		Target:  []string{"READY"},
		Refresh: func() (any, string, error) {
			res := &CloudStorageFileShareAPIResponse{}
			endpoint := "/v2/publicCloud/project/" + url.PathEscape(serviceName) + "/storage/file/share/" + url.PathEscape(fileShareId)
			err := r.config.OVHClient.GetWithContext(ctx, endpoint, res)
			if err != nil {
				return res, "", err
			}
			return res, res.ResourceStatus, nil
		},
		Timeout:    20 * time.Minute,
		Delay:      10 * time.Second,
		MinTimeout: 5 * time.Second,
	}

	return stateConf.WaitForStateContext(ctx)
}
