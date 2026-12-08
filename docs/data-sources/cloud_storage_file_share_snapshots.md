---
subcategory: "File Storage"
---

# ovh_cloud_storage_file_share_snapshots (Data Source)

List the file storage snapshots (NFS share snapshots) in a public cloud project.

## Example Usage

```hcl
data "ovh_cloud_storage_file_share_snapshots" "snapshots" {
  service_name = "<public cloud project ID>"
}
```

List only the snapshots of one file share:

```hcl
data "ovh_cloud_storage_file_share_snapshots" "share_snapshots" {
  service_name = "<public cloud project ID>"
  share_id     = "<file share ID>"
}
```

## Argument Reference

* `service_name` - (Optional) The id of the public cloud project. If omitted, the `OVH_CLOUD_PROJECT_SERVICE` environment variable is used.
* `share_id` - (Optional) If set, only the snapshots of this file share are returned.

## Attributes Reference

* `share_snapshots` - List of snapshots:
  * `id` - Snapshot ID.
  * `name` - Snapshot name.
  * `description` - Snapshot description.
  * `share_id` - ID of the snapshotted file share.
  * `checksum` - Computed hash representing the current target specification value.
  * `created_at` - Creation date of the snapshot.
  * `updated_at` - Last update date of the snapshot.
  * `resource_status` - Snapshot readiness in the system (`CREATING`, `DELETING`, `ERROR`, `OUT_OF_SYNC`, `READY`, `UPDATING`).
  * `current_state` - Current state of the file storage snapshot:
    * `name` - Snapshot name.
    * `description` - Snapshot description.
    * `share_id` - ID of the snapshotted file share.
    * `size` - Size of the snapshot in GB.
    * `status` - Snapshot status (`AVAILABLE`, `CREATING`, `DELETED`, `DELETING`, `ERROR`, `ERROR_DELETING`, `MANAGE_ERROR`, `MANAGE_STARTING`, `RESTORING`, `UNMANAGED`, `UNMANAGE_ERROR`, `UNMANAGE_STARTING`). A value outside this list is passed through unchanged.
    * `location` - Current location:
      * `region` - Region.
      * `availability_zone` - Availability zone.
