package ovh

import (
	"context"
	"os"
	"strconv"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"go.uber.org/ratelimit"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ provider.Provider = &OvhProvider{}
)

// OvhProvider is the provider implementation.
type OvhProvider struct {
	// version is set to the provider version on release, "dev" when the
	// provider is built and ran locally, and "test" when running acceptance
	// testing.
	version string
}

// Metadata returns the provider type name.
func (p *OvhProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "ovh"
	resp.Version = p.version
}

// Schema defines the provider-level schema for configuration data.
func (p *OvhProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Optional:    true,
				Description: descriptions["endpoint"],
			},
			"access_token": schema.StringAttribute{
				Optional:    true,
				Description: descriptions["access_token"],
			},
			"application_key": schema.StringAttribute{
				Optional:    true,
				Description: descriptions["application_key"],
			},
			"application_secret": schema.StringAttribute{
				Optional:    true,
				Description: descriptions["application_secret"],
			},
			"consumer_key": schema.StringAttribute{
				Optional:    true,
				Description: descriptions["consumer_key"],
			},
			"client_id": schema.StringAttribute{
				Optional:    true,
				Description: descriptions["client_id"],
			},
			"client_secret": schema.StringAttribute{
				Optional:    true,
				Description: descriptions["client_secret"],
			},
			"user_agent_extra": schema.StringAttribute{
				Optional:    true,
				Description: descriptions["user_agent_extra"],
			},
			"http_headers": schema.MapAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Description: descriptions["http_headers"],
			},
			"ignore_init_error": schema.BoolAttribute{
				Optional:    true,
				Description: descriptions["ignore_init_error"],
			},
			"api_rate_limit": schema.Int32Attribute{
				Optional:    true,
				Description: descriptions["api_rate_limit"],
			},
			"profile": schema.StringAttribute{
				Optional:    true,
				Description: descriptions["profile"],
			},
			"s3_access_key_id": schema.StringAttribute{
				Optional:    true,
				Description: descriptions["s3_access_key_id"],
			},
			"s3_secret_access_key": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: descriptions["s3_secret_access_key"],
			},
		},
	}
}

