---
subcategory: "Block Storage"
---

# ovh_cloud_storage_block_volume

Creates a block storage volume in a public cloud project.

~> By default, a destroy or a replacement of the volume fails while it has snapshots. With `force_destroy = true`, its snapshots are deleted with it, even when they are not managed by this configuration. Apply the change before the destroy or the replacement: the value in the state is the one used.

## Example Usage

```terraform
resource "ovh_cloud_storage_block_volume" "volume" {
  service_name = "<Public cloud project id>"
  name         = "my-volume"
  size         = 10
  region       = "GRA11"
  volume_type  = "CLASSIC"
}
```

### Create from backup

`size` and `volume_type` default to the values of the source, and the encryption always follows the source, so they can be left out:

```terraform
resource "ovh_cloud_storage_block_volume" "restored" {
  service_name = "<Public cloud project id>"
  name         = "my-restored-volume"
  region       = "GRA11"

  create_from = {
    backup_id = "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
  }
}
```

### Create with a customer-managed key (CMK)

```terraform
resource "ovh_cloud_storage_block_volume" "cmk_volume" {
  service_name = "<Public cloud project id>"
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
* `size` - (Optional) Size of the volume in GB. Required for an empty volume or one created from an image. With `create_from.backup_id` or `create_from.snapshot_id`, defaults to the size of the source, and an explicit value must not be smaller than the source.
* `region` - (Required) Region where the volume will be created. **Changing this value recreates the resource.**
* `volume_type` - (Optional) Volume type (`CLASSIC`, `HIGH_SPEED`, `HIGH_SPEED_GEN2`). Can be changed after creation (triggers online retype).
* `encryption` - (Optional, Computed) Encryption configuration for the volume. When omitted, the volume keeps the encryption that the API reports. With `create_from.backup_id` or `create_from.snapshot_id`, the source decides the encryption, customer-managed key included: leave `encryption` unset, as a value that differs from the source is replaced by the source one and fails the apply. The plan shows a warning when both are set. **A configured `enabled` or `kms` value that differs from the volume recreates the resource.**
  * `enabled` - (Optional, Computed) Whether the volume is encrypted at rest with LUKS. **Changing this value recreates the resource.**
  * `kms` - (Optional, Computed) Customer-managed key (CMK) reference used to encrypt the volume. When omitted, it holds the key of the volume, for example the key inherited from a source backup or snapshot. Removing it from the configuration plans no change. **A configured key that differs from the key of the volume recreates the resource.**
    * `domain_id` - (Optional, Computed) OKMS domain ID owning the service key.
    * `service_key_id` - (Optional, Computed) OKMS service key ID used to encrypt the volume.
* `create_from` - (Optional) Source to create the volume from. Set at most one of `backup_id`, `snapshot_id` and `image_id`. **Changing this value recreates the resource.**
  * `backup_id` - (Optional) Identifier of a backup to restore the volume from. `size` and `volume_type` default to the source values, and `encryption` follows the source.
  * `snapshot_id` - (Optional) Identifier of a snapshot to create the volume from. `size` and `volume_type` default to the source values, and `encryption` follows the source.
  * `image_id` - (Optional) UUID of a Glance image to create the volume from. The resulting volume will be bootable. `volume_type` and `size` are required.
* `force_destroy` - (Optional) Whether a destroy or a replacement of the resource also deletes the snapshots of the volume. When unset or `false`, the destroy fails while they exist. It is not sent to the API on create and update, and must be applied before the destroy to take effect.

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
