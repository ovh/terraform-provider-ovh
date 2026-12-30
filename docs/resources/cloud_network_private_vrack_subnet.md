---
subcategory : "Private Network"
---

# ovh_cloud_network_private_vrack_subnet

Creates a subnet in a private network (vRack) in a public cloud project.

~> By default, a destroy or a replacement of the subnet fails while another resource uses it, or while it holds an unused interface. With `force_destroy = true`, the load balancer members and the interfaces on it are deleted, even when they are not managed by this configuration. The instances, gateways and VPN gateways are detached and kept. An interface that also has an address on another subnet only loses its address on this one. Apply the change before the destroy or the replacement: the value in the state is the one used.

## Example Usage

```terraform
resource "ovh_cloud_network_private_vrack" "network" {
  service_name = "<public cloud project ID>"
  name         = "my-private-network"
  region       = "GRA1"
}

resource "ovh_cloud_network_private_vrack_subnet" "subnet" {
  service_name = ovh_cloud_network_private_vrack.network.service_name
  network_id   = ovh_cloud_network_private_vrack.network.id
  name         = "my-subnet"
  cidr         = "10.0.0.0/24"
  dhcp_enabled = true
  gateway_ip   = "10.0.0.1"
  region       = "GRA1"

  dns_nameservers = [
    "213.186.33.99",
  ]

  allocation_pools = [
    {
      start = "10.0.0.2"
      end   = "10.0.0.254"
    },
  ]
}
```

## Argument Reference

The following arguments are supported:

* `service_name` - (Optional) Service name of the resource representing the id of the cloud project. If omitted, the `OVH_CLOUD_PROJECT_SERVICE` environment variable is used. **Changing this value recreates the resource.**
* `network_id` - (Required) Network ID of the parent private network. **Changing this value recreates the resource.**
* `name` - (Required) Subnet name.
* `cidr` - (Required) CIDR address range for the subnet (e.g. `10.0.0.0/24`). **Changing this value recreates the resource.**
* `region` - (Required) Region where the subnet will be created. **Changing this value recreates the resource.**
* `availability_zone` - (Optional) Availability zone within the region.
* `description` - (Optional) Subnet description.
* `dhcp_enabled` - (Optional) Whether DHCP is enabled on the subnet.
* `dns_nameservers` - (Optional) List of DNS nameserver addresses.
* `gateway_ip` - (Optional) Default gateway IP address.
* `allocation_pools` - (Optional) Ranges inside the subnet that addresses are handed out from automatically. When omitted on an IPv4 subnet with no gatewayIp, the whole CIDR is used except its first host address (for 10.0.0.0/24: 10.0.0.2 to 10.0.0.254). Each pool has:
  * `start` - (Required) Start IP address of the pool.
  * `end` - (Required) End IP address of the pool.
* `host_routes` - (Optional) Static routes handed to the instances of the subnet through DHCP. A list replaces the current routes. `host_routes = []` removes them all. When the attribute is left out, the current routes are kept. Each route has:
  * `destination` - (Required) CIDR reached through the next hop.
  * `next_hop` - (Required) IP address, inside the subnet, that traffic to the destination is sent to.
* `force_destroy` - (Optional) Whether a destroy or a replacement of the resource also deletes the load balancer members and the interfaces on the subnet. When unset or `false`, the destroy fails while they exist. It is not sent to the API on create and update, and must be applied before the destroy to take effect.

## Attributes Reference

The following attributes are exported:

* `id` - Subnet ID.
* `checksum` - Computed hash representing the current target specification value.
* `created_at` - Creation date of the subnet.
* `updated_at` - Last update date of the subnet.
* `resource_status` - Subnet readiness in the system (`CREATING`, `DELETING`, `ERROR`, `OUT_OF_SYNC`, `READY`, `UPDATING`).
* `current_state` - Current state of the subnet:
  * `name` - Subnet name.
  * `cidr` - CIDR address range.
  * `description` - Subnet description.
  * `dhcp_enabled` - Whether DHCP is enabled.
  * `dns_nameservers` - Configured DNS nameservers.
  * `gateway_ip` - Default gateway IP address.
  * `host_routes` - Static host routes:
    * `destination` - Destination CIDR.
    * `next_hop` - Next hop IP address.
  * `location` - Location details:
    * `region` - Region code.

## Import

A cloud private network subnet can be imported using the `service_name`, `network_id` and `id`, separated by `/`:

```terraform
import {
  to = ovh_cloud_network_private_vrack_subnet.subnet
  id = "<service_name>/<network_id>/<id>"
}
```

```bash
$ terraform import ovh_cloud_network_private_vrack_subnet.subnet service_name/network_id/id
```
