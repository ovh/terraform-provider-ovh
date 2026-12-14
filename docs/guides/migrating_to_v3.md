---
page_title: "Migrating to v3.0.0"
---

# Migrating to v3.0.0

Version v3.0.0 of the OVHcloud Terraform provider removes attributes that were deprecated in the v2 series. This guide lists every breaking change and explains how to update a configuration so that the upgrade plans no destruction or replacement.

The complete changelog can be found [here](https://github.com/ovh/terraform-provider-ovh/releases/tag/v3.0.0).

## Recommended upgrade path

Every replacement listed in this guide already exists in the latest v2 release, with three exceptions that go with the version bump: the removal of `email` from `ovh_cloud_project_alerting`, the new layout of `ovh_vrackservices`, and the rewrite of `ovh_vps` and `ovh_vpss`. Update the configuration while still on v2, so that `terraform plan` can confirm the change before the major version bump:

1. Upgrade to the latest v2 release (`version = "~> 2.27"`) and run `terraform plan`: it should show no change.
2. Apply the configuration changes described below, one section at a time, and run `terraform plan` after each of them. A plan that replaces or destroys a resource means a mapping is wrong: fix the configuration before going further.
3. Once the v2 plan is clean, upgrade to v3:

```terraform
terraform {
  required_providers {
    ovh = {
      source  = "ovh/ovh"
      version = "~> 3.0"
    }
  }
}
```

4. Run `terraform init -upgrade`, then `terraform plan`: it should show no change.

## `ovh_cloud_project_alerting`: `email` removed

The `email` attribute of the `ovh_cloud_project_alerting` resource is removed: the API no longer returns it. Delete the `email` line from the configuration. The state drops the attribute on upgrade, so the plan shows no change on the alert.

```terraform
# v2
resource "ovh_cloud_project_alerting" "my_alert" {
  service_name      = "<public cloud project ID>"
  delay             = 3600
  email             = "aaa.bbb@domain.com"
  monthly_threshold = 1000
}
```

```terraform
# v3
resource "ovh_cloud_project_alerting" "my_alert" {
  service_name      = "<public cloud project ID>"
  delay             = 3600
  monthly_threshold = 1000
}
```

~> `email` is required in v2, so it cannot be removed beforehand: delete it in the same change as the version bump of step 3.

## `ovh_cloud_instance`: `volume_ids` removed

The `volume_ids` attribute of the `ovh_cloud_instance` resource and data source is removed. Use `volumes`, a list of `{ id, role }` objects, available since v2.26.0.

| v2 | v3 |
|---|---|
| `volume_ids = [a, b]` | `volumes = [{ id = a }, { id = b }]` |
| Without `image_id`, the first entry of `volume_ids` is the boot volume | Without `image_id`, the boot volume carries `role = "BOOT"` |
| `data.ovh_cloud_instance.<name>.volume_ids` | `[for v in data.ovh_cloud_instance.<name>.volumes : v.id]` |

`role` defaults to `DATA`, so data volumes only need their `id`.

### Instance booted from an image

```terraform
# v2
resource "ovh_cloud_instance" "web" {
  service_name = "<public cloud project ID>"
  region       = "GRA11"
  name         = "web"
  flavor_id    = "<flavor ID>"
  image_id     = "<image ID>"
  volume_ids   = [ovh_cloud_storage_block_volume.data.id]

  networks = [
    { auto_assign_public_ip = true },
  ]
}
```

```terraform
# v3
resource "ovh_cloud_instance" "web" {
  service_name = "<public cloud project ID>"
  region       = "GRA11"
  name         = "web"
  flavor_id    = "<flavor ID>"
  image_id     = "<image ID>"
  volumes      = [{ id = ovh_cloud_storage_block_volume.data.id }]

  networks = [
    { auto_assign_public_ip = true },
  ]
}
```

### Instance booted from a volume

Give the first entry of the former `volume_ids` the role `BOOT`.

```terraform
# v2
resource "ovh_cloud_instance" "boot_from_volume" {
  service_name = "<public cloud project ID>"
  region       = "GRA11"
  name         = "boot-from-volume"
  flavor_id    = "<flavor ID>"
  volume_ids = [
    ovh_cloud_storage_block_volume.boot.id,
    ovh_cloud_storage_block_volume.data.id,
  ]

  networks = [
    { auto_assign_public_ip = true },
  ]
}
```

```terraform
# v3
resource "ovh_cloud_instance" "boot_from_volume" {
  service_name = "<public cloud project ID>"
  region       = "GRA11"
  name         = "boot-from-volume"
  flavor_id    = "<flavor ID>"
  volumes = [
    { id = ovh_cloud_storage_block_volume.boot.id, role = "BOOT" },
    { id = ovh_cloud_storage_block_volume.data.id },
  ]

  networks = [
    { auto_assign_public_ip = true },
  ]
}
```

!> Giving the role `BOOT` to another volume than the former first entry of `volume_ids` replaces the instance. Check that the plan shows no replacement before applying.

~> A configuration that set neither `volume_ids` nor `volumes` needs no change: the current attachments are kept. To detach every data volume, set `volumes = []`.

## `ovh_dedicated_server_update`: removed

The `ovh_dedicated_server_update` resource, deprecated since v2.0.0, is removed. Manage the server with `ovh_dedicated_server`, which takes the same attributes (`boot_id`, `boot_script`, `efi_bootloader_path`, `monitoring`, `state`, `display_name`): import the server into it, and remove `ovh_dedicated_server_update` from the state without touching the server.

```terraform
# v2
resource "ovh_dedicated_server_update" "server" {
  service_name = "<service name>"
  boot_id      = data.ovh_dedicated_server_boots.rescue.result[0]
  monitoring   = true
  state        = "ok"
  display_name = "Some human-readable name"
}
```

```terraform
# v3
import {
  to = ovh_dedicated_server.server
  id = "<service name>"
}

resource "ovh_dedicated_server" "server" {
  boot_id                    = data.ovh_dedicated_server_boots.rescue.result[0]
  monitoring                 = true
  state                      = "ok"
  display_name               = "Some human-readable name"
  keep_service_after_destroy = true
}

removed {
  from = ovh_dedicated_server_update.server

  lifecycle {
    destroy = false
  }
}
```

The `import` block needs Terraform 1.5 or later, and the `removed` block Terraform 1.7 or later. Delete both blocks once the change is applied.

!> Destroying `ovh_dedicated_server_update` only removed it from the state, while destroying `ovh_dedicated_server` terminates the server. Keep `keep_service_after_destroy = true` to keep the v2 behavior, and apply it before any destroy, so that the value is in the state.

## `ovh_vrack_ip`: `zone` removed

The read-only `zone` attribute of the `ovh_vrack_ip` resource is removed. Delete every expression that reads `ovh_vrack_ip.<name>.zone`. The configuration of the resource does not change, and the upgrade plans no change on the IP block.

## `ovh_vrackservices`: service ranges moved out of the subnets

The `ovh_vrackservices` resource and the `ovh_vrackservices` and `ovh_vrackservicess` data sources follow the vRack Services API revision that adds BGP. The service ranges are no longer nested in the subnets, each subnet names its availability zone, and the product status becomes a configuration status.

| v2 | v3 |
|---|---|
| `target_spec.subnets[].service_range` | `target_spec.services.service_range[]`, linked to its subnet by `subnet_cidr` |
| `target_spec.subnets[].service_endpoints` | `target_spec.services.service_range[].service_endpoints` |
| — | `target_spec.subnets[].az` (required) |
| `current_state.subnets[].service_range` | `current_state.services.service_range[]` |
| `current_state.subnets[].service_endpoints` | `current_state.services.service_range[].service_endpoints` |
| `current_state.subnets[].service_range.reserved_ips` | `current_state.services.service_range[].used_reserved_ips` and `remaining_reserved_ips` |
| `current_state.product_status` | `current_state.configuration_status.status` (`DRAFT`, `READY`, `SUSPENDED`): `READY` replaces `ACTIVE` |

```terraform
# v2
resource "ovh_vrackservices" "my_vrackservices" {
  ovh_subsidiary = "FR"
  plan = [
    {
      plan_code     = "vrack-services"
      duration      = "P1M"
      pricing_mode  = "default"
      configuration = [{ label = "region_name", value = "eu-west-lim" }]
    },
  ]

  target_spec = {
    subnets = [
      {
        cidr              = "192.168.0.0/24"
        service_range     = { cidr = "192.168.0.0/29" }
        service_endpoints = [{ managed_service_urn = "<managed service URN>" }]
      },
    ]
  }
}
```

```terraform
# v3
resource "ovh_vrackservices" "my_vrackservices" {
  ovh_subsidiary = "FR"
  plan = [
    {
      plan_code     = "vrack-services"
      duration      = "P1M"
      pricing_mode  = "default"
      configuration = [{ label = "region_name", value = "eu-west-lim" }]
    },
  ]

  target_spec = {
    subnets = [
      {
        az   = "eu-west-lim-a"
        cidr = "192.168.0.0/24"
      },
    ]
    services = {
      service_range = [
        {
          cidr              = "192.168.0.0/29"
          subnet_cidr       = "192.168.0.0/24"
          service_endpoints = [{ managed_service_urn = "<managed service URN>" }]
        },
      ]
    }
  }
}
```

`az` is the availability zone of the subnet. It is not exposed in v2: once on v3, read the one of an existing subnet from `current_state.subnets[].az` of the `ovh_vrackservices` data source.

The provider upgrades the saved state to the new layout, and reads `az` from the API on the next refresh. With the rewritten configuration, the plan shows no change: the vRack Services is neither replaced nor updated.

~> The new layout only exists in v3, so the configuration cannot be rewritten beforehand: rewrite it in the same change as the version bump of step 3.

~> Once the plan is clean, run `terraform apply -refresh-only` to save the upgraded state. Until then, `terraform show` and `terraform state show` fail with `schema version 0 for ovh_vrackservices.<name> in state does not match version 1 from the provider`.

## `ovh_cloud_*` data sources: `location` removed

The top-level `location` object of the data sources below is removed. Read the flat `region` and `availability_zone` attributes instead, available since v2.27.0. A data source holds no infrastructure: only the expressions that read `location` change, and the upgrade plans no change on any resource.

| v2 | v3 |
|---|---|
| `data.<type>.<name>.location.region` | `data.<type>.<name>.region` |
| `data.<type>.<name>.location.availability_zone` | `data.<type>.<name>.availability_zone` |
| `data.<type>.<name>.<list>[*].location.region` | `data.<type>.<name>.<list>[*].region` |
| `data.<type>.<name>.<list>[*].location.availability_zone` | `data.<type>.<name>.<list>[*].availability_zone` |

| Data source | List attribute of the plural data source | Replacement of `location` |
|---|---|---|
| `ovh_cloud_floating_ip`, `ovh_cloud_floating_ips` | `floating_ips` | `region`, `availability_zone` |
| `ovh_cloud_gateway`, `ovh_cloud_gateways` | `gateways` | `region`, `availability_zone` |
| `ovh_cloud_instance_flavor`, `ovh_cloud_instance_flavors` | `flavors` | `region`, `availability_zone` |
| `ovh_cloud_instance_image`, `ovh_cloud_instance_images` | `images` | `region`, `availability_zone` |
| `ovh_cloud_instance_snapshot`, `ovh_cloud_instance_snapshots` | `snapshots` | `region` |
| `ovh_cloud_key_manager_container`, `ovh_cloud_key_manager_containers` | `containers` | `region`, `availability_zone` |
| `ovh_cloud_key_manager_secret`, `ovh_cloud_key_manager_secrets` | `secrets` | `region`, `availability_zone` |
| `ovh_cloud_network_private_vrack`, `ovh_cloud_network_private_vracks` | `networks` | `region` |
| `ovh_cloud_network_private_vrack_subnet`, `ovh_cloud_network_private_vrack_subnets` | `subnets` | `region`, `availability_zone` |
| `ovh_cloud_security_group`, `ovh_cloud_security_groups` | `security_groups` | `region` |
| `ovh_cloud_storage_block_volume`, `ovh_cloud_storage_block_volumes` | `volumes` | `region`, `availability_zone` |
| `ovh_cloud_storage_block_volume_backup`, `ovh_cloud_storage_block_volume_backups` | `backups` | `region` |
| `ovh_cloud_storage_block_volume_snapshot`, `ovh_cloud_storage_block_volume_snapshots` | `snapshots` | `region`, `availability_zone` |
| `ovh_cloud_storage_file_share`, `ovh_cloud_storage_file_shares` | `file_shares` | `region`, `availability_zone` |
| `ovh_cloud_storage_file_share_network`, `ovh_cloud_storage_file_share_networks` | `share_networks` | `region`, `availability_zone` |
| `ovh_cloud_storage_object_bucket`, `ovh_cloud_storage_object_buckets` | `buckets` | `region` |
| `ovh_cloud_storage_swift_container`, `ovh_cloud_storage_swift_containers` | `containers` | `region` |

The `location` nested in `current_state` of the `ovh_cloud_*` resources is unchanged.

```terraform
# v2
data "ovh_cloud_storage_block_volume" "data" {
  service_name = "<public cloud project ID>"
  id           = "<volume ID>"
}

data "ovh_cloud_storage_block_volumes" "all" {
  service_name = "<public cloud project ID>"
}

output "volume_region" {
  value = data.ovh_cloud_storage_block_volume.data.location.region
}

output "volume_regions" {
  value = [for v in data.ovh_cloud_storage_block_volumes.all.volumes : v.location.region]
}
```

```terraform
# v3
data "ovh_cloud_storage_block_volume" "data" {
  service_name = "<public cloud project ID>"
  id           = "<volume ID>"
}

data "ovh_cloud_storage_block_volumes" "all" {
  service_name = "<public cloud project ID>"
}

output "volume_region" {
  value = data.ovh_cloud_storage_block_volume.data.region
}

output "volume_regions" {
  value = [for v in data.ovh_cloud_storage_block_volumes.all.volumes : v.region]
}
```

~> `availability_zone` is null when the resource has no availability zone, as in a 1-AZ region. Compare it with `null`, not with an empty string.

## `ovh_vps` and `ovh_vpss`: rewritten on the VPS API v2 schema

v3 rewrites the `ovh_vps` resource and the `ovh_vps` and `ovh_vpss` data sources on the VPS API v2 schema. The settings you request are at the root (`display_name`, `power_state`, `region`, `installation`, `options`), what the VPS runs is in `current_state`, and the VPS is identified by `id`, its service name. Reading a VPS that does not exist or whose service is expired fails, where v2 returned an empty `id`.

~> The new schema only exists in v3, so the configuration cannot be rewritten beforehand: rewrite it in the same change as the version bump of step 3.

### Data sources

| v2 | v3 |
|---|---|
| `service_name` (argument of `ovh_vps`) | `id` |
| `id`, `name` | `id` |
| `displayname` | `current_state.display_name` |
| `state` | `current_state.power_state` (values below) |
| `vcore`, `memory` | `current_state.model.vcpus`, `current_state.model.ram` (MB) |
| `ips` | `current_state.ip_addresses[*].ip` |
| `datacenter.name`, `datacenter.longname`, `zone` | `region`, an OVHcloud region code such as `eu-west-gra` |
| `urn` | `iam.urn` |
| `netbootmode` | Removed: a VPS in rescue mode reads `current_state.power_state = "RESCUE"` |
| `type`, `cluster`, `keymap`, `slamonitoring`, `offertype`, `model` | Removed |
| `result` (of `ovh_vpss`) | `vps[*].id`; each element of `vps` has the attributes of `ovh_vps` |

| v2 `state` | `current_state.power_state` | `power_state` |
|---|---|---|
| `running`, `backuping` | `ACTIVE` | `ACTIVE` |
| `stopped` | `SHUTOFF` | `SHUTOFF` |
| `rescued` | `RESCUE` | `RESCUE` |
| `installing`, `rebooting`, `stopping`, `upgrading`, `maintenance` | `UNKNOWN` | null |

### Resource

The state is migrated automatically by the first `terraform plan`: the VPS keeps its `id` and is not imported again.

| v2 | v3 |
|---|---|
| `service_name`, `id`, `name` | `id` (import identifier unchanged) |
| `plan[0].plan_code` | `plan_code` |
| `plan[0].configuration` `vps_datacenter` (or `zone`, `zone_type`), `zone` | `region` |
| `plan[0].configuration` `vps_os` | `installation.from.image_name` |
| `image_id` | `installation.from.image_id` |
| `plan[0].duration`, `plan[0].pricing_mode` | `order.duration`, `order.pricing_mode` |
| `plan_option` | `order.options`, the plan codes of the options (see the resource page for the mandatory addon families) |
| `public_ssh_key` | `installation.ssh_key` |
| `do_not_send_password` | `installation.send_password_by_email`, inverted |
| `state` | `power_state`, with the values above |
| `vcore`, `memory_limit`, `model.*` | `current_state.model` (`vcpus`, `ram`, `disk`) |
| `display_name`, `iam`, `order.order_id` | Unchanged |
| `ovh_subsidiary` | Removed: the subsidiary of your account is used |
| `plan[0].item_id`, `plan[0].quantity`, `order.date`, `order.expiration_date`, `order.details`, `netboot_mode`, `cluster`, `keymap`, `sla_monitoring`, `monitoring_ip_blocks`, `offer_type` | Removed |

```terraform
# v2
resource "ovh_vps" "web" {
  display_name         = "web"
  ovh_subsidiary       = data.ovh_me.my_account.ovh_subsidiary
  public_ssh_key       = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample user@laptop"
  do_not_send_password = true

  plan = [
    {
      duration     = "P1M"
      plan_code    = "vps-2025-model1"
      pricing_mode = "default"

      configuration = [
        {
          label = "vps_datacenter"
          value = "GRA"
        },
        {
          label = "vps_os"
          value = "Debian 12"
        }
      ]
    }
  ]
}
```

```terraform
# v3
resource "ovh_vps" "web" {
  plan_code    = "vps-2025-model1"
  region       = "eu-west-gra"
  display_name = "web"

  installation = {
    from = {
      image_name = "Debian 12"
    }
    ssh_key                = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample user@laptop"
    send_password_by_email = false
  }
}
```

!> Check the first `terraform plan` after the upgrade. When `plan_code` or `region` differ from the state, Terraform replaces the VPS: it terminates it and orders a new one. Copy them from `terraform state show`: for a VPS that v2 ordered, the state keeps the plan of its order, even when the VPS changed plan since. A difference of `installation.from`, `installation.ssh_key` or `installation.post_installation_script` reinstalls the VPS, which erases its disk: set `installation.from.image_name` to the value of the state to keep the VPS as it is.

~> Your consumer key needs the access rules `GET /vps` and `GET /vps/*`, `GET /location` to read the region (without it, `region` is null, with a warning), and, for a VPS that v2 imported, `GET /services` and `GET /services/*`. Access rules do not include the API version.

## Go module path

The Go module path becomes `github.com/ovh/terraform-provider-ovh/v3`. Terraform configurations are not affected: this only concerns Go code that imports the provider packages. Replace `github.com/ovh/terraform-provider-ovh/v2` with `github.com/ovh/terraform-provider-ovh/v3` in its imports and in its `go.mod`.
