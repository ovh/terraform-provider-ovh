---
subcategory: "Block Storage"
---

# ovh_cloud_storage_block_volume_snapshots (Data Source)

List the snapshots of a block storage volume in a public cloud project.

## Example Usage

```hcl
data "ovh_cloud_storage_block_volume_snapshots" "snapshots" {
  service_name = "xxxxxxxxx"
  region       = "GRA9"
  volume_id    = ovh_cloud_storage_block_volume.volume.id
}
```

## Argument Reference

* `service_name` - (Optional) The id of the public cloud project. If omitted, the `OVH_CLOUD_PROJECT_SERVICE` environment variable is used.
* `region` - (Required) The region where the snapshots reside.
* `volume_id` - (Required) The ID of the volume whose snapshots to list.

## Attributes Reference

* `snapshots` - List of snapshots for the volume:
  * `id` - Snapshot ID.
  * `name` - Snapshot name.
  * `description` - Snapshot description.
  * `region` - Region of the snapshot.
  * `availability_zone` - Availability zone of the snapshot. Not set when the snapshot has none.
  * `location` - **Deprecated**: use `region` and `availability_zone` instead. Location of the snapshot:
    * `region` - Region.
    * `availability_zone` - Availability zone. Empty in 1AZ regions.
  * `volume_id` - ID of the snapshotted volume.
  * `size` - Size of the snapshot in GB.
  * `status` - Snapshot status (`AVAILABLE`, `BACKING_UP`, `CREATING`, `DELETED`, `DELETING`, `ERROR`, `ERROR_DELETING`, `RESTORING`, `UNMANAGING`, `UPDATING`).
  * `resource_status` - Snapshot readiness in the system (`CREATING`, `DELETING`, `ERROR`, `OUT_OF_SYNC`, `READY`, `UPDATING`).
