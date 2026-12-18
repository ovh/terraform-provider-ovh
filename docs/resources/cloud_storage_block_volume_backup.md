---
subcategory: "Block Storage"
---

# ovh_cloud_storage_block_volume_backup

Creates a block storage volume backup in a public cloud project.

~> By default, a destroy or a replacement of the backup fails while incremental backups are made on top of it. With `force_destroy = true`, these incremental backups are deleted with it, even when they are not managed by this configuration. Apply the change before the destroy or the replacement: the value in the state is the one used.

## Example Usage

```hcl
resource "ovh_cloud_storage_block_volume_backup" "backup" {
  service_name = "xxxxxxxxx"
  name         = "my-backup"
  description  = "Daily backup"
  region       = "GRA9"
  volume_id    = ovh_cloud_storage_block_volume.volume.id
}
```

### Restore a volume from a backup

```hcl
resource "ovh_cloud_storage_block_volume" "restored" {
  service_name = "xxxxxxxxx"
  name         = "restored-volume"
  size         = 10
  region       = "GRA9"
  volume_type  = "CLASSIC"

  create_from = {
    backup_id = ovh_cloud_storage_block_volume_backup.backup.id
  }
}
```

## Argument Reference

The following arguments are supported:

* `service_name` - (Required) The id of the public cloud project. Changing this value recreates the resource.
* `name` - (Required) The name of the backup.
* `description` - (Optional) A description for the backup.
* `region` - (Required) The region where the backup will be created. Changing this value recreates the resource.
* `volume_id` - (Required) The ID of the volume to back up. Changing this value recreates the resource.
* `force_destroy` - (Optional) Whether a destroy or a replacement of the resource also deletes the incremental backups made on top of the backup. When unset or `false`, the destroy fails while they exist. It is not sent to the API on create and update, and must be applied before the destroy to take effect.

## Attributes Reference

The following attributes are exported:

* `id` - The backup ID.
* `checksum` - Computed hash representing the current target specification value.
* `created_at` - Creation date of the backup.
* `updated_at` - Last update date of the backup.
* `resource_status` - Backup readiness in the system (`CREATING`, `DELETING`, `ERROR`, `OUT_OF_SYNC`, `READY`, `UPDATING`).
* `current_state` - Current state of the backup:
  * `location` - Current location:
    * `region` - Region.
  * `name` - Backup name.
  * `description` - Backup description.
  * `volume_id` - ID of the backed-up volume.
  * `size` - Size of the backup in GB.
  * `status` - Backup status (`AVAILABLE`, `CREATING`, `DELETED`, `DELETING`, `ERROR`, `ERROR_DELETING`, `ERROR_RESTORING`, `RESTORING`, `UNMANAGING`).
  * `volume_type` - Type of the backed-up volume (`CLASSIC`, `HIGH_SPEED`, `HIGH_SPEED_GEN2`). Null when the backup does not record it.
  * `encryption` - Encryption configuration of the backed-up volume. Null when the backup does not record it:
    * `enabled` - Whether the backed-up volume is encrypted at rest with LUKS.
    * `kms` - Customer-managed key (CMK) reference used to encrypt the backed-up volume:
      * `domain_id` - OKMS domain ID owning the service key.
      * `service_key_id` - OKMS service key ID used to encrypt the backed-up volume.

## Import

A block storage volume backup can be imported using the `service_name` and `id` separated by a `/`:

```bash
terraform import ovh_cloud_storage_block_volume_backup.backup service_name/backup_id
```
