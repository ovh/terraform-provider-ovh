---
subcategory: "Object Storage"
---

# ovh_cloud_storage_object_bucket (Data Source)

Get an S3&trade; compatible object storage bucket in a public cloud project.

~> __NOTE__ S3 is a trademark filed by Amazon Technologies, Inc. OVHcloud's service is not sponsored by, endorsed by, or otherwise affiliated with Amazon Technologies, Inc.

## Example Usage

```terraform
data "ovh_cloud_storage_object_bucket" "bucket" {
  service_name = <Public cloud project id>
  id           = "GRA_my-data-bucket"
}
```

## Argument Reference

* `service_name` - (Optional) The id of the public cloud project. If omitted, the `OVH_CLOUD_PROJECT_SERVICE` environment variable is used.
* `id` - (Required) Bucket identifier, in the `<REGION>_<name>` form (e.g. `GRA_my-data-bucket`).

## Attributes Reference

* `id` - Bucket identifier.
* `name` - Bucket name.
* `region` - Region identifier of the bucket.
* `location` - Target geographic region of the bucket. **Deprecated**: use `region` instead. Contains:
  * `region` - Region identifier.
* `owner_user_id` - Container owner user ID.
* `encryption` - Server-side encryption configuration:
  * `algorithm` - Encryption algorithm (`AES256`, `PLAINTEXT`).
* `versioning` - Versioning configuration:
  * `status` - Versioning status (`DISABLED`, `ENABLED`, `SUSPENDED`).
* `object_lock` - Object lock (WORM) configuration:
  * `status` - Whether object lock is armed on the bucket (`ENABLED`, `DISABLED`).
  * `mode` - Default retention mode (`COMPLIANCE`, `GOVERNANCE`), `null` without a default retention rule.
  * `retention_days` - Number of days to retain objects.
  * `retention_years` - Number of years to retain objects.
* `tags` - Metadata tags for the bucket.
* `checksum` - Computed hash representing the current target specification value.
* `created_at` - Creation date of the bucket.
* `updated_at` - Last update date of the bucket.
* `resource_status` - Bucket readiness in the system (`CREATING`, `DELETING`, `ERROR`, `OUT_OF_SYNC`, `READY`, `SUSPENDED`, `UNKNOWN`, `UPDATING`).
* `current_state` - Current observed state of the bucket:
  * `name` - Bucket name.
  * `location` - Geographic region where the bucket is located:
    * `region` - Region identifier.
  * `encryption` - Current encryption configuration:
    * `algorithm` - Encryption algorithm.
  * `versioning` - Current versioning configuration:
    * `status` - Versioning status.
  * `object_lock` - Current object lock configuration:
    * `status` - Whether object lock is armed on the bucket (`ENABLED`, `DISABLED`).
    * `mode` - Default retention mode, `null` without a default retention rule.
    * `retention_days` - Number of days to retain objects.
    * `retention_years` - Number of years to retain objects.
  * `tags` - Current metadata tags.
  * `virtual_host` - Bucket virtual host, as a hostname without scheme (for example `my-data-bucket.s3.gra.io.cloud.ovh.net`).
  * `objects_count` - Bucket total objects count.
  * `objects_size` - Bucket total objects size in bytes.
