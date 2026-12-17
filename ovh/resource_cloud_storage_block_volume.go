package ovh

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/ovh/go-ovh/ovh"
	ovhtypes "github.com/ovh/terraform-provider-ovh/v2/ovh/types"
)

var (
	_ resource.Resource                     = (*cloudStorageBlockVolumeResource)(nil)
	_ resource.ResourceWithConfigure        = (*cloudStorageBlockVolumeResource)(nil)
	_ resource.ResourceWithImportState      = (*cloudStorageBlockVolumeResource)(nil)
	_ resource.ResourceWithConfigValidators = (*cloudStorageBlockVolumeResource)(nil)
	_ resource.ResourceWithValidateConfig   = (*cloudStorageBlockVolumeResource)(nil)
)

func NewCloudStorageBlockVolumeResource() resource.Resource {
	return &cloudStorageBlockVolumeResource{}
}

type cloudStorageBlockVolumeResource struct {
	config *Config
}

func (r *cloudStorageBlockVolumeResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloud_storage_block_volume"
}

func (r *cloudStorageBlockVolumeResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

var volumeMutableAttrs = MutableAttrs{
	Strings: []string{"name", "volume_type"},
	Int64s:  []string{"size"},
}

func (r *cloudStorageBlockVolumeResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Creates a block storage volume in a public cloud project using the publicCloud API.",
		Attributes: map[string]schema.Attribute{
			"service_name": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Optional:            true,
				Computed:            true,
				Description:         "Service name of the resource representing the id of the cloud project. If omitted, the OVH_CLOUD_PROJECT_SERVICE environment variable is used.",
				MarkdownDescription: "Service name of the resource representing the id of the cloud project. If omitted, the `OVH_CLOUD_PROJECT_SERVICE` environment variable is used.",
				PlanModifiers: []planmodifier.String{
					EnvDefaultString("OVH_CLOUD_PROJECT_SERVICE", true),
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Required:            true,
				Description:         "Volume name",
				MarkdownDescription: "Volume name",
			},
			"size": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Description:         "Size of the volume in GB. Required for an empty volume or one created from an image. Optional with create_from.backup_id or create_from.snapshot_id: when omitted, the volume gets the size of the source, and an explicit value must not be smaller than the source.",
				MarkdownDescription: "Size of the volume in GB. Required for an empty volume or one created from an image. Optional with `create_from.backup_id` or `create_from.snapshot_id`: when omitted, the volume gets the size of the source, and an explicit value must not be smaller than the source.",
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"region": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Required:            true,
				Description:         "Region where the volume will be created",
				MarkdownDescription: "Region where the volume will be created",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"availability_zone": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Optional:            true,
				Computed:            true,
				Description:         "Availability zone where the volume will be created",
				MarkdownDescription: "Availability zone where the volume will be created",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"volume_type": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Optional:            true,
				Computed:            true,
				Description:         "Volume type (CLASSIC, HIGH_SPEED, HIGH_SPEED_GEN2). Can be changed after creation (triggers online retype).",
				MarkdownDescription: "Volume type (`CLASSIC`, `HIGH_SPEED`, `HIGH_SPEED_GEN2`). Can be changed after creation (triggers online retype).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"encryption": schema.SingleNestedAttribute{
				Optional:            true,
				Computed:            true,
				Description:         "Encryption configuration for the volume. When omitted, the volume keeps the encryption that the API reports. With create_from.backup_id or create_from.snapshot_id, the source decides the encryption, customer-managed key included: leave this unset, as a value that differs from the source is replaced by the source one and fails the apply. A configured enabled or kms value that differs from the volume recreates the resource.",
				MarkdownDescription: "Encryption configuration for the volume. When omitted, the volume keeps the encryption that the API reports. With `create_from.backup_id` or `create_from.snapshot_id`, the source decides the encryption, customer-managed key included: leave this unset, as a value that differs from the source is replaced by the source one and fails the apply. **A configured `enabled` or `kms` value that differs from the volume recreates the resource.**",
				// RequiresReplace sits on the leaves: an object-level one runs before the nested
				// UseStateForUnknown and sees the computed kms as unknown on every in-place change.
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.UseStateForUnknown(),
				},
				Attributes: map[string]schema.Attribute{
					"enabled": schema.BoolAttribute{
						Optional:            true,
						Computed:            true,
						Description:         "Whether the volume is encrypted at rest with LUKS. Changing this value recreates the resource.",
						MarkdownDescription: "Whether the volume is encrypted at rest with LUKS. **Changing this value recreates the resource.**",
						PlanModifiers: []planmodifier.Bool{
							boolplanmodifier.UseStateForUnknown(),
							boolplanmodifier.RequiresReplace(),
						},
					},
					"kms": schema.SingleNestedAttribute{
						Optional:            true,
						Computed:            true,
						Description:         "Customer-managed key (CMK) reference used to encrypt the volume. When omitted, it holds the key of the volume, for example the key inherited from a source backup or snapshot. Removing it from the configuration plans no change. A configured key that differs from the key of the volume recreates the resource.",
						MarkdownDescription: "Customer-managed key (CMK) reference used to encrypt the volume. When omitted, it holds the key of the volume, for example the key inherited from a source backup or snapshot. Removing it from the configuration plans no change. **A configured key that differs from the key of the volume recreates the resource.**",
						PlanModifiers: []planmodifier.Object{
							objectplanmodifier.UseStateForUnknown(),
							objectplanmodifier.RequiresReplaceIfConfigured(),
						},
						Attributes: map[string]schema.Attribute{
							"domain_id": schema.StringAttribute{
								CustomType:          ovhtypes.TfStringType{},
								Optional:            true,
								Computed:            true,
								Description:         "OKMS domain ID owning the service key",
								MarkdownDescription: "OKMS domain ID owning the service key",
								PlanModifiers: []planmodifier.String{
									stringplanmodifier.UseStateForUnknown(),
									stringplanmodifier.RequiresReplaceIfConfigured(),
								},
							},
							"service_key_id": schema.StringAttribute{
								CustomType:          ovhtypes.TfStringType{},
								Optional:            true,
								Computed:            true,
								Description:         "OKMS service key ID used to encrypt the volume",
								MarkdownDescription: "OKMS service key ID used to encrypt the volume",
								PlanModifiers: []planmodifier.String{
									stringplanmodifier.UseStateForUnknown(),
									stringplanmodifier.RequiresReplaceIfConfigured(),
								},
							},
						},
					},
				},
			},
			"create_from": schema.SingleNestedAttribute{
				Optional:            true,
				Description:         "Source to create the volume from (e.g. restore from a backup). Set at most one of backup_id, snapshot_id and image_id. Changing this value recreates the resource.",
				MarkdownDescription: "Source to create the volume from (e.g. restore from a backup). Set at most one of `backup_id`, `snapshot_id` and `image_id`. **Changing this value recreates the resource.**",
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.RequiresReplace(),
				},
				Attributes: map[string]schema.Attribute{
					"backup_id": schema.StringAttribute{
						CustomType:          ovhtypes.TfStringType{},
						Optional:            true,
						Description:         "Identifier of a backup to restore the volume from. size and volume_type default to the source values, and encryption follows the source.",
						MarkdownDescription: "Identifier of a backup to restore the volume from. `size` and `volume_type` default to the source values, and `encryption` follows the source.",
					},
					"snapshot_id": schema.StringAttribute{
						CustomType:          ovhtypes.TfStringType{},
						Optional:            true,
						Description:         "Identifier of a snapshot to create the volume from. size and volume_type default to the source values, and encryption follows the source.",
						MarkdownDescription: "Identifier of a snapshot to create the volume from. `size` and `volume_type` default to the source values, and `encryption` follows the source.",
					},
					"image_id": schema.StringAttribute{
						CustomType:          ovhtypes.TfStringType{},
						Optional:            true,
						Description:         "UUID of a Glance image to create the volume from. The resulting volume will be bootable. volume_type and size are required when using this field.",
						MarkdownDescription: "UUID of a Glance image to create the volume from. The resulting volume will be bootable. `volume_type` and `size` are required when using this field.",
						Validators: []validator.String{
							stringvalidator.AlsoRequires(path.MatchRoot("size")),
						},
					},
				},
			},
			"force_destroy": cloudForceDestroyAttribute("deletes the snapshots of the volume"),
			"id": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Computed:            true,
				Description:         "Volume ID",
				MarkdownDescription: "Volume ID",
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
					UnknownDuringUpdateStringModifier(volumeMutableAttrs),
				},
			},
			"created_at": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Computed:            true,
				Description:         "Creation date of the volume",
				MarkdownDescription: "Creation date of the volume",
			},
			"updated_at": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Computed:            true,
				Description:         "Last update date of the volume",
				MarkdownDescription: "Last update date of the volume",
				PlanModifiers: []planmodifier.String{
					UnknownDuringUpdateStringModifier(volumeMutableAttrs),
				},
			},
			"resource_status": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Computed:            true,
				Description:         "Volume readiness in the system (CREATING, DELETING, ERROR, OUT_OF_SYNC, READY, UPDATING)",
				MarkdownDescription: "Volume readiness in the system (CREATING, DELETING, ERROR, OUT_OF_SYNC, READY, UPDATING)",
				PlanModifiers: []planmodifier.String{
					OutOfSyncPlanModifier(),
				},
			},
			// targetSpec fields are exposed at root: `name`, `size`, `region`
			"current_state": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "Current state of the block storage volume",
				PlanModifiers: []planmodifier.Object{
					UnknownDuringUpdateObjectModifier(volumeMutableAttrs),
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
						Description:         "Volume name",
						MarkdownDescription: "Volume name",
					},
					"size": schema.Int64Attribute{
						Computed:            true,
						Description:         "Size of the volume in GB",
						MarkdownDescription: "Size of the volume in GB",
					},
					"volume_type": schema.StringAttribute{
						CustomType:          ovhtypes.TfStringType{},
						Computed:            true,
						Description:         "Volume type (CLASSIC, HIGH_SPEED, HIGH_SPEED_GEN2)",
						MarkdownDescription: "Volume type (`CLASSIC`, `HIGH_SPEED`, `HIGH_SPEED_GEN2`)",
					},
					"bootable": schema.BoolAttribute{
						Computed:            true,
						Description:         "Whether the volume is bootable",
						MarkdownDescription: "Whether the volume is bootable",
					},
					"encryption": schema.SingleNestedAttribute{
						Computed:            true,
						Description:         "Encryption configuration of the volume",
						MarkdownDescription: "Encryption configuration of the volume",
						Attributes: map[string]schema.Attribute{
							"enabled": schema.BoolAttribute{
								Computed:            true,
								Description:         "Whether the volume is encrypted at rest with LUKS",
								MarkdownDescription: "Whether the volume is encrypted at rest with LUKS",
							},
							"kms": schema.SingleNestedAttribute{
								Computed:            true,
								Description:         "Customer-managed key (CMK) reference used to encrypt the volume",
								MarkdownDescription: "Customer-managed key (CMK) reference used to encrypt the volume",
								Attributes: map[string]schema.Attribute{
									"domain_id": schema.StringAttribute{
										CustomType:          ovhtypes.TfStringType{},
										Computed:            true,
										Description:         "OKMS domain ID owning the service key",
										MarkdownDescription: "OKMS domain ID owning the service key",
									},
									"service_key_id": schema.StringAttribute{
										CustomType:          ovhtypes.TfStringType{},
										Computed:            true,
										Description:         "OKMS service key ID used to encrypt the volume",
										MarkdownDescription: "OKMS service key ID used to encrypt the volume",
									},
								},
							},
						},
					},
					"status": schema.StringAttribute{
						CustomType:          ovhtypes.TfStringType{},
						Computed:            true,
						Description:         "Volume status (AVAILABLE, IN_USE, CREATING, DELETING, ATTACHING, DETACHING, EXTENDING, ERROR, ERROR_DELETING, ERROR_BACKING_UP, ERROR_RESTORING, ERROR_EXTENDING)",
						MarkdownDescription: "Volume status (`AVAILABLE`, `IN_USE`, `CREATING`, `DELETING`, `ATTACHING`, `DETACHING`, `EXTENDING`, `ERROR`, `ERROR_DELETING`, `ERROR_BACKING_UP`, `ERROR_RESTORING`, `ERROR_EXTENDING`)",
					},
					"attached_instances": schema.ListNestedAttribute{
						Computed:            true,
						Description:         "Instances currently attached to this volume",
						MarkdownDescription: "Instances currently attached to this volume",
						NestedObject: schema.NestedAttributeObject{
							Attributes: map[string]schema.Attribute{
								"id": schema.StringAttribute{
									CustomType:          ovhtypes.TfStringType{},
									Computed:            true,
									Description:         "Identifier of the attached instance",
									MarkdownDescription: "Identifier of the attached instance",
								},
							},
						},
					},
				},
			},
		},
	}
}