// Configure prepares a HashiCups API client for data sources and resources.
func (p *OvhProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config ovhProviderModel

	diags := req.Config.Get(ctx, &config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	if config.Endpoint.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("endpoint"),
			"Unknown OVH API endpoint",
			"The provider cannot create the OVH API client as there is a missing or empty value for the API endpoint."+
				"Set the endpoint value in the configuration and ensure the value is not empty.",
		)
	}

	if config.AccessToken.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("access_token"),
			"Unknown OVH API access_token",
			"The provider cannot create the OVH API client as there is a missing or empty value for the API access token."+
				"Set the access token value in the configuration or use the OVH_ACCESS_TOKEN environment variable."+
				"If either is already set, ensure the value is not empty.",
		)
	}

	if config.ApplicationKey.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("application_key"),
			"Unknown OVH API application_key",
			"The provider cannot create the OVH API client as there is a missing or empty value for the API application key."+
				"Set the application key value in the configuration or use the OVH_APPLICATION_KEY environment variable."+
				"If either is already set, ensure the value is not empty.",
		)
	}

	if config.ApplicationSecret.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("application_secret"),
			"Unknown OVH API application_secret",
			"The provider cannot create the OVH API client as there is a missing or empty value for the API application secret."+
				"Set the application secret value in the configuration or use the OVH_APPLICATION_SECRET environment variable."+
				"If either is already set, ensure the value is not empty.",
		)
	}

	if config.ConsumerKey.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("consumer_key"),
			"Unknown OVH API consumer_key",
			"The provider cannot create the OVH API client as there is a missing or empty value for the API consumer key."+
				"Set the consumer key value in the configuration or use the OVH_CONSUMER_KEY environment variable."+
				"If either is already set, ensure the value is not empty.",
		)
	}

	if config.ClientID.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("client_id"),
			"Unknown OVH API oAuth2 client ID",
			"The provider cannot create the OVH API client as there is a missing or empty value for the API oAuth2 client id."+
				"Set the client id value in the configuration or use the OVH_CLIENT_ID environment variable."+
				"If either is already set, ensure the value is not empty.",
		)
	}

	if config.ClientSecret.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("client_secret"),
			"Unknown OVH API oAuth2 client secret",
			"The provider cannot create the OVH API client as there is a missing or empty value for the API oAuth2 client secret."+
				"Set the client secret value in the configuration or use the OVH_CLIENT_SECRET environment variable."+
				"If either is already set, ensure the value is not empty.",
		)
	}

	if resp.Diagnostics.HasError() {
		return
	}

	clientConfig := Config{
		lockAuth: &sync.Mutex{},
	}

	// Check if API variables has been set directly in the configuration
	if !config.Endpoint.IsNull() {
		clientConfig.Endpoint = config.Endpoint.ValueString()
	}
	if !config.AccessToken.IsNull() {
		clientConfig.AccessToken = config.AccessToken.ValueString()
	}
	if !config.ApplicationKey.IsNull() {
		clientConfig.ApplicationKey = config.ApplicationKey.ValueString()
	}
	if !config.ApplicationSecret.IsNull() {
		clientConfig.ApplicationSecret = config.ApplicationSecret.ValueString()
	}
	if !config.ConsumerKey.IsNull() {
		clientConfig.ConsumerKey = config.ConsumerKey.ValueString()
	}
	if !config.ClientID.IsNull() {
		clientConfig.ClientID = config.ClientID.ValueString()
	}
	if !config.ClientSecret.IsNull() {
		clientConfig.ClientSecret = config.ClientSecret.ValueString()
	}
	if !config.UserAgentExtra.IsNull() {
		clientConfig.UserAgentExtra = config.UserAgentExtra.ValueString()
	}
	if !config.HttpHeaders.IsNull() {
		headers := make(map[string]string, len(config.HttpHeaders.Elements()))
		diags = config.HttpHeaders.ElementsAs(ctx, &headers, false)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		clientConfig.HttpHeaders = headers
	} else if headers := httpHeadersFromEnv(); headers != nil {
		clientConfig.HttpHeaders = headers
	}
	if !config.IgnoreInitError.IsNull() {
		clientConfig.IgnoreInitError = config.IgnoreInitError.ValueBool()
	} else if v := os.Getenv("OVH_IGNORE_INIT_ERROR"); v != "" {
		clientConfig.IgnoreInitError, _ = strconv.ParseBool(v)
	}
	if !config.Profile.IsNull() {
		clientConfig.Profile = config.Profile.ValueString()
	} else if v := os.Getenv("OVH_PROFILE"); v != "" {
		clientConfig.Profile = v
	}
	if !config.S3AccessKeyID.IsNull() {
		clientConfig.S3AccessKeyID = config.S3AccessKeyID.ValueString()
	} else {
		clientConfig.S3AccessKeyID = os.Getenv("OVH_S3_ACCESS_KEY_ID")
	}
	if !config.S3SecretAccessKey.IsNull() {
		clientConfig.S3SecretAccessKey = config.S3SecretAccessKey.ValueString()
	} else {
		clientConfig.S3SecretAccessKey = os.Getenv("OVH_S3_SECRET_ACCESS_KEY")
	}
	if !config.ApiRateLimit.IsNull() {
		clientConfig.ApiRateLimit = ratelimit.New(int(config.ApiRateLimit.ValueInt32()))
	} else {
		clientConfig.ApiRateLimit = ratelimit.NewUnlimited()
	}

	if err := clientConfig.loadAndValidate(); err != nil {
		if !clientConfig.IgnoreInitError {
			resp.Diagnostics.AddError(err.Error(), "failed to init OVH API client")
			return
		}

		resp.Diagnostics.AddWarning(
			"OVH Provider loaded with invalid credentials",
			"IgnoreInitError  is set to 'true' and client initialization was skipped. "+
				"The provider will load successfully, but any actual API calls to OVH resources or data sources will fail. "+
				"This is intended for development/testing purposes only.",
		)
	}

	resp.DataSourceData = &clientConfig
	resp.ResourceData = &clientConfig
}

