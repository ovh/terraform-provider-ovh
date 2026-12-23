---
subcategory : "File Storage"
---

# ovh_cloud_storage_file_share

Creates a file storage share (NFS) in a public cloud project.

~> By default, a destroy or a replacement of the file storage fails while it has snapshots. With `force_destroy = true`, its snapshots are deleted with it, even when they are not managed by this configuration. Apply the change before the destroy or the replacement: the value in the state is the one used.

## Example Usage

```terraform
resource "ovh_cloud_storage_file_share" "share" {
  service_name     = "<Public cloud project id>"
  name             = "my-share"
  size             = 150
  region           = "GRA11"
  protocol         = "NFS"
  share_type       = "STANDARD_1AZ"
  share_network_id = "<share network id>"
  description      = "My NFS share"

  encryption = {
    enabled = true
  }
}
```

### Create on a private subnet

```terraform
resource "ovh_cloud_storage_file_share" "share_on_subnet" {
  service_name = "<Public cloud project id>"
  name         = "my-share-on-subnet"
  size         = 150
  region       = "GRA11"
  protocol     = "NFS"
  share_type   = "STANDARD_1AZ"

  network = {
    subnet_id = "<subnet id>"
  }
}
```

With `network`, the API reuses the share network it created for another file share on that subnet. Without one, it creates a share network on that subnet, named like the file share. Its ID is returned in `share_network_id`. That share network is deleted with the last file share that uses it.

### Create from a snapshot

```terraform
resource "ovh_cloud_storage_file_share_snapshot" "snapshot" {
  service_name = ovh_cloud_storage_file_share.share.service_name
  share_id     = ovh_cloud_storage_file_share.share.id
  name         = "my-snapshot"
}

resource "ovh_cloud_storage_file_share" "share_from_snapshot" {
  service_name = ovh_cloud_storage_file_share.share.service_name
  name         = "my-share-from-snapshot"
  region       = "GRA11"
  protocol     = "NFS"

  create_from = {
    snapshot_id = ovh_cloud_storage_file_share_snapshot.snapshot.id
  }
}
```

When `create_from` is set, the new file share takes its `share_type`, `encryption` and, if omitted, `share_network_id` and `network` from the snapshot's source file share, and its `size` from the snapshot if omitted. The snapshot must be `available` and in the same `region`.

## Argument Reference

The following arguments are supported:

* `service_name` - (Required) Service name of the resource representing the id of the cloud project. **Changing this value recreates the resource.**
* `name` - (Required) File share name.
* `size` - (Optional) Size of the file share in GB. Required unless `create_from` is set. With `create_from`, defaults to the snapshot size and must not be smaller than it.
* `region` - (Required) Region where the file share will be created. **Changing this value recreates the resource.**
* `protocol` - (Required) File share protocol (`NFS`). **Changing this value recreates the resource.**
* `share_type` - (Optional) File share type (e.g. `STANDARD_1AZ`). Required unless `create_from` is set. With `create_from`, the type of the snapshot's source file share is used: leave it unset or set it to that value. **Changing this value recreates the resource.**
* `share_network_id` - (Optional) ID of a pre-existing share network to attach the file share to. Conflicts with `network`; one of them is required unless `create_from` is set. With `network`, it holds the ID of the share network the API reuses or creates. With `create_from`, defaults to the share network of the snapshot's source file share and must be that same share network when set. **Changing this value recreates the resource.**
* `network` - (Optional) Private network and subnet of the file share's share network. The API reuses the share network it created for another file share on that subnet. Without one, it creates a share network on that subnet, named like the file share. Conflicts with `share_network_id`; one of them is required unless `create_from` is set. The share network is deleted with the last file share that uses it. With `create_from`, defaults to the `network` of the snapshot's source file share and must match it when set; a source file share attached to a pre-existing share network rejects it. **Changing this value recreates the resource.**
  * `subnet_id` - (Required) ID of the subnet of the share network to reuse or create.
  * `id` - (Optional) ID of the private network of `subnet_id`. When omitted, the network of `subnet_id` is used; when set, it must be that network.
* `availability_zone` - (Optional) Availability zone where the file share will be created. **Changing this value recreates the resource.**
* `encryption` - (Optional) Encryption configuration for the file share. Set at creation only. With `create_from`, the encryption of the snapshot's source file share is used: leave it unset or set it to that value; `enabled = true` on a snapshot of an unencrypted file share is rejected. **Changing this value recreates the resource.**
  * `enabled` - (Optional) Whether the file share is encrypted at rest with LUKS.
* `description` - (Optional) File share description.
* `create_from` - (Optional) Source to create the file share from. **Changing this value recreates the resource.**
  * `snapshot_id` - (Required) Identifier of an `available` file share snapshot of the same project and region.
* `force_destroy` - (Optional) Whether a destroy or a replacement of the resource also deletes the snapshots of the file storage. When unset or `false`, the destroy fails while they exist. It is not sent to the API on create and update, and must be applied before the destroy to take effect.

## Attributes Reference

The following attributes are exported:

* `id` - File share ID.
* `checksum` - Computed hash representing the current target specification value.
* `created_at` - Creation date of the file share.
* `updated_at` - Last update date of the file share.
* `resource_status` - File share readiness in the system (`CREATING`, `DELETING`, `ERROR`, `OUT_OF_SYNC`, `READY`, `UPDATING`).
* `current_state` - Current state of the file storage share:
  * `location` - Current location:
    * `region` - Region.
    * `availability_zone` - Availability zone.
  * `name` - File share name.
  * `description` - File share description.
  * `size` - Size of the file share in GB.
  * `status` - File share status as reported by the infrastructure (`AVAILABLE`, `CREATING`, `EXTENDING`, `ERROR`, ...).
  * `protocol` - File share protocol.
  * `share_type` - File share type.
  * `share_network_id` - ID of the share network the file share is attached to.
  * `encryption` - Encryption configuration of the file share:
    * `enabled` - Whether the file share is encrypted at rest with LUKS.
  * `export_locations` - Export locations for the file share:
    * `path` - Export path.
    * `preferred` - Whether this is the preferred export location.
  * `capabilities` - Action-availability flags derived from the file share status:
    * `name` - Capability name.
    * `enabled` - Whether the capability is enabled.
    * `reason` - Reason why the capability is disabled, when applicable.
  * `attachments` - Instances that declare the file share in their `shares` list (empty when none does):
    * `id` - Instance ID.
    * `access_level` - Access level the instance declares for the file share (`READ_WRITE`, `READ_ONLY`).

## Import

A cloud storage file share can be imported using the `service_name` and `file_share_id`, separated by `/`:

```terraform
import {
  to = ovh_cloud_storage_file_share.share
  id = "<service_name>/<file_share_id>"
}
```

```bash
$ terraform import ovh_cloud_storage_file_share.share service_name/file_share_id
```
