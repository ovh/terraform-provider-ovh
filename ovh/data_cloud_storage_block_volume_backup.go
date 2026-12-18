package ovh

import (
	"context"
	"fmt"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ovhtypes "github.com/ovh/terraform-provider-ovh/v2/ovh/types"
)

var _ datasource.DataSourceWithConfigure = (*cloudStorageBlockVolumeBackupDataSource)(nil)

func NewCloudStorageBlockVolumeBackupDataSource() datasource.DataSource {
	return &cloudStorageBlockVolumeBackupDataSource{}
}

type cloudStorageBlockVolumeBackupDataSource struct {
	config *Config
}

func (d *cloudStorageBlockVolumeBackupDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloud_storage_block_volume_backup"
}

func (d *cloudStorageBlockVolumeBackupDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	config, ok := req.ProviderData.(*Config)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *Config, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	d.config = config
}

func (d *cloudStorageBlockVolumeBackupDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description:         "Get a block storage volume backup in a public cloud project.",
		MarkdownDescription: "Get a block storage volume backup in a public cloud project.",
		Attributes: map[string]schema.Attribute{
			"service_name": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Optional:            true,
				Computed:            true,
				Description:         "Service name of the resource representing the id of the cloud project. If omitted, the OVH_CLOUD_PROJECT_SERVICE environment variable is used.",
				MarkdownDescription: "Service name of the resource representing the id of the cloud project. If omitted, the `OVH_CLOUD_PROJECT_SERVICE` environment variable is used.",
			},
			"id": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Required:            true,
				Description:         "Backup ID",
				MarkdownDescription: "Backup ID",
			},
			"name": schema.StringAttribute{
				CustomType:  ovhtypes.TfStringType{},
				Computed:    true,
				Description: "Backup name",
			},
			"description": schema.StringAttribute{
				CustomType:  ovhtypes.TfStringType{},
				Computed:    true,
				Description: "Backup description",
			},
			"region": schema.StringAttribute{
				CustomType:  ovhtypes.TfStringType{},
				Computed:    true,
				Description: "Region of the backup",
			},
			"location": schema.SingleNestedAttribute{
				Computed:           true,
				Description:        "Location of the backup",
				DeprecationMessage: "Use region.",
				Attributes: map[string]schema.Attribute{
					"region": schema.StringAttribute{
						CustomType:  ovhtypes.TfStringType{},
						Computed:    true,
						Description: "Region",
					},
				},
			},
			"volume_id": schema.StringAttribute{
				CustomType:  ovhtypes.TfStringType{},
				Computed:    true,
				Description: "ID of the backed-up volume",
			},
			"size": schema.Int64Attribute{
				Computed:    true,
				Description: "Size of the backup in GB",
			},
			"status": schema.StringAttribute{
				CustomType:  ovhtypes.TfStringType{},
				Computed:    true,
				Description: "Backup status",
			},
			"volume_type": schema.StringAttribute{
				CustomType:  ovhtypes.TfStringType{},
				Computed:    true,
				Description: "Type of the backed-up volume (CLASSIC, HIGH_SPEED, HIGH_SPEED_GEN2)",
			},
			"encryption": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "Encryption configuration of the backed-up volume",
				Attributes: map[string]schema.Attribute{
					"enabled": schema.BoolAttribute{
						Computed:    true,
						Description: "Whether the backed-up volume is encrypted at rest with LUKS",
					},
					"kms": schema.SingleNestedAttribute{
						Computed:    true,
						Description: "Customer-managed key (CMK) reference used to encrypt the backed-up volume",
						Attributes: map[string]schema.Attribute{
							"domain_id": schema.StringAttribute{
								CustomType:  ovhtypes.TfStringType{},
								Computed:    true,
								Description: "OKMS domain ID owning the service key",
							},
							"service_key_id": schema.StringAttribute{
								CustomType:  ovhtypes.TfStringType{},
								Computed:    true,
								Description: "OKMS service key ID used to encrypt the backed-up volume",
							},
						},
					},
				},
			},
			"resource_status": schema.StringAttribute{
				CustomType:  ovhtypes.TfStringType{},
				Computed:    true,
				Description: "Backup readiness status",
			},
		},
	}
}

