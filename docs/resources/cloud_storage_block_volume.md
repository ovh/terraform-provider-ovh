---
subcategory: "Block Storage"
---

# ovh_cloud_storage_block_volume

Creates a block storage volume in a public cloud project.

## Example Usage

```terraform
resource "ovh_cloud_storage_block_volume" "volume" {
  service_name = "xxxxxxxxxx"
  name         = "my-volume"
  size         = 10
  region       = "GRA11"
  volume_type  = "CLASSIC"
}
```

### Create from backup

```terraform
resource "ovh_cloud_storage_block_volume" "restored" {
  service_name = "xxxxxxxxxx"
  name         = "my-restored-volume"
  size         = 10
  region       = "GRA11"
  volume_type  = "CLASSIC"

  create_from = {
    backup_id = "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
  }
}
```

### Create with a customer-managed key (CMK)

```terraform
resource "ovh_cloud_storage_block_volume" "cmk_volume" {
  service_name = "xxxxxxxxxx"
  name         = "my-cmk-volume"
  size         = 10
  region       = "GRA11"
  volume_type  = "HIGH_SPEED"

  encryption = {
    enabled = true
    kms = {
      domain_id      = "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
      service_key_id = "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
    }
  }
}
```

## Argument Reference

The following arguments are supported:

* `service_name` - (Required) Service name of the resource representing the id of the cloud project. **Changing this value recreates the resource.**
* `name` - (Required) Volume name.
* `size` - (Required) Size of the volume in GB.
* `region` - (Required) Region where the volume will be created. **Changing this value recreates the resource.**
* `volume_type` - (Optional) Volume type (`CLASSIC`, `HIGH_SPEED`, `HIGH_SPEED_GEN2`). Can be changed after creation (triggers online retype).
* `encryption` - (Optional, Computed) Encryption configuration for the volume. When omitted, the volume keeps the encryption that the API reports. **A configured `enabled` or `kms` value that differs from the volume recreates the resource.**
  * `enabled` - (Optional, Computed) Whether the volume is encrypted at rest with LUKS. **Changing this value recreates the resource.**
  * `kms` - (Optional, Computed) Customer-managed key (CMK) reference used to encrypt the volume. When omitted, it holds the key of the volume, for example the key inherited from a source backup or snapshot. Removing it from the configuration plans no change. **A configured key that differs from the key of the volume recreates the resource.**
    * `domain_id` - (Optional, Computed) OKMS domain ID owning the service key.
    * `service_key_id` - (Optional, Computed) OKMS service key ID used to encrypt the volume.
* `create_from` - (Optional) Source to create the volume from. **Changing this value recreates the resource.**
  * `backup_id` - (Optional) Identifier of a backup to restore the volume from.
  * `snapshot_id` - (Optional) Identifier of a snapshot to create the volume from.
  * `image_id` - (Optional) UUID of a Glance image to create the volume from. The resulting volume will be bootable.

## Attributes Reference

The following attributes are exported:

* `id` - Volume ID.
* `checksum` - Computed hash representing the current target specification value.
* `created_at` - Creation date of the volume.
* `updated_at` - Last update date of the volume.
* `resource_status` - Volume readiness in the system (`CREATING`, `DELETING`, `ERROR`, `OUT_OF_SYNC`, `READY`, `UPDATING`).
* `current_state` - Current state of the block storage volume:
  * `location` - Current location:
    * `region` - Region.
  * `name` - Volume name.
  * `size` - Size of the volume in GB.
  * `volume_type` - Volume type (`CLASSIC`, `HIGH_SPEED`, `HIGH_SPEED_GEN2`).
  * `bootable` - Whether the volume is bootable.
  * `encryption` - Encryption configuration of the volume:
    * `enabled` - Whether the volume is encrypted at rest with LUKS.
    * `kms` - Customer-managed key (CMK) reference used to encrypt the volume:
      * `domain_id` - OKMS domain ID owning the service key.
      * `service_key_id` - OKMS service key ID used to encrypt the volume.
  * `status` - Volume status (`AVAILABLE`, `IN_USE`, `CREATING`, `DELETING`, `ATTACHING`, `DETACHING`, `EXTENDING`, `ERROR`, `ERROR_DELETING`, `ERROR_BACKING_UP`, `ERROR_RESTORING`, `ERROR_EXTENDING`).

## Import

A cloud storage block volume can be imported using the `service_name` and `volume_id`, separated by `/`:

```terraform
import {
  to = ovh_cloud_storage_block_volume.volume
  id = "<service_name>/<volume_id>"
}
```

```bash
$ terraform plan -generate-config-out=volume.tf
$ terraform apply
```
