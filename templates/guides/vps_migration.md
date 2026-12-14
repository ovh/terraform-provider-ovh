---
page_title: "Migrating VPS configurations to version 3.0.0"
---

# Migrating VPS configurations to version 3.0.0

Version 3.0.0 of the provider rewrites the `ovh_vps` and `ovh_vpss` data sources on the schema of the VPS API v2. A configuration that reads them must be updated: the first `terraform plan` after the upgrade fails on every attribute that was renamed or removed.

This guide maps each attribute of the previous version to its replacement.

## What changes

- The settings you requested for the VPS are at the root: `display_name`, `power_state`, `location`, `installation` and `options`.
- What the VPS currently runs is in `current_state`: name, power state, image, region, hardware model, IP addresses and options.
- The VPS is identified by `id`, its service name, such as `vps-1a2b3c4d.vps.ovh.net`.
- Reading a VPS that does not exist or whose service is expired fails. The previous version returned an empty `id` instead.

Data sources keep nothing in the state between two runs: once the configuration is updated, no state operation is needed.

## `ovh_vps` data source

| Previous attribute | New attribute |
|---|---|
| `service_name` (argument) | `id` (argument) |
| `id`, `name` | `id` |
| `displayname` | `display_name` for the name you requested, `current_state.display_name` for the current name |
| `state` | `current_state.power_state` (see the values below), and `power_state` for the state you requested |
| `vcore` | `current_state.model.vcpus` |
| `memory` | `current_state.model.ram`, in MB as before |
| `ips` | `current_state.ip_addresses[*].ip`, with the IP version in `current_state.ip_addresses[*].version` |
| `datacenter.name`, `datacenter.longname` | `current_state.location.region`, an OVHcloud region code in upper case, such as `EU-WEST-GRA`, as the enums of the API v2 will be. `GET /v2/location` and the other API v2 regions still answer in lower case: compare them with `upper()`. |
| `zone` | `current_state.location.region` |
| `netbootmode` | Removed. A VPS in rescue mode reads `current_state.power_state = "RESCUE"` |
| `model.name`, `model.offer`, `model.version` | Removed. `current_state.model` now holds the hardware of the VPS: `vcpus`, `ram` and `disk` |
| `urn` | `iam.urn` |
| `type` | Removed |
| `cluster` | Removed |
| `keymap` | Removed |
| `slamonitoring` | Removed |
| `offertype` | Removed |

The values of `state` map to `current_state.power_state` as follows:

| Previous `state` | `current_state.power_state` | `power_state` |
|---|---|---|
| `running`, `backuping` | `ACTIVE` | `ACTIVE` |
| `stopped` | `SHUTOFF` | `SHUTOFF` |
| `rescued` | `RESCUE` | `RESCUE` |
| `installing`, `rebooting`, `stopping`, `upgrading`, `maintenance` | `UNKNOWN` | null |

Reading the region calls `GET /v2/location`, which the previous version did not call. When your credentials are not allowed to call it, for instance a consumer key whose access rules only allow `GET /vps/*`, `location.region` and `current_state.location.region` are null and the read emits a warning that gives the reason. To allow it, add the access rule `GET /location` to your consumer key: access rules do not include the API version.

The data source reads the VPS through several routes under `/vps/{serviceName}`, some of which the previous version did not call: your consumer key needs the access rule `GET /vps/*`.

The new data source also exposes attributes that had no equivalent: `current_state.installation.from` (the image installed on the VPS), `current_state.model.disk`, `options.auto_backup`, `current_state.options` (automated backup, snapshot and additional disk options), and `iam` (`id`, `urn`, `display_name` and `tags` of the VPS in IAM). `installation.from` holds the source you requested to install the VPS from: until the VPS API v2 is available, the API keeps no such request and its fields are null, so read the image of the VPS from `current_state.installation.from`.

Before:

```terraform
data "ovh_vps" "my_vps" {
  service_name = "vps-1a2b3c4d.vps.ovh.net"
}

output "vps_ips" {
  value = data.ovh_vps.my_vps.ips
}

output "vps_datacenter" {
  value = data.ovh_vps.my_vps.datacenter.name
}
```

After:

```terraform
data "ovh_vps" "my_vps" {
  id = "vps-1a2b3c4d.vps.ovh.net"
}

output "vps_ips" {
  value = data.ovh_vps.my_vps.current_state.ip_addresses[*].ip
}

output "vps_region" {
  value = data.ovh_vps.my_vps.current_state.location.region
}
```

## `ovh_vpss` data source

| Previous attribute | New attribute |
|---|---|
| `result` | `vps[*].id` |

Each element of `vps` now carries the attributes of the `ovh_vps` data source, so reading the details of every VPS no longer needs one `ovh_vps` data source per VPS.

`vps` is sorted by `id`, as `result` was. A VPS whose service is expired is left out of the list, with a warning that names it.

The previous version only called `GET /vps`. The new one also reads each VPS: your consumer key needs the access rules `GET /vps` and `GET /vps/*`, and `GET /location` to read the regions. Each VPS is read in full, which costs at least five API calls per VPS, more when it has options. The VPS are read eight at a time, so reading the list of an account with many VPS takes longer than listing their ids.

Before:

```terraform
data "ovh_vpss" "all" {}

output "vps_ids" {
  value = data.ovh_vpss.all.result
}
```

After:

```terraform
data "ovh_vpss" "all" {}

output "vps_ids" {
  value = data.ovh_vpss.all.vps[*].id
}
```
