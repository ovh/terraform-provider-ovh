---
page_title: "Provider: OVH"
sidebar_current: "docs-ovh-index"
description: |-
  The OVH provider is used to interact with the many resources supported by OVHcloud. The provider needs to be configured with the proper credentials before it can be used.
---

# OVH Provider

The OVH provider is the entry point to interact with the resources provided by OVHcloud.

-> **NOTE** According on your needs, you may need to use additional providers. This [documentation page](https://help.ovhcloud.com/csm/en-gb-terraform-at-ovhcloud?id=kb_article_view&sysparm_article=KB0054612) provides the mapping between the control panel concepts and the terraform providers / resources.

Use the navigation to the left to read about the available resources.

## Provider configuration

The provider needs to be configured with the proper credentials before it can be used. Requests to OVHcloud APIs require a set of secrets keys and the definition of the API end point. See [First Steps with the API](https://docs.ovh.com/gb/en/customer/first-steps-with-ovh-api/) (or the French version, [Premiers pas avec les API OVHcloud](https://docs.ovh.com/fr/api/api-premiers-pas/)) for a detailed explanation.

Three forms of authentication are supported by the provider:
- OAuth2, using scoped service accounts, and compatible with OVHcloud IAM
- Short-lived access token received from [OVH API](https://support.us.ovhcloud.com/hc/en-us/articles/19901571606547-Using-Service-Accounts-to-Connect-to-OVHcloud-APIs) (for example with aid of Hashicorp Vault OAuth2 secret engine configured to work with OVH auth api).
- Application key & application secret & consumer key

### OAuth2

First, you need to generate a pair of valid `client_id` and `client_secret`: you can proceed by [following this documentation](https://help.ovhcloud.com/csm/en-manage-service-account?id=kb_article_view&sysparm_article=KB0059343).

Once you have retrieved your `client_id` and `client_secret`, these parameters can be configured directly in the provider block as shown hereafter.

Terraform 0.13 and later:

```terraform
terraform {
  required_providers {
    ovh = {
      source = "ovh/ovh"
    }
  }
}

provider "ovh" {
  endpoint      = "ovh-eu"
  client_id     = "xxxxxxxxx"
  client_secret = "yyyyyyyyy"
}
```

Alternatively it is suggested to use configuration files or environment variables so that the same code may run seamlessly in multiple environments. Production and development for instance.

The provider will first look for direct instantiation parameters then `OVH_ENDPOINT`, `OVH_CLIENT_ID` and `OVH_CLIENT_SECRET` environment variables. If either of these parameter is not provided, it will look for a configuration file of the form:

```ini
[default]
; general configuration: default endpoint
endpoint=ovh-eu

[ovh-eu]
; configuration specific to 'ovh-eu' endpoint
client_id=my_client_id
client_secret=my_client_secret
```

The client will successively attempt to locate this configuration file in

1. Current working directory: `./ovh.conf`
2. Current user's home directory: `~/.ovh.conf`
3. System wide configuration: `/etc/ovh.conf`

Depending on the API you want to use, you may set the `endpoint` to:

* `ovh-eu` for OVHcloud Europe API
* `ovh-us` for OVHcloud US API
* `ovh-ca` for OVHcloud Canada API

This lookup mechanism makes it easy to overload credentials for a specific project or user.

You can find more details about the configuration parsing on repository [go-ovh](https://github.com/ovh/go-ovh).

### Access token

The provider will look for the token either at `OVH_ACCESS_TOKEN` environment variable, or get it via `access_token` argument in the provider's stanza.

Similarly to OAuth2 method, the endpoint must be configured (either via `endpoint` argument, or with `OVH_ENDPOINT` environment variable).

### Application Key/Application Secret

The required keys are the `application_key`, the `application_secret`, and the `consumer_key`. These keys can be generated via the [OVHcloud token generation page](https://api.ovh.com/createToken/?GET=/*&POST=/*&PUT=/*&PATCH=/*&DELETE=/*).

These parameters can be configured directly in the provider block as shown hereafter.

Terraform 0.13 and later:

```terraform
terraform {
  required_providers {
    ovh = {
      source = "ovh/ovh"
    }
  }
}

provider "ovh" {
  endpoint           = "ovh-eu"
  application_key    = "xxxxxxxxx"
  application_secret = "yyyyyyyyy"
  consumer_key       = "zzzzzzzzzzzzzz"
}
```

Alternatively it is suggested to use configuration files or environment variables so that the same code may run seamlessly in multiple environments. Production and development for instance.

The provider will first look for direct instantiation parameters then `OVH_ENDPOINT`, `OVH_APPLICATION_KEY`, `OVH_APPLICATION_SECRET` and `OVH_CONSUMER_KEY` environment variables. If either of these parameter is not provided, it will look for a configuration file of the form:

```ini
[default]
; general configuration: default endpoint
endpoint=ovh-eu

[ovh-eu]
; configuration specific to 'ovh-eu' endpoint
application_key=my_app_key
application_secret=my_application_secret
consumer_key=my_consumer_key
```

Depending on the API you want to use, you may set the `endpoint` to:

* `ovh-eu` for OVHcloud Europe API
* `ovh-us` for OVHcloud US API
* `ovh-ca` for OVHcloud Canada API
* `soyoustart-eu` for So you Start Europe API
* `soyoustart-ca` for So you Start Canada API
* `kimsufi-eu` for Kimsufi Europe API
* `kimsufi-ca` for Kimsufi Canada API
* Or any arbitrary URL to use in a test for example

The provider will successively attempt to locate this configuration file in

1. Current working directory: `./ovh.conf`
2. Current user's home directory `~/.ovh.conf`
3. System wide configuration `/etc/ovh.conf`

This lookup mechanism makes it easy to overload credentials for a specific project or user.

You can find more details about the configuration parsing on repository [go-ovh](https://github.com/ovh/go-ovh).

To list and revoke your API keys, you can read [the following documentation](https://help.ovhcloud.com/csm/en-ie-api-getting-started-ovhcloud-api?id=kb_article_view&sysparm_article=KB0042786#list-and-revoke-your-keys).

### Configuration profiles

The provider supports named configuration profiles, similar to the `ovhcloud-cli` tool. This allows you to store multiple sets of credentials in a single `.ovh.conf` file and select which one to use via the `profile` argument (or the `OVH_PROFILE` environment variable).

Profile sections use the format `[profile:<name>]` in the `.ovh.conf` file:

```ini
[profile:personal]
endpoint=ovh-eu
client_id=personal_client_id
client_secret=personal_client_secret

[profile:work]
endpoint=ovh-ca
application_key=work_app_key
application_secret=work_app_secret
consumer_key=work_consumer_key
```

To use a profile in your Terraform configuration:

```terraform
provider "ovh" {
  profile = "personal"
}
```

Or via environment variable:

```sh
export OVH_PROFILE=personal
```

The configuration files are looked up in the same locations as the standard `.ovh.conf` file:

1. Current working directory: `./ovh.conf`
2. Current user's home directory: `~/.ovh.conf`
3. System wide configuration: `/etc/ovh.conf`

The priority order for credential resolution is: HCL provider arguments > environment variables > profile values > default `.ovh.conf` sections (loaded by go-ovh).

## Example Usage

```terraform
variable "service_name" {
  default = "wwwwwww"
}

# Create an OVHcloud Managed Kubernetes cluster
resource "ovh_cloud_project_kube" "my_kube_cluster" {
  service_name = var.service_name
  name         = "my-super-kube-cluster"
  region       = "GRA11"
}

# Create a Node Pool for our Kubernetes cluster
resource "ovh_cloud_project_kube_nodepool" "node_pool" {
  service_name  = var.service_name
  kube_id       = ovh_cloud_project_kube.my_kube_cluster.id
  name          = "my-pool" //Warning: "_" char is not allowed!
  flavor_name   = "b3-8"
  desired_nodes = 3
  max_nodes     = 3
  min_nodes     = 3
}
```

## Configuration Reference

The following arguments are supported:

* `endpoint` - (Optional) Specify which API endpoint to use. It can be set using the `OVH_ENDPOINT` environment variable. e.g. `ovh-eu` or `ovh-ca`.

* `application_key` - (Optional) The API Application Key. If omitted, the `OVH_APPLICATION_KEY` environment variable is used.

* `application_secret` - (Optional) The API Application Secret. If omitted, the `OVH_APPLICATION_SECRET` environment variable is used.

* `consumer_key` - (Optional) The API Consumer key. If omitted, the `OVH_CONSUMER_KEY` environment variable is used.

* `client_id` - (Optional) The OAuth2 client ID. If omitted, the `OVH_CLIENT_ID` environment variable is used.

* `client_id` - (Optional) The OAuth2 client secret. If omitted, the `OVH_CLIENT_SECRET` environment variable is used.

* `access_token` - (Optional) The OVH API Access Token. If omitted, the `OVH_ACCESS_TOKEN` environment variable is used.

* `user_agent_extra` - (Optional) Extra information to append at the end of the user-agent used when making API calls.

* `http_headers` - (Optional) A map of extra HTTP headers to add to every request made to the OVH API. Example:

```hcl
provider "ovh" {
  http_headers = {
    foo = "bar"
  }
}
```

  If omitted, headers can instead be set via numbered `OVH_HTTP_HEADERS_0`, `OVH_HTTP_HEADERS_1`, ... environment variables, each formatted as a raw HTTP header line (e.g. `OVH_HTTP_HEADERS_0="foo: bar"`). This is mainly useful for injecting headers in acceptance tests (`make testacc`) without editing the test's provider configuration.

* `api_rate_limit` - (Optional) Specify the API request rate limit, X operations by seconds. If omitted, unlimited.

* `ignore_init_error` - (Optional) **⚠️ Use with caution and only if you know what you are doing.** If set to `true`, the provider will not send the `/auth/details` validation request at all during initialization. If omitted, the `OVH_IGNORE_INIT_ERROR` environment variable is used. This allows the provider to load even with invalid or absent credentials, but any actual API calls will still fail unless the target endpoint doesn't require authentication. This is intended for development/testing purposes only where valid credentials are not available but the provider configuration must be present.

* `profile` - (Optional) The name of the OVH configuration profile to use from the `.ovh.conf` file. Uses the `[profile:<name>]` section format. If omitted, the `OVH_PROFILE` environment variable is used.

## Terraform State storage in an OVHcloud Object Storage (S3 compatibility)

In order to store your Terraform states on a High Performance (S3) OVHcloud Object Storage, please follow the [guide](https://help.ovhcloud.com/csm/en-public-cloud-compute-terraform-high-perf-object-storage-backend-state?id=kb_article_view&sysparm_article=KB0051345).

## Testing and Development

In order to run the Acceptance Tests for development, the following environment variables must also be set:

* `OVH_ENDPOINT` - possible value are: `ovh-eu`, `ovh-ca`, `ovh-us`, `soyoustart-eu`, `soyoustart-ca`, `kimsufi-ca`, `kimsufi-eu`, `runabove-ca`

* `OVH_IPLB_SERVICE_TEST` - The ID of the IP Load Balancer to use
* `OVH_IPLB_IPFO_TEST`- An array of FailOver IPs (also known as Additional IPs) that shall be associated with the IPLB Service

* `OVH_VRACK_SERVICE_TEST` - The ID of the vRack to use.

* `OVH_VRACK_PUBLIC_ROUTING_PRIORITY_REGION_TEST` - The region of the vRack for the Public Routing Priority to test.
* `OVH_VRACK_PUBLIC_ROUTING_PRIORITY_ID_TEST` - The Id of the Public Routing Priority to test, it is used for import only.
* `OVH_VRACK_PUBLIC_ROUTING_PRIORITY_AZ_A_TEST` - An AZ of the vRack for the Public Routing Priority to test.
* `OVH_VRACK_PUBLIC_ROUTING_PRIORITY_AZ_B_TEST` - An AZ of the vRack for the Public Routing Priority to test.
* `OVH_VRACK_PUBLIC_ROUTING_PRIORITY_AZ_C_TEST` - An AZ of the vRack for the Public Routing Priority to test.

* `OVH_CLOUD_LOADBALANCER_ID_TEST` - The ID of the LoadBalancer to use.

* `OVH_CLOUD_MANAGED_DATABASE_POSTGRESQL_VERSION_TEST` - The version of the PostgreSQL service the `ovh_cloud_managed_database*` resources are tested with.

* `OVH_CLOUD_MANAGED_DATABASE_POSTGRESQL_PLAN_TEST` - The plan of the PostgreSQL service to test.

* `OVH_CLOUD_MANAGED_DATABASE_POSTGRESQL_FLAVOR_TEST` - The node flavor of the PostgreSQL service to test.

* `OVH_CLOUD_MANAGED_DATABASE_POSTGRESQL_REGION_TEST` - The region of the PostgreSQL service to test, in the format of the API v2, such as `eu-west-gra`.

* `OVH_CLOUD_MANAGED_DATABASE_POSTGRESQL_NETWORK_REGION_TEST` - Optional. The region, such as `GRA11`, of a private network that the tests create and attach the PostgreSQL service to. Needed when the project only offers PostgreSQL on a private network.

* `OVH_CLOUD_MANAGED_DATABASE_POSTGRESQL_NODES_COUNT_TEST` - Optional. The number of nodes of the PostgreSQL service to test. Needed by a plan of more than one node: the API doesn't apply the minimum of the plan when it is unset.

* `OVH_CLOUD_MANAGED_DATABASE_POSTGRESQL_INTEGRATION_DESTINATION_TEST` - The ID of an existing service that `ovh_cloud_managed_database_integration` integrates the tested PostgreSQL service with.

* `OVH_CLOUD_MANAGED_DATABASE_POSTGRESQL_INTEGRATION_TYPE_TEST` - The type of that integration, such as `GRAFANA_DATASOURCE`, which must link PostgreSQL to the engine of the destination service.

* `OVH_CLOUD_MANAGED_DATABASE_POSTGRESQL_INTEGRATION_PARAMETERS_TEST` - Optional. The parameters of that integration, as a Terraform map such as `{ datasource_name = "pg" }`.

* `OVH_CLOUD_MANAGED_DATABASE_{MONGODB,MYSQL,VALKEY}_*_TEST`, `OVH_CLOUD_MANAGED_ANALYTICS_{CLICKHOUSE,GRAFANA,KAFKA,KAFKA_CONNECT,KAFKA_MIRROR_MAKER,OPENSEARCH}_*_TEST` - The same `VERSION`, `PLAN`, `FLAVOR`, `REGION` and optional `NETWORK_REGION` and `NODES_COUNT` variables for the service of each other engine tested, such as `OVH_CLOUD_MANAGED_ANALYTICS_KAFKA_CONNECT_VERSION_TEST`. The tests of an engine are skipped until its four required variables are set. The MongoDB plan defaults to `production`, whose 3 nodes need `NODES_COUNT` set to 3.

* `OVH_CLOUD_MANAGED_ANALYTICS_KAFKA_INTEGRATION_DESTINATION_TEST`, `OVH_CLOUD_MANAGED_ANALYTICS_KAFKA_INTEGRATION_TYPE_TEST`, `OVH_CLOUD_MANAGED_ANALYTICS_KAFKA_INTEGRATION_PARAMETERS_TEST` - The same integration variables for `ovh_cloud_managed_analytics_integration` and the tested Kafka service, with a type such as `KAFKA_CONNECT`.

* `OVH_CLOUD_PRIVATE_ENDPOINT_SERVICE_TEST` - The name of the service to expose through the private endpoint to test.

* `OVH_CLOUD_PRIVATE_ENDPOINT_TIER_TEST` - The tier of the service to expose through the private endpoint to test.

* `OVH_CLOUD_PRIVATE_ENDPOINT_SUBNET_TEST` - The ID of the subnet to allocate the private endpoint in.

* `OVH_CLOUD_PRIVATE_ENDPOINT_NETWORK_TEST` - The ID of the network to allocate the private endpoint in. It must hold `OVH_CLOUD_PRIVATE_ENDPOINT_SUBNET_TEST` as its single IPv4 subnet.

* `OVH_CLOUD_PRIVATE_ENDPOINT_VIP_ADDRESS_TEST` - A free private IP address of the subnet allocation pool, used to test a pinned endpoint address.

* `OVH_CLOUD_PROJECT_SERVICE_TEST` - The ID of your public cloud project.

* `OVH_CLOUD_PROJECT_CONTAINERREGISTRY_OIDC_ENDPOINT_TEST` - The OIDC endpoint of the container registry to test.

* `OVH_CLOUD_PROJECT_CONTAINERREGISTRY_REGION_TEST` - The region of the container registry to test.

* `OVH_CLOUD_PROJECT_DATABASE_ENGINE_TEST` - The name of the database engine to test.

* `OVH_CLOUD_PROJECT_DATABASE_VERSION_TEST` - The version of the database engine to test.

* `OVH_CLOUD_PROJECT_DATABASE_KAFKA_VERSION_TEST` - The version of the kafka to test. if not set `OVH_CLOUD_PROJECT_DATABASE_VERSION_TEST` is used.

* `OVH_CLOUD_PROJECT_DATABASE_MONGODB_VERSION_TEST` - The version of the mongodb to test. if not set `OVH_CLOUD_PROJECT_DATABASE_VERSION_TEST` is used.

* `OVH_CLOUD_PROJECT_DATABASE_OPENSEARCH_VERSION_TEST` - The version of the opensearch to test. if not set `OVH_CLOUD_PROJECT_DATABASE_VERSION_TEST` is used.

* `OVH_CLOUD_PROJECT_DATABASE_POSTGRESQL_VERSION_TEST` - The version of the postgresql to test. if not set `OVH_CLOUD_PROJECT_DATABASE_VERSION_TEST` is used.

* `OVH_CLOUD_PROJECT_DATABASE_CLICKHOUSE_VERSION_TEST` - The version of the clickhouse to test. if not set `OVH_CLOUD_PROJECT_DATABASE_VERSION_TEST` is used.

* `OVH_CLOUD_PROJECT_DATABASE_VALKEY_VERSION_TEST` - The version of the valkey to test. if not set `OVH_CLOUD_PROJECT_DATABASE_VERSION_TEST` is used.

* `OVH_CLOUD_PROJECT_DATABASE_REGION_TEST` - The region of the database service to test.

* `OVH_CLOUD_PROJECT_DATABASE_CLICKHOUSE_REGION_TEST` - The region of the clickhouse to test. if not set `OVH_CLOUD_PROJECT_DATABASE_REGION_TEST` is used.

* `OVH_CLOUD_PROJECT_DATABASE_FLAVOR_TEST` - The node flavor of the database service to test.

* `OVH_CLOUD_PROJECT_DATABASE_CLICKHOUSE_FLAVOR_TEST` - The node flavor of the clickhouse to test. if not set `OVH_CLOUD_PROJECT_DATABASE_FLAVOR_TEST` is used.

* `OVH_CLOUD_PROJECT_DATABASE_IP_RESTRICTION_IP_TEST` - The IP restriction to test.

* `OVH_CLOUD_PROJECT_FAILOVER_IP_TEST` - The ip address of your public cloud failover ip.

* `OVH_CLOUD_PROJECT_FAILOVER_IP_ROUTED_TO_1_TEST` - The GUID of an instance to which failover IP addresses can be attached

* `OVH_CLOUD_PROJECT_FAILOVER_IP_ROUTED_TO_2_TEST` - The GUID of a secondary instance to which failover IP addresses can be attached. There must be 2 as associations can only be updated not removed. To test effectively, the failover ip address must be moved between instances

* `OVH_CLOUD_PROJECT_FLAVOR_ID_TEST` - The ID of the Flavor to test

* `OVH_CLOUD_PROJECT_IMAGE_ID_TEST` - The ID of the image to test

* `OVH_CLOUD_PROJECT_INSTANCE_ID_TEST` - The ID of the instance to test

* `OVH_CLOUD_PROJECT_INSTANCE_NAME_TEST` - The Name of the instance to test

* `OVH_CLOUD_PROJECT_KMS_DOMAIN_ID_TEST` - The ID of the OKMS domain that owns the service key of the customer-managed key (CMK) volume tests. The CMK tests are skipped when it is not set.

* `OVH_CLOUD_PROJECT_KMS_SERVICE_KEY_ID_TEST` - The ID of the OKMS service key that encrypts the volumes of the CMK tests. The CMK tests are skipped when it is not set.

* `OVH_CLOUD_PROJECT_KUBE_REGION_TEST` - The region of your public cloud kubernetes project.

* `OVH_CLOUD_PROJECT_KUBE_VERSION_TEST` - The version of your public cloud kubernetes project.
* `OVH_CLOUD_PROJECT_KUBE_PREV_VERSION_TEST` - The previous version of your public cloud kubernetes project. This is used to test upgrade.

* `OVH_CLOUD_PROJECT_REGION_TEST` - The Name of the region to test

* `OVH_CLOUD_PROJECT_SSH_NAME_TEST` - The Name of the SSH Key to test

* `OVH_DEDICATED_SERVER` - The name of the dedicated server to test dedicated_server_networking resource.

* `OVH_DEDICATED_CEPH` - The service name of your dedicated CEPH (Cloud Disk Array) to test the dedicated_ceph data source and the dedicated_ceph_acl, dedicated_ceph_pool and dedicated_ceph_user resources. The tests create and delete pools and users on it.

* `OVH_NASHA_SERVICE_TEST` - The name of your HA-NAS service.

* `OVH_ZONE_TEST` - The domain you own to test the domain_zone resource.

* `OVH_IP_TEST`, `OVH_IP_BLOCK_TEST`, `OVH_IP_REVERSE_TEST` - The values you have to set for testing ip reverse resources.

* `OVH_IP_MOVE_SERVICE_NAME_TEST` - The value you have to set for testing ip move resources.

* `OVH_DBAAS_LOGS_SERVICE_TEST` - The name of your Dbaas logs service.

* `OVH_DBAAS_LOGS_LOGSTASH_VERSION_TEST` - The name of your Dbaas logs Logstash version.

* `OVH_TESTACC_ORDER_VRACK` - set this variable to "yes" will order vracks.

* `OVH_TESTACC_ORDER_VRACKSERVICES` - set this variable to "yes" will order and test Vrack Services.

* `OVH_TESTACC_VRACK_SERVICES_ID_TEST` - The ID of your vRack Service. It must be attached to a vRack for the eligible dedicated server interfaces data source test.

* `OVH_VRACK_SERVICES_SUBNET_AZ` - The availability zone of the Vrack Services test subnet, in `OVH_VRACK_SERVICES_REGION`.

* `OVH_TESTACC_ORDER_VRACK_SERVICES_BGP` - set this variable to "yes" will order and test the BGP option of Vrack Services.

* `OVH_VRACK_SERVICES_BGP_ALLOWED_PREFIX_TEST` - An IPv4 block of your account, parked and eligible for BGP (/24 to /30), routed then unrouted by the BGP option test. Allowed prefix steps are skipped when not set.

* `OVH_VRACK_SERVICES_NETBOOT_INTERFACE_UUID_TEST` - The UUID of a dedicated server interface, used by the Vrack Services netboot test. The dedicated server must be in the `OVH_VRACK_SERVICE_TEST` vRack and in the `OVH_VRACK_SERVICES_SUBNET_AZ` availability zone, where netboot must be available. This vRack must not have a Vrack Services attached yet: the test attaches the one it orders, and a vRack accepts a single Vrack Services.

* `OVH_TESTACC_ORDER_CLOUDPROJECT` - set this variable to "yes" will order cloud projects.

* `OVH_TESTACC_ORDER_DOMAIN` - set this variable to "mydomain.ovh" to run tests for domain zones.

* `OVH_VPS_PLAN_CODE` - The plan code of the VPS that `TestAccVPSResource_order` orders, such as `vps-2025-model1`, with `OVH_TESTACC_ORDER_VPS` set. The order is billed.

* `OVH_VPS_REGION` - The region of the VPS that `TestAccVPSResource_order` orders, such as `eu-west-gra`.

* `OVH_VPS_IMAGE_NAME` - The image of the VPS that `TestAccVPSResource_order` orders, such as `Debian 12`.

* `OVH_VPS_ORDER_OPTIONS` - The plan codes of the options ordered with the VPS that `TestAccVPSResource_order` orders, separated by commas: one option of each mandatory addon family of the plan, such as `option-auto-backup-2027-1-model1,option-storage-local-2027-model1` for `vps-2027-model1`.

* `OVH_HOSTING_PRIVATEDATABASE_SERVICE_TEST` - Set a Webhosting database service name to test

* `OVH_HOSTING_PRIVATEDATABASE_NAME_TEST` - The database name created of your service name

* `OVH_HOSTING_PRIVATEDATABASE_USER_TEST` - The username of your private database to test

* `OVH_HOSTING_PRIVATEDATABASE_PASSWORD_TEST` - The password of your private database's user to test

* `OVH_HOSTING_PRIVATEDATABASE_GRANT_TEST` - The grant of your private database's user to test

* `OVH_HOSTING_PRIVATEDATABASE_WHITELIST_IP_TEST` - Whitelist an IP address to connect to your instance

* `OVH_HOSTING_PRIVATEDATABASE_WHITELIST_NAME_TEST` - Set a custom label to your whitelisted IP address

* `OVH_HOSTING_PRIVATEDATABASE_WHITELIST_SERVICE_TEST` - Set this variable to `true` to authorize service access the whitelisted IP address

* `OVH_HOSTING_PRIVATEDATABASE_WHITELIST_SFTP_TEST` - Set this variable to `true` to authorize SFTP access to a whitelisted IP address

* `OVH_CLOUD_PROJECT_WORKFLOW_BACKUP_REGION_TEST` - The openstack region in which the workflow will be defined
* `OVH_CLOUD_PROJECT_WORKFLOW_BACKUP_INSTANCE_ID_TEST` - The openstack id of the instance to backup

* `OVH_TESTACC_ORDER_STORAGE_EFS` - Set this variable to "yes" will order an EFS
* `OVH_STORAGE_EFS_SERVICE_TEST` - The service name of your Enterprise File Storage service

* `OVH_DEDICATED_CLOUD_TEST` - The service name of your Hosted Private Cloud (dedicatedCloud/PCC) to test against
* `OVH_DEDICATED_CLOUD_OBJECT_ID_TEST` - The VMware MoRef of an existing object (e.g. a cluster) in the target PCC to grant a test object right on

### Using a locally built terraform-provider-ovh

If you wish to test the provider from the local version you just built, you can try the following method.

First install the terraform provider binary into your local plugin repository:

```sh
# Set your target environment (OS_architecture): linux_amd64, darwin_amd64...
$ export ENV="linux_amd64"
$ make build
...
$ mkdir -p ~/.terraform.d/plugins/terraform.local/local/ovh/0.0.1/$ENV
$ cp $GOPATH/bin/terraform-provider-ovh ~/.terraform.d/plugins/terraform.local/local/ovh/0.0.1/$ENV/terraform-provider-ovh_v0.0.1
```

Then create a terraform configuration using this exact provider:

```terraform
terraform {
  required_providers {
    ovh = {
      source = "terraform.local/local/ovh"
      version = "0.0.1"
    }
  }
}

data "ovh_me" "me" {}

output "me" {
  value = data.ovh_me.me
}
```

This allows you to use your unreleased version of the provider. The version number is not important and you can use whatever you like in this example but you need to stay coherent between the configuration, the directory structure and the binary filename.