// DataSources defines the data sources implemented in the provider.
func (p *OvhProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewCloudAdditionalIPDataSource,
		NewCloudAdditionalIPsDataSource,
		NewCloudExtNetIPDataSource,
		NewCloudExtNetIPsDataSource,
		NewCloudFloatingIPDataSource,
		NewCloudFloatingIPsDataSource,
		NewCloudGatewayDataSource,
		NewCloudGatewaysDataSource,
		NewCloudInstanceSnapshotDataSource,
		NewCloudInstanceSnapshotsDataSource,
		NewCloudInstanceDataSource,
		NewCloudInstanceFlavorDataSource,
		NewCloudInstanceFlavorsDataSource,
		NewCloudInstanceGroupDataSource,
		NewCloudInstanceGroupsDataSource,
		NewCloudInstanceImageDataSource,
		NewCloudInstanceImagesDataSource,
		NewCloudInstancesDataSource,
		NewCloudManagedKubernetesDataSource,
		NewCloudManagedKubernetesCapabilitiesVersionsDataSource,
		NewCloudManagedKubernetesKubeconfigDataSource,
		NewCloudManagedKubernetesNodepoolDataSource,
		NewCloudManagedKubernetesNodepoolNodesDataSource,
		NewCloudManagedKubernetesPlansDataSource,
		NewCloudManagedKubernetesRegionsDataSource,
		NewCloudManagedKubernetesVersionsDataSource,
		NewCloudNetworkPrivateVrackDataSource,
		NewCloudNetworkPrivateVracksDataSource,
		NewCloudNetworkPrivateVrackSubnetDataSource,
		NewCloudNetworkPrivateVrackSubnetsDataSource,
		NewCloudPublicIPsDataSource,
		NewCloudQuotaDataSource,
		NewCloudStorageObjectBucketObjectDataSource,
		NewCloudStorageObjectBucketObjectsDataSource,
		NewCloudStorageObjectBucketsDataSource,
		NewCloudStorageSwiftContainerDataSource,
		NewCloudStorageSwiftContainersDataSource,
		NewCloudStorageSwiftContainerObjectsDataSource,
		NewCloudSecurityGroupDataSource,
		NewCloudSecurityGroupsDataSource,
		NewCloudProjectFlavorDataSource,
		NewCloudProjectFlavorsDataSource,
		NewCloudProjectFloatingipsDataSource,
		NewCloudProjectGatewayDataSource,
		NewCloudProjectGatewayInterfaceDataSource,
		NewCloudProjectImageDataSource,
		NewCloudProjectImagesDataSource,
		NewCloudLoadbalancerDataSource,
		NewCloudLoadbalancersDataSource,
		NewCloudLoadbalancerListenerDataSource,
		NewCloudLoadbalancerListenersDataSource,
		NewCloudLoadbalancerPoolDataSource,
		NewCloudLoadbalancerPoolsDataSource,
		NewCloudLoadbalancerPoolMemberDataSource,
		NewCloudLoadbalancerPoolMembersDataSource,
		NewCloudLoadbalancerL7PolicyDataSource,
		NewCloudLoadbalancerL7PoliciesDataSource,
		NewCloudProjectLoadbalancerDataSource,
		NewCloudProjectLoadbalancersDataSource,
		NewCloudProjectLoadbalancerFlavorsDataSource,
		NewCloudProjectNetworkPrivateDataSource,
		NewCloudProjectNetworkPrivatesDataSource,
		NewCloudProjectNetworkPrivateSubnetsDataSource,
		NewCloudProjectRancherCapabilitiesPlanDataSource,
		NewCloudProjectRancherCapabilitiesVersionDataSource,
		NewCloudProjectRancherDataSource,
		NewCloudProjectRancherPlanDataSource,
		NewCloudProjectRancherVersionDataSource,
		NewCloudProjectSshKeyDataSource,
		NewCloudProjectSshKeysDataSource,
		NewCloudProjectStorageDataSource,
		NewCloudProjectStoragesDataSource,
		NewCloudProjectStorageObjectDataSource,
		NewCloudProjectStorageObjectsDataSource,
		NewCloudProjectStorageLifecycleConfigurationDataSource,
		NewCloudProjectVolumesDataSource,
		NewCloudProjectVolumeDataSource,
		NewCloudProjectDataSource,
		NewCloudProjectsDataSource,
		NewCloudSshKeyDataSource,
		NewCloudSshKeysDataSource,
		NewDbaasLogsClusterRetentionDataSource,
		NewDbaasLogsEncryptionKeyDataSource,
		NewDedicatedCloudDataSource,
		NewDedicatedCloudUserDataSource,
		NewDedicatedCloudUserObjectRightDataSource,
		NewDedicatedServerSpecificationsHardwareDataSource,
		NewDedicatedServerSpecificationsNetworkDataSource,
		NewDomainZoneDnssecDataSource,
		NewDomainZoneRecordDataSource,
		NewDomainZoneRecordsDataSource,
		NewEmailDomainAccountDataSource,
		NewEmailDomainAccountsDataSource,
		NewIpFirewallDataSource,
		NewIpFirewallRuleDataSource,
		NewIploadbalancingsDataSource,
		NewIploadbalancingNatIpsDataSource,
		NewIpMitigationDataSource,
		NewLocationDataSource,
		NewNetworkDefenseVacPolicyDataSource,
		NewNetworkDefenseVacProfileDataSource,
		NewNetworkDefenseVacResourceDataSource,
		NewOkmsCredentialDataSource,
		NewOkmsResourceDataSource,
		NewOkmsServiceKeyDataSource,
		NewOkmsServiceKeyJwkDataSource,
		NewOkmsServiceKeyPemDataSource,
		NewOkmsSecretDataSource,
		NewCloudStorageBlockVolumeSnapshotDataSource,
		NewCloudStorageBlockVolumeSnapshotsDataSource,
		NewCloudStorageBlockVolumeBackupDataSource,
		NewCloudStorageBlockVolumeBackupsDataSource,
		NewCloudStorageBlockVolumeDataSource,
		NewCloudStorageBlockVolumesDataSource,
		NewCloudPrivateEndpointDataSource,
		NewCloudPrivateEndpointsDataSource,
		NewCloudPrivateEndpointServiceAvailabilitiesDataSource,
		NewCloudManagedDatabaseDataSource,
		NewCloudManagedDatabaseCertificatesDataSource,
		NewCloudManagedDatabaseUserDataSource,
		NewCloudManagedDatabaseUsersDataSource,
		NewCloudManagedDatabasePostgresqlUserDataSource,
		NewCloudManagedDatabasePostgresqlUsersDataSource,
		NewCloudManagedDatabaseMongodbUserDataSource,
		NewCloudManagedDatabaseMongodbUsersDataSource,
		NewCloudManagedDatabaseValkeyUserDataSource,
		NewCloudManagedDatabaseValkeyUsersDataSource,
		NewCloudManagedDatabaseDatabaseDataSource,
		NewCloudManagedDatabaseDatabasesDataSource,
		NewCloudManagedDatabasePostgresqlConnectionPoolDataSource,
		NewCloudManagedDatabasePostgresqlConnectionPoolsDataSource,
		NewCloudManagedDatabaseRoleDataSource,
		NewCloudManagedDatabaseRolesDataSource,
		NewCloudManagedDatabaseLogSubscriptionDataSource,
		NewCloudManagedDatabaseLogSubscriptionsDataSource,
		NewCloudManagedDatabaseLogKindDataSource,
		NewCloudManagedDatabaseLogKindsDataSource,
		NewCloudManagedDatabaseCapabilitiesDataSource,
		NewCloudManagedAnalyticsDataSource,
		NewCloudManagedAnalyticsCertificatesDataSource,
		NewCloudManagedAnalyticsUserDataSource,
		NewCloudManagedAnalyticsUsersDataSource,
		NewCloudManagedAnalyticsClickhouseUserDataSource,
		NewCloudManagedAnalyticsClickhouseUsersDataSource,
		NewCloudManagedAnalyticsOpensearchUserDataSource,
		NewCloudManagedAnalyticsOpensearchUsersDataSource,
		NewCloudManagedAnalyticsClickhouseDatabaseDataSource,
		NewCloudManagedAnalyticsClickhouseDatabasesDataSource,
		NewCloudManagedAnalyticsClickhouseRoleDataSource,
		NewCloudManagedAnalyticsClickhouseRolesDataSource,
		NewCloudManagedAnalyticsKafkaUserAccessDataSource,
		NewCloudManagedAnalyticsLogSubscriptionDataSource,
		NewCloudManagedAnalyticsLogSubscriptionsDataSource,
		NewCloudManagedAnalyticsLogKindDataSource,
		NewCloudManagedAnalyticsLogKindsDataSource,
		NewCloudManagedAnalyticsCapabilitiesDataSource,
		NewCloudKeyManagerSecretDataSource,
		NewCloudKeyManagerSecretsDataSource,
		NewCloudKeyManagerSecretConsumersDataSource,
		NewCloudKeyManagerSecretConsumerDataSource,
		NewCloudKeyManagerSecretPayloadDataSource,
		NewCloudKeyManagerContainerDataSource,
		NewCloudKeyManagerContainersDataSource,
		NewCloudKeyManagerContainerConsumersDataSource,
		NewCloudKeyManagerContainerConsumerDataSource,
		NewCloudStorageFileShareDataSource,
		NewCloudStorageFileSharesDataSource,
		NewCloudStorageFileShareNetworkDataSource,
		NewCloudStorageFileShareNetworksDataSource,
		NewCloudStorageFileShareSnapshotDataSource,
		NewCloudStorageFileShareSnapshotsDataSource,
		NewCloudStorageFileShareAclDataSource,
		NewCloudStorageFileShareAclsDataSource,
		NewCloudStorageObjectBucketDataSource,
		NewCloudStorageObjectBucketLifecycleDataSource,
		NewCloudStorageObjectBucketMultipartUploadsDataSource,
		NewCloudStorageObjectBucketReplicationDataSource,
		NewCloudStorageObjectBucketReplicationDestinationsDataSource,
		NewCloudStorageObjectBucketReplicationJobDataSource,
		NewCloudStorageObjectBucketReplicationJobsDataSource,
		NewCloudRegionDataSource,
		NewCloudRegionsDataSource,
		NewOvhcloudConnectDatacentersDataSource,
		NewOvhcloudConnectConfigPopDatacenterExtrasDataSource,
		NewOvhcloudConnectConfigPopDatacentersDataSource,
		NewOvhcloudConnectConfigPopsDataSource,
		NewOvhcloudConnectDataSource,
		NewOvhcloudConnectsDataSource,
		NewStorageEfsDataSource,
		NewStorageEfsShareAccessPathsDataSource,
		NewStorageEfsShareAccessPathDataSource,
		NewVmwareCloudDirectorBackupDataSource,
		NewVmwareCloudDirectorOrganizationDataSource,
		NewVrackservicessDataSource,
		NewVrackservicesDataSource,
		NewVrackDataSource,
	}
}

