package ovh

import (
	"context"
	"fmt"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
)

var _ datasource.DataSourceWithConfigure = (*vrackservicesEligibleDedicatedServerInterfacesDataSource)(nil)

func NewVrackservicesEligibleDedicatedServerInterfacesDataSource() datasource.DataSource {
	return &vrackservicesEligibleDedicatedServerInterfacesDataSource{}
}

type vrackservicesEligibleDedicatedServerInterfacesDataSource struct {
	config *Config
}

func (d *vrackservicesEligibleDedicatedServerInterfacesDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vrackservices_eligible_dedicated_server_interfaces"
}

func (d *vrackservicesEligibleDedicatedServerInterfacesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *vrackservicesEligibleDedicatedServerInterfacesDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = VrackservicesEligibleDedicatedServerInterfacesDataSourceSchema(ctx)
}

func (d *vrackservicesEligibleDedicatedServerInterfacesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data VrackservicesEligibleDedicatedServerInterfacesModel

	// Read Terraform configuration data into the model
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// Read API call logic
	endpoint := "/v2/vrackServices/resource/" + url.PathEscape(data.VrackServicesId.ValueString()) + "/eligibleDedicatedServerInterfaces"

	if err := d.config.OVHClient.GetWithContext(ctx, endpoint, &data.EligibleInterfaces); err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("Error calling Get %s", endpoint),
			err.Error(),
		)
		return
	}

	// Save data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
