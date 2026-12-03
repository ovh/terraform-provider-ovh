---
subcategory: "Block Storage"
---

# ovh_cloud_storage_block_volumes (Data Source)

List the block storage volumes of a region in a public cloud project.

## Example Usage

```hcl
data "ovh_cloud_storage_block_volumes" "volumes" {
  service_name = "xxxxxxxxx"
  region       = "GRA9"
}
```

## Argument Reference

* `service_name` - (Optional) The id of the public cloud project. If omitted, the `OVH_CLOUD_PROJECT_SERVICE` environment variable is used.
* `region` - (Required) The region where the volumes reside.

## Attributes Reference

* `volumes` - List of volumes:
  * `id` - Volume ID.
  * `name` - Volume name.
  * `region` - Region of the volume.
  * `availability_zone` - Availability zone of the volume. Not set when the volume has none.
  * `location` - **Deprecated**: use `region` and `availability_zone` instead. Location of the volume:
    * `region` - Region.
  * `size` - Size of the volume in GB.
  * `volume_type` - Volume type (`CLASSIC`, `HIGH_SPEED`, `HIGH_SPEED_GEN2`).
  * `bootable` - Whether the volume is bootable.
  * `status` - Volume status (`AVAILABLE`, `IN_USE`, `CREATING`, `DELETING`, `ATTACHING`, `DETACHING`, `EXTENDING`, `ERROR`, `ERROR_DELETING`, `ERROR_BACKING_UP`, `ERROR_RESTORING`, `ERROR_EXTENDING`).
  * `resource_status` - Volume readiness in the system (`CREATING`, `DELETING`, `ERROR`, `OUT_OF_SYNC`, `READY`, `UPDATING`).
  * `encryption` - Encryption configuration of the volume:
    * `enabled` - Whether the volume is encrypted at rest with LUKS.
    * `kms` - Customer-managed key (CMK) reference used to encrypt the volume:
      * `domain_id` - OKMS domain ID owning the service key.
      * `service_key_id` - OKMS service key ID used to encrypt the volume.
  * `attached_instances` - Instances the volume is attached to:
    * `id` - Instance ID.
