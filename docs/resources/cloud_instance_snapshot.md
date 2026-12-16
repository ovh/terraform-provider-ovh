---
subcategory: "Instances"
---

# ovh_cloud_instance_snapshot

Creates an on-demand snapshot of an instance in a public cloud project.

~> By default, a destroy or a replacement of the snapshot fails while volume snapshots were made for it, which is the case when the instance had volumes attached. With `force_destroy = true`, these volume snapshots are deleted with it, even when they are not managed by this configuration. Apply the change before the destroy or the replacement: the value in the state is the one used.

## Example Usage

```terraform
resource "ovh_cloud_instance_snapshot" "snapshot" {
  service_name = "<Public cloud project id>"
  region       = "GRA11"
  instance_id  = "<instance id>"
  name         = "my-instance-snapshot"
}
```

## Argument Reference

The following arguments are supported:

* `service_name` - (Optional) Service name of the resource representing the id of the cloud project. If omitted, the `OVH_CLOUD_PROJECT_SERVICE` environment variable is used. Changing this value recreates the resource.
* `region` - (Required) Region where the snapshot will be created. Changing this value recreates the resource.
* `instance_id` - (Required) ID of the instance to snapshot. Changing this value recreates the resource.
* `name` - (Required) Snapshot name. Changing this value recreates the resource.
* `force_destroy` - (Optional) Whether a destroy or a replacement of the resource also deletes the volume snapshots made for the instance snapshot. When unset or `false`, the destroy fails while they exist. It is not sent to the API on create and update, and must be applied before the destroy to take effect.

-> Only `force_destroy` can be changed in place: any other change requires replacement.

## Attributes Reference

The following attributes are exported:

* `id` - Snapshot ID.
* `checksum` - Computed hash representing the current target specification value.
* `created_at` - Creation date of the snapshot.
* `updated_at` - Last update date of the snapshot.
* `resource_status` - Snapshot readiness in the system (`CREATING`, `DELETING`, `ERROR`, `OUT_OF_SYNC`, `READY`).
* `current_state` - Current state of the instance snapshot:
  * `instance` - Source instance reference:
    * `id` - Instance unique identifier.
  * `location` - Current location:
    * `region` - Region.
  * `min_disk` - Minimum disk size in GB required to boot.
  * `min_ram` - Minimum RAM in MB required to boot.
  * `name` - Current snapshot name.
  * `size` - Image size in bytes.
  * `status` - Image status in the backend.
  * `visibility` - Image visibility.
  * `os_type` - Operating system type of the snapshot (`LINUX`, `WINDOWS` or `BAREMETAL_LINUX`), inherited from the image the source instance was created from.

## Import

An instance snapshot can be imported using the `service_name` and the `id` of the snapshot, separated by "/":

```bash
terraform import ovh_cloud_instance_snapshot.snapshot service_name/snapshot_id
```
