---
subcategory : "Gateway"
---

# ovh_cloud_gateway

Creates a gateway in a public cloud project.

~> By default, a destroy or a replacement of the gateway fails while a floating IP needs it. With `force_destroy = true`, these floating IPs are detached, even when they are not managed by this configuration, and they are kept. Apply the change before the destroy or the replacement: the value in the state is the one used.

## Example Usage

```terraform
resource "ovh_cloud_network_private_vrack" "network" {
  service_name = "<public cloud project ID>"
  name         = "my-private-network"
  region       = "GRA11"
}

resource "ovh_cloud_network_private_vrack_subnet" "subnet" {
  service_name = ovh_cloud_network_private_vrack.network.service_name
  network_id   = ovh_cloud_network_private_vrack.network.id
  name         = "my-subnet"
  cidr         = "10.0.0.0/24"
  region       = "GRA11"
}

resource "ovh_cloud_gateway" "gateway" {
  service_name = ovh_cloud_network_private_vrack.network.service_name
  region       = "GRA11"
  name         = "my-gateway"

  external_gateway = {
    enabled = true
    model   = "S"
  }

  subnet_ids = [ovh_cloud_network_private_vrack_subnet.subnet.id]
}
```

## Argument Reference

The following arguments are supported:

* `service_name` - (Optional) Service name of the resource representing the id of the cloud project. If omitted, the `OVH_CLOUD_PROJECT_SERVICE` environment variable is used. **Changing this value recreates the resource.**
* `region` - (Required) Region where the gateway will be created. **Changing this value recreates the resource.**
* `name` - (Required) Gateway name.
* `availability_zone` - (Optional) Availability zone for the gateway. **Changing this value recreates the resource.**
* `description` - (Optional) Gateway description.
* `external_gateway` - (Optional) External gateway configuration:
  * `enabled` - (Required) Whether the external gateway is enabled.
  * `model` - (Optional) External gateway sizing model (`S`, `M`, `L`, `XL`, `2XL`, `3XL`). Required when `enabled` is true.
* `subnet_ids` - (Optional) List of subnet IDs to attach as router interfaces.
* `force_destroy` - (Optional) Whether a destroy or a replacement of the resource also detaches the floating IPs that need the gateway. When unset or `false`, the destroy fails while they exist. It is not sent to the API on create and update, and must be applied before the destroy to take effect.

## Attributes Reference

The following attributes are exported:

* `id` - Gateway ID.
* `checksum` - Computed hash representing the current target specification value.
* `created_at` - Creation date of the gateway.
* `updated_at` - Last update date of the gateway.
* `resource_status` - Gateway readiness in the system (`CREATING`, `DELETING`, `ERROR`, `OUT_OF_SYNC`, `READY`, `UPDATING`).
* `current_state` - Current state of the gateway:
  * `name` - Gateway name.
  * `description` - Gateway description.
  * `status` - OpenStack router status (`ACTIVE`, `BUILD`, `DOWN`, `ERROR`).
  * `external_gateway` - External gateway configuration:
    * `enabled` - Whether the external gateway is enabled.
    * `model` - External gateway sizing model.
  * `external_ip` - External IP address assigned to the gateway.
  * `subnets` - Currently attached subnets:
    * `id` - Subnet ID.
  * `location` - Location details:
    * `region` - Region.
    * `availability_zone` - Availability zone.

## Import

A cloud gateway can be imported using the `service_name` and `gateway_id`, separated by `/`:

```terraform
import {
  to = ovh_cloud_gateway.gateway
  id = "<service_name>/<gateway_id>"
}
```

```bash
$ terraform import ovh_cloud_gateway.gateway service_name/gateway_id
```