// cloudStorageBlockVolumeBackupDataSourceModel is the Terraform state model for this data source.
type cloudStorageBlockVolumeBackupDataSourceModel struct {
	ServiceName    ovhtypes.TfStringValue `tfsdk:"service_name"`
	Id             ovhtypes.TfStringValue `tfsdk:"id"`
	Name           ovhtypes.TfStringValue `tfsdk:"name"`
	Description    ovhtypes.TfStringValue `tfsdk:"description"`
	Region         ovhtypes.TfStringValue `tfsdk:"region"`
	Location       types.Object           `tfsdk:"location"`
	VolumeId       ovhtypes.TfStringValue `tfsdk:"volume_id"`
	Size           types.Int64            `tfsdk:"size"`
	Status         ovhtypes.TfStringValue `tfsdk:"status"`
	VolumeType     ovhtypes.TfStringValue `tfsdk:"volume_type"`
	Encryption     types.Object           `tfsdk:"encryption"`
	ResourceStatus ovhtypes.TfStringValue `tfsdk:"resource_status"`
}

func (d *cloudStorageBlockVolumeBackupDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data cloudStorageBlockVolumeBackupDataSourceModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	data.ServiceName = cloudProjectServiceNameOrEnv(data.ServiceName, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := "/v2/publicCloud/project/" + url.PathEscape(data.ServiceName.ValueString()) +
		"/storage/block/backup/" + url.PathEscape(data.Id.ValueString())

	var b CloudStorageBlockVolumeBackupAPIResponse
	if err := d.config.OVHClient.Get(endpoint, &b); err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error calling Get %s", endpoint),
			err.Error(),
		)
		return
	}

	name := ""
	description := ""
	volumeId := ""
	region := ""
	if b.TargetSpec != nil {
		name = b.TargetSpec.Name
		description = b.TargetSpec.Description
		volumeId = b.TargetSpec.VolumeId
		if b.TargetSpec.Location != nil {
			region = b.TargetSpec.Location.Region
		}
	}

	size := int64(0)
	status := ""
	volumeType := ""
	var encryption *CloudStorageBlockVolumeEncryption
	if b.CurrentState != nil {
		size = b.CurrentState.Size
		status = b.CurrentState.Status
		volumeType = b.CurrentState.VolumeType
		encryption = b.CurrentState.Encryption
		if b.CurrentState.VolumeId != "" {
			volumeId = b.CurrentState.VolumeId
		}
		if b.CurrentState.Name != "" {
			name = b.CurrentState.Name
		}
		if b.CurrentState.Description != "" {
			description = b.CurrentState.Description
		}
		if b.CurrentState.Location != nil {
			region = b.CurrentState.Location.Region
		}
	}

	locObj, diags := types.ObjectValue(
		map[string]attr.Type{"region": ovhtypes.TfStringType{}},
		map[string]attr.Value{
			"region": ovhtypes.TfStringValue{StringValue: types.StringValue(region)},
		},
	)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	data.Id = ovhtypes.TfStringValue{StringValue: types.StringValue(b.Id)}
	data.Name = ovhtypes.TfStringValue{StringValue: types.StringValue(name)}
	data.Description = ovhtypes.TfStringValue{StringValue: types.StringValue(description)}
	data.Region = ovhtypes.TfStringValue{StringValue: types.StringValue(region)}
	data.Location = locObj
	data.VolumeId = ovhtypes.TfStringValue{StringValue: types.StringValue(volumeId)}
	data.Size = types.Int64Value(size)
	data.Status = ovhtypes.TfStringValue{StringValue: types.StringValue(status)}
	data.VolumeType = nullableTfString(volumeType)
	data.Encryption = buildBackupEncryptionObject(encryption)
	data.ResourceStatus = ovhtypes.TfStringValue{StringValue: types.StringValue(b.ResourceStatus)}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
