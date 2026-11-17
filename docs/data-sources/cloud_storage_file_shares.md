---
subcategory: "File Storage"
---

# ovh_cloud_storage_file_shares (Data Source)

List the file storage shares (NFS) in a public cloud project.

## Example Usage

```hcl
data "ovh_cloud_storage_file_shares" "shares" {
  service_name = "<public cloud project ID>"
}
```

Filter the shares by region:

```hcl
data "ovh_cloud_storage_file_shares" "shares" {
  service_name = "<public cloud project ID>"
  region       = "GRA9"
}
```

## Argument Reference

* `service_name` - (Optional) The id of the public cloud project. If omitted, the `OVH_CLOUD_PROJECT_SERVICE` environment variable is used.
* `region` - (Optional) If set, only file shares located in this region are returned.

## Attributes Reference

* `file_shares` - List of file shares:
  * `id` - File share ID.
  * `name` - File share name.
  * `description` - File share description.
  * `size` - Size of the file share in GB.
  * `protocol` - File share protocol (`NFS`).
  * `share_type` - File share type (e.g. `STANDARD_1AZ`).
  * `region` - Region where the file share resides.
  * `availability_zone` - Availability zone of the file share. Not set when the file share has none.
  * `location` - **Deprecated**: use `region` and `availability_zone` instead. Location of the file share:
    * `region` - Region where the file share resides.
    * `availability_zone` - Availability zone where the file share resides.
  * `share_network_id` - ID of the share network the file share is attached to.
  * `network` - Private network and subnet the API created the file share's share network on; null when the file share uses a pre-existing share network:
    * `id` - ID of the private network.
    * `subnet_id` - ID of the subnet.
  * `encryption` - Encryption configuration of the file share:
    * `enabled` - Whether the file share is encrypted at rest with LUKS.
  * `checksum` - Computed hash representing the current target specification value.
  * `created_at` - Creation date of the file share.
  * `updated_at` - Last update date of the file share.
  * `resource_status` - File share readiness in the system (`CREATING`, `DELETING`, `ERROR`, `OUT_OF_SYNC`, `READY`, `UPDATING`).
  * `current_state` - Current state of the file storage share:
    * `name` - File share name.
    * `description` - File share description.
    * `size` - Size of the file share in GB.
    * `status` - File share status as reported by the infrastructure (`AVAILABLE`, `CREATING`, `EXTENDING`, `ERROR`, ...).
    * `protocol` - File share protocol.
    * `share_type` - File share type.
    * `share_network_id` - ID of the share network the file share is attached to.
    * `encryption` - Encryption configuration of the file share:
      * `enabled` - Whether the file share is encrypted at rest with LUKS.
    * `location` - Current location:
      * `region` - Region.
      * `availability_zone` - Availability zone.
    * `export_locations` - Export locations for the file share:
      * `path` - Export path.
      * `preferred` - Whether this is the preferred export location.
    * `capabilities` - Action-availability flags derived from the file share status:
      * `name` - Capability name.
      * `enabled` - Whether the capability is enabled.
      * `reason` - Reason why the capability is disabled.
    * `attachments` - Instances that declare the file share in their `shares` list (empty when none does):
      * `id` - Instance ID.
      * `access_level` - Access level the instance declares for the file share (`READ_WRITE`, `READ_ONLY`).
