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

var _ datasource.DataSourceWithConfigure = (*cloudInstanceFlavorsDataSource)(nil)

func NewCloudInstanceFlavorsDataSource() datasource.DataSource {
	return &cloudInstanceFlavorsDataSource{}
}

type cloudInstanceFlavorsDataSource struct {
	config *Config
}

// CloudInstanceFlavorsModel is the model for the plural flavors data source.
type CloudInstanceFlavorsModel struct {
	ServiceName ovhtypes.TfStringValue `tfsdk:"service_name"`
	Region      ovhtypes.TfStringValue `tfsdk:"region"`
	Flavors     types.List             `tfsdk:"flavors"`
}

func (d *cloudInstanceFlavorsDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloud_instance_flavors"
}

func (d *cloudInstanceFlavorsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *cloudInstanceFlavorsDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description:         "Use this data source to list the flavors available in a public cloud project. This is read-only reference data: each entry describes a hardware sizing (vCPUs, RAM, disks) the project can create instances from, not an existing resource.",
		MarkdownDescription: "Use this data source to list the flavors available in a public cloud project. This is read-only reference data: each entry describes a hardware sizing (vCPUs, RAM, disks) the project can create instances from, not an existing resource.",
		Attributes: map[string]schema.Attribute{
			"service_name": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Optional:            true,
				Computed:            true,
				Description:         "Service name of the resource representing the id of the cloud project. If omitted, the OVH_CLOUD_PROJECT_SERVICE environment variable is used.",
				MarkdownDescription: "Service name of the resource representing the id of the cloud project. If omitted, the `OVH_CLOUD_PROJECT_SERVICE` environment variable is used.",
			},
			"region": schema.StringAttribute{
				CustomType:          ovhtypes.TfStringType{},
				Optional:            true,
				Description:         "Restrict the listing to the flavors offered in this region. The catalog is per-region: a flavor returned for one region is not guaranteed to exist, or to carry the same characteristics, in another.",
				MarkdownDescription: "Restrict the listing to the flavors offered in this region. The catalog is per-region: a flavor returned for one region is not guaranteed to exist, or to carry the same characteristics, in another.",
			},
			"flavors": schema.ListNestedAttribute{
				Computed:            true,
				Description:         "Flavors advertised by the backend for this project, one entry per region the flavor is offered in.",
				MarkdownDescription: "Flavors advertised by the backend for this project, one entry per region the flavor is offered in.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: instanceFlavorDataSourceAttributes(),
				},
			},
		},
	}
}

func (d *cloudInstanceFlavorsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data CloudInstanceFlavorsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	data.ServiceName = cloudProjectServiceNameOrEnv(data.ServiceName, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := "/v2/publicCloud/project/" + url.PathEscape(data.ServiceName.ValueString()) + "/reference/instance/flavor"
	if !data.Region.IsNull() && data.Region.ValueString() != "" {
		endpoint += "?region=" + url.QueryEscape(data.Region.ValueString())
	}

	var responseData []CloudInstanceFlavorAPIResponse
	if err := d.config.OVHClient.Get(endpoint, &responseData); err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error calling Get %s", endpoint), err.Error())
		return
	}

	itemObjType := types.ObjectType{AttrTypes: instanceFlavorItemAttrTypes()}
	items := make([]attr.Value, 0, len(responseData))
	for i := range responseData {
		var m CloudInstanceFlavorModel
		m.MergeWith(ctx, &responseData[i])
		obj, diags := types.ObjectValue(instanceFlavorItemAttrTypes(), map[string]attr.Value{
			"id":                m.Id,
			"name":              m.Name,
			"vcpus":             m.Vcpus,
			"ram":               m.Ram,
			"disk":              m.Disk,
			"swap":              m.Swap,
			"ephemeral":         m.Ephemeral,
			"is_public":         m.IsPublic,
			"description":       m.Description,
			"region":            m.Region,
			"availability_zone": m.AvailabilityZone,
			"location":          m.Location,
		})
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		items = append(items, obj)
	}

	data.Flavors = types.ListValueMust(itemObjType, items)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
