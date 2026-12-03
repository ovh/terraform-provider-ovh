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

var _ datasource.DataSourceWithConfigure = (*cloudInstanceSnapshotDataSource)(nil)

func NewCloudInstanceSnapshotDataSource() datasource.DataSource {
	return &cloudInstanceSnapshotDataSource{}
}

type cloudInstanceSnapshotDataSource struct {
	config *Config
}

func (d *cloudInstanceSnapshotDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloud_instance_snapshot"
}

func (d *cloudInstanceSnapshotDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *cloudInstanceSnapshotDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description:         "Get an instance snapshot in a public cloud project.",
		MarkdownDescription: "Get an instance snapshot in a public cloud project.",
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
				Description:         "Snapshot ID",
				MarkdownDescription: "Snapshot ID",
			},
			"name": schema.StringAttribute{
				CustomType:  ovhtypes.TfStringType{},
				Computed:    true,
				Description: "Snapshot name",
			},
			"region": schema.StringAttribute{
				CustomType:  ovhtypes.TfStringType{},
				Computed:    true,
				Description: "Region",
			},
			"location": schema.SingleNestedAttribute{
				Computed:           true,
				Description:        "Location of the snapshot",
				DeprecationMessage: "Use region.",
				Attributes: map[string]schema.Attribute{
					"region": schema.StringAttribute{
						CustomType:  ovhtypes.TfStringType{},
						Computed:    true,
						Description: "Region",
					},
				},
			},
			"instance_id": schema.StringAttribute{
				CustomType:  ovhtypes.TfStringType{},
				Computed:    true,
				Description: "ID of the snapshotted instance",
			},
			"min_disk": schema.Int64Attribute{
				Computed:    true,
				Description: "Minimum disk size in GB required to boot",
			},
			"min_ram": schema.Int64Attribute{
				Computed:    true,
				Description: "Minimum RAM in MB required to boot",
			},
			"size": schema.Int64Attribute{
				Computed:    true,
				Description: "Image size in bytes",
			},
			"status": schema.StringAttribute{
				CustomType:  ovhtypes.TfStringType{},
				Computed:    true,
				Description: "Image status in the backend",
			},
			"visibility": schema.StringAttribute{
				CustomType:  ovhtypes.TfStringType{},
				Computed:    true,
				Description: "Image visibility",
			},
			"os_type": schema.StringAttribute{
				CustomType:  ovhtypes.TfStringType{},
				Computed:    true,
				Description: "Operating system type of the snapshot (LINUX, WINDOWS or BAREMETAL_LINUX), inherited from the image the source instance was created from",
			},
			"resource_status": schema.StringAttribute{
				CustomType:  ovhtypes.TfStringType{},
				Computed:    true,
				Description: "Snapshot readiness status",
			},
		},
	}
}

type cloudInstanceSnapshotDataSourceModel struct {
	ServiceName    ovhtypes.TfStringValue `tfsdk:"service_name"`
	Id             ovhtypes.TfStringValue `tfsdk:"id"`
	Name           ovhtypes.TfStringValue `tfsdk:"name"`
	Region         ovhtypes.TfStringValue `tfsdk:"region"`
	Location       types.Object           `tfsdk:"location"`
	InstanceId     ovhtypes.TfStringValue `tfsdk:"instance_id"`
	MinDisk        types.Int64            `tfsdk:"min_disk"`
	MinRam         types.Int64            `tfsdk:"min_ram"`
	Size           types.Int64            `tfsdk:"size"`
	Status         ovhtypes.TfStringValue `tfsdk:"status"`
	Visibility     ovhtypes.TfStringValue `tfsdk:"visibility"`
	OsType         ovhtypes.TfStringValue `tfsdk:"os_type"`
	ResourceStatus ovhtypes.TfStringValue `tfsdk:"resource_status"`
}

func (d *cloudInstanceSnapshotDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data cloudInstanceSnapshotDataSourceModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	data.ServiceName = cloudProjectServiceNameOrEnv(data.ServiceName, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := "/v2/publicCloud/project/" + url.PathEscape(data.ServiceName.ValueString()) +
		"/compute/snapshot/" + url.PathEscape(data.Id.ValueString())

	var b CloudInstanceSnapshotAPIResponse
	if err := d.config.OVHClient.Get(endpoint, &b); err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error calling Get %s", endpoint),
			err.Error(),
		)
		return
	}

	name := ""
	instanceId := ""
	region := ""
	if b.TargetSpec != nil {
		name = b.TargetSpec.Name
		if b.TargetSpec.Instance != nil {
			instanceId = b.TargetSpec.Instance.Id
		}
		if b.TargetSpec.Location != nil {
			region = b.TargetSpec.Location.Region
		}
	}

	minDisk := int64(0)
	minRam := int64(0)
	size := int64(0)
	status := ""
	visibility := ""
	osType := ""
	if b.CurrentState != nil {
		minDisk = b.CurrentState.MinDisk
		minRam = b.CurrentState.MinRam
		size = b.CurrentState.Size
		status = b.CurrentState.Status
		visibility = b.CurrentState.Visibility
		osType = b.CurrentState.OsType
		if b.CurrentState.Instance != nil && b.CurrentState.Instance.Id != "" {
			instanceId = b.CurrentState.Instance.Id
		}
		if b.CurrentState.Name != "" {
			name = b.CurrentState.Name
		}
		if b.CurrentState.Location != nil {
			region = b.CurrentState.Location.Region
		}
	}

	regionValue := ovhtypes.TfStringValue{StringValue: types.StringValue(region)}
	locObj, diags := types.ObjectValue(
		map[string]attr.Type{"region": ovhtypes.TfStringType{}},
		map[string]attr.Value{"region": regionValue},
	)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	data.Id = ovhtypes.TfStringValue{StringValue: types.StringValue(b.Id)}
	data.Name = ovhtypes.TfStringValue{StringValue: types.StringValue(name)}
	data.Region = regionValue
	data.Location = locObj
	data.InstanceId = ovhtypes.TfStringValue{StringValue: types.StringValue(instanceId)}
	data.MinDisk = types.Int64Value(minDisk)
	data.MinRam = types.Int64Value(minRam)
	data.Size = types.Int64Value(size)
	data.Status = ovhtypes.TfStringValue{StringValue: types.StringValue(status)}
	data.Visibility = ovhtypes.TfStringValue{StringValue: types.StringValue(visibility)}
	data.OsType = ovhtypes.TfStringValue{StringValue: types.StringValue(osType)}
	data.ResourceStatus = ovhtypes.TfStringValue{StringValue: types.StringValue(b.ResourceStatus)}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
