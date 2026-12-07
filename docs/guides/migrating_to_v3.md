---
page_title: "Migrating to v3.0.0"
---

# Migrating to v3.0.0

Version v3.0.0 of the OVHcloud Terraform provider removes attributes that were deprecated in the v2 series. This guide lists every breaking change and explains how to update a configuration so that the upgrade plans no destruction or replacement.

The complete changelog can be found [here](https://github.com/ovh/terraform-provider-ovh/releases/tag/v3.0.0).

## Recommended upgrade path

Every replacement listed in this guide already exists in the latest v2 release, except the removal of `email` from `ovh_cloud_project_alerting`, which goes with the version bump. Update the configuration while still on v2, so that `terraform plan` can confirm the change before the major version bump:

1. Upgrade to the latest v2 release (`version = "~> 2.26"`) and run `terraform plan`: it should show no change.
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