// A null or unknown create_from matches as itself in these path expressions and counts as not
// configured or not yet known, so a volume without a source is checked on size alone.
func (r *cloudStorageBlockVolumeResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.AtLeastOneOf(
			path.MatchRoot("size"),
			path.MatchRoot("create_from").AtName("backup_id"),
			path.MatchRoot("create_from").AtName("snapshot_id"),
		),
		resourcevalidator.Conflicting(
			path.MatchRoot("create_from").AtName("backup_id"),
			path.MatchRoot("create_from").AtName("snapshot_id"),
			path.MatchRoot("create_from").AtName("image_id"),
		),
	}
}

// ValidateConfig only warns: an encryption that matches the source still applies.
func (r *cloudStorageBlockVolumeResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var encryption, createFrom types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("encryption"), &encryption)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("create_from"), &createFrom)...)
	if resp.Diagnostics.HasError() || encryption.IsNull() || createFrom.IsNull() || createFrom.IsUnknown() {
		return
	}

	createFromAttributes := createFrom.Attributes()
	for _, sourceAttributeName := range []string{"backup_id", "snapshot_id"} {
		sourceID, isDeclared := createFromAttributes[sourceAttributeName]
		if !isDeclared || sourceID.IsNull() {
			continue
		}

		resp.Diagnostics.AddAttributeWarning(
			path.Root("encryption"),
			"Encryption is decided by the source",
			fmt.Sprintf("With create_from.%s, the source decides the encryption of the new volume, customer-managed key included. "+
				"A value that differs from the source fails the apply. Remove the encryption block.", sourceAttributeName),
		)
		return
	}
}

func (r *cloudStorageBlockVolumeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	splits := strings.Split(req.ID, "/")
	if len(splits) != 2 {
		resp.Diagnostics.AddError("Given ID is malformed", "ID must be formatted like the following: <service_name>/<volume_id>")
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("service_name"), splits[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), splits[1])...)
}

func (r *cloudStorageBlockVolumeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data CloudStorageBlockVolumeModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	createPayload := data.ToCreate()

	endpoint := "/v2/publicCloud/project/" + url.PathEscape(data.ServiceName.ValueString()) + "/storage/block/volume"

	var responseData CloudStorageBlockVolumeAPIResponse
	if err := r.config.OVHClient.Post(endpoint, createPayload, &responseData); err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error calling Post %s", endpoint),
			err.Error(),
		)
		return
	}

	// Save state immediately so the resource ID is tracked even if the workflow fails
	data.MergeWith(ctx, &responseData)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)

	// Wait for volume to be READY
	_, err := r.waitForVolumeReady(ctx, data.ServiceName.ValueString(), responseData.Id)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error waiting for block storage to be ready",
			err.Error(),
		)
		return
	}

	// Read final state
	endpoint = "/v2/publicCloud/project/" + url.PathEscape(data.ServiceName.ValueString()) + "/storage/block/volume/" + url.PathEscape(responseData.Id)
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

func (r *cloudStorageBlockVolumeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data CloudStorageBlockVolumeModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := "/v2/publicCloud/project/" + url.PathEscape(data.ServiceName.ValueString()) + "/storage/block/volume/" + url.PathEscape(data.Id.ValueString())

	var responseData CloudStorageBlockVolumeAPIResponse
	if err := r.config.OVHClient.Get(endpoint, &responseData); err != nil {
		if errOvh, ok := err.(*ovh.APIError); ok && errOvh.Code == 404 {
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

func (r *cloudStorageBlockVolumeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data, planData CloudStorageBlockVolumeModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &planData)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	updatePayload := planData.ToUpdate(data.Checksum.ValueString())

	endpoint := "/v2/publicCloud/project/" + url.PathEscape(data.ServiceName.ValueString()) + "/storage/block/volume/" + url.PathEscape(data.Id.ValueString())

	var responseData CloudStorageBlockVolumeAPIResponse
	if !onlyForceDestroyChanged(planData.ForceDestroy, data.ForceDestroy, updatePayload, data.ToUpdate(data.Checksum.ValueString())) {
		if err := r.config.OVHClient.Put(endpoint, updatePayload, &responseData); err != nil {
			resp.Diagnostics.AddError(
				fmt.Sprintf("Error calling Put %s", endpoint),
				err.Error(),
			)
			return
		}

		// Wait for volume to be READY
		_, err := r.waitForVolumeReady(ctx, data.ServiceName.ValueString(), data.Id.ValueString())
		if err != nil {
			resp.Diagnostics.AddError(
				"Error waiting for block storage to be ready after update",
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

func (r *cloudStorageBlockVolumeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data CloudStorageBlockVolumeModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := "/v2/publicCloud/project/" + url.PathEscape(data.ServiceName.ValueString()) + "/storage/block/volume/" + url.PathEscape(data.Id.ValueString())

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
		Refresh: func() (interface{}, string, error) {
			res := &CloudStorageBlockVolumeAPIResponse{}
			endpoint := "/v2/publicCloud/project/" + url.PathEscape(data.ServiceName.ValueString()) + "/storage/block/volume/" + url.PathEscape(data.Id.ValueString())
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
			"Error waiting for block storage volume to be deleted",
			err.Error(),
		)
	}
}

func (r *cloudStorageBlockVolumeResource) waitForVolumeReady(ctx context.Context, serviceName, volumeId string) (interface{}, error) {
	stateConf := &retry.StateChangeConf{
		Pending: []string{"CREATING", "UPDATING", "PENDING", "OUT_OF_SYNC"},
		Target:  []string{"READY"},
		Refresh: func() (interface{}, string, error) {
			res := &CloudStorageBlockVolumeAPIResponse{}
			endpoint := "/v2/publicCloud/project/" + url.PathEscape(serviceName) + "/storage/block/volume/" + url.PathEscape(volumeId)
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