// Resources defines the resources implemented in the provider.
func (p *OvhProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewCloudFloatingIPResource,
		NewCloudGatewayResource,
		NewCloudInstanceSnapshotResource,
		NewCloudInstanceGroupResource,
		NewCloudInstanceResource,
		NewCloudManagedKubernetesResource,
		NewCloudManagedKubernetesNodepoolResource,
		NewCloudNetworkPrivateVrackResource,
		NewCloudNetworkPrivateVrackSubnetResource,
		NewCloudQuotaResource,
		NewCloudStorageObjectBucketResource,
		NewCloudStorageObjectBucketACLResource,
		NewCloudStorageObjectBucketLifecycleResource,
		NewCloudStorageObjectBucketLoggingResource,
		NewCloudStorageObjectBucketReplicationResource,
		NewCloudStorageObjectBucketReplicationJobResource,
		NewCloudStorageSwiftContainerResource,
		NewCloudSecurityGroupResource,
		NewCloudProjectAlertingResource,
		NewCloudProjectFileStorageShareResource,
		NewCloudProjectFileStorageShareNetworkResource,
		NewCloudProjectGatewayInterfaceResource,
		NewCloudProjectInstanceSnapshotResource,
		NewCloudProjectLoadbalancerResource,
		NewCloudLoadbalancerResource,
		NewCloudLoadbalancerListenerResource,
		NewCloudLoadbalancerPoolResource,
		NewCloudLoadbalancerPoolMemberResource,
		NewCloudLoadbalancerL7PolicyResource,
		NewCloudProjectRancherResource,
		NewCloudProjectRegionNetworkResource,
		NewCloudProjectRegionResource,
		NewCloudProjectSshKeyResource,
		NewCloudProjectStorageLifecycleConfigurationResource,
		NewCloudProjectStorageReplicationJobResource,
		NewCloudProjectStorageResource,
		NewCloudProjectVolumeBackupResource,
		NewCloudProjectVolumeResource,
		NewCloudSshKeyResource,
		NewCloudStorageBlockVolumeBackupResource,
		NewCloudStorageBlockVolumeSnapshotResource,
		NewCloudStorageBlockVolumeResource,
		NewCloudPrivateEndpointResource,
		NewCloudManagedDatabaseResource,
		NewCloudManagedDatabasePrometheusResource,
		NewCloudManagedDatabaseMongodbPrometheusResource,
		NewCloudManagedDatabaseUserResource,
		NewCloudManagedDatabasePostgresqlUserResource,
		NewCloudManagedDatabaseMongodbUserResource,
		NewCloudManagedDatabaseValkeyUserResource,
		NewCloudManagedDatabaseDatabaseResource,
		NewCloudManagedDatabasePostgresqlConnectionPoolResource,
		NewCloudManagedDatabaseIntegrationResource,
		NewCloudManagedDatabaseLogSubscriptionResource,
		NewCloudManagedAnalyticsResource,
		NewCloudManagedAnalyticsPrometheusResource,
		NewCloudManagedAnalyticsUserResource,
		NewCloudManagedAnalyticsClickhouseUserResource,
		NewCloudManagedAnalyticsOpensearchUserResource,
		NewCloudManagedAnalyticsClickhouseDatabaseResource,
		NewCloudManagedAnalyticsIntegrationResource,
		NewCloudManagedAnalyticsLogSubscriptionResource,
		NewCloudKeyManagerSecretResource,
		NewCloudKeyManagerContainerResource,
		NewCloudKeyManagerSecretConsumerResource,
		NewCloudKeyManagerContainerConsumerResource,
		NewCloudStorageFileShareResource,
		NewCloudStorageFileShareNetworkResource,
		NewCloudStorageFileShareSnapshotResource,
		NewCloudStorageFileShareAclResource,
		NewDbaasLogsEncryptionKeyResource,
		NewDbaasLogsTokenResource,
		NewDedicatedCephPoolResource,
		NewDedicatedCephUserResource,
		NewDedicatedCloudUserResource,
		NewDedicatedCloudUserObjectRightResource,
		NewDedicatedServerResource,
		NewDomainNameResource,
		NewDomainZoneDnssecResource,
		NewDomainZoneImportResource,
		NewEmailDomainAccountResource,
		NewEmailDomainDkimResource,
		NewEmailDomainFilterResource,
		NewEmailDomainRedirectionResource,
		NewDomainZoneDynhostLoginResource,
		NewDomainZoneDynhostRecordResource,
		NewHostingPrivateDatabaseWebhostingNetworkResource,
		NewIamLogSubscriptionResource,
		NewIpFirewallResource,
		NewIpFirewallRuleResource,
		NewIploadbalancingSslResource,
		NewIploadbalancingUdpFrontendResource,
		NewIploadbalancingUdpFarmResource,
		NewIploadbalancingUdpFarmServerResource,
		NewIpMitigationResource,
		NewMeApiLogSubscriptionResource,
		NewMeIdentityUserTokenResource,
		NewMeLogsAuditLogSubscriptionResource,
		NewNetworkDefenseVacPolicyResource,
		NewNetworkDefenseVacResourceResource,
		NewOkmsResource,
		NewOkmsCredentialResource,
		NewOkmsServiceKeyResource,
		NewOkmsServiceKeyJwkResource,
		NewOkmsSecretResource,
		NewOvhcloudConnectPopConfigResource,
		NewOvhcloudConnectPopDatacenterConfigResource,
		NewOvhcloudConnectPopDatacenterExtraConfigResource,
		NewStorageEfsResource,
		NewStorageEfsShareResource,
		NewStorageEfsShareSnapshotResource,
		NewStorageEfsShareAclResource,
		NewVpsResource,
		NewVrackOvhcloudconnectResource,
		NewVrackDedicatedCloudResource,
		NewVrackIpv6RoutedSubrangeResource,
		NewVrackDedicatedCloudDatacenterResource,
		NewVrackServicesResource,
		NewVrackPublicRoutingPriorityResource,
	}
}

type ovhProviderModel struct {
	Endpoint          types.String `tfsdk:"endpoint"`
	AccessToken       types.String `tfsdk:"access_token"`
	ApplicationKey    types.String `tfsdk:"application_key"`
	ApplicationSecret types.String `tfsdk:"application_secret"`
	ConsumerKey       types.String `tfsdk:"consumer_key"`
	ClientID          types.String `tfsdk:"client_id"`
	ClientSecret      types.String `tfsdk:"client_secret"`
	UserAgentExtra    types.String `tfsdk:"user_agent_extra"`
	HttpHeaders       types.Map    `tfsdk:"http_headers"`
	IgnoreInitError   types.Bool   `tfsdk:"ignore_init_error"`
	ApiRateLimit      types.Int32  `tfsdk:"api_rate_limit"`
	Profile           types.String `tfsdk:"profile"`
	S3AccessKeyID     types.String `tfsdk:"s3_access_key_id"`
	S3SecretAccessKey types.String `tfsdk:"s3_secret_access_key"`
}
