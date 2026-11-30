---
subcategory : "Public IPs"
---

# ovh_cloud_floating_ips (Data Source)

Use this data source to list the floating IPs of a public cloud project.

## Example Usage

```terraform
data "ovh_cloud_floating_ips" "ips" {
  service_name = "<public cloud project ID>"
}

output "floating_ip_addresses" {
  value = [for ip in data.ovh_cloud_floating_ips.ips.floating_ips : ip.id]
}
```

## Argument Reference

The following arguments are supported:

* `service_name` - (Optional) Service name of the resource representing the id of the cloud project. If omitted, the `OVH_CLOUD_PROJECT_SERVICE` environment variable is used.

## Attributes Reference

The following attributes are exported:

* `floating_ips` - List of floating IPs. Each element exports:
  * `id` - IP address of the floating IP.
  * `description` - Description of the floating IP.
  * `region` - Region of the floating IP.
  * `availability_zone` - Availability zone of the floating IP. Not set when the floating IP has none.
  * `location` - **Deprecated**: use `region` and `availability_zone` instead. Location of the floating IP:
    * `region` - Region.
    * `availability_zone` - Availability zone.
  * `checksum` - Computed hash representing the current target specification value.
  * `created_at` - Creation date of the floating IP.
  * `updated_at` - Last update date of the floating IP.
  * `resource_status` - Floating IP readiness in the system (`CREATING`, `DELETING`, `ERROR`, `OUT_OF_SYNC`, `READY`, `UPDATING`).
  * `current_state` - Current state of the floating IP:
    * `id` - OpenStack identifier of the floating IP.
    * `ip` - IP address of the floating IP.
    * `status` - OpenStack status of the floating IP (`ACTIVE`, `DOWN`, `ERROR`).
    * `description` - Description of the floating IP.
    * `network` - External network the floating IP belongs to:
      * `id` - Network ID.
    * `associated_resource` - Resource the floating IP is currently attached to. Null when the floating IP is not attached to any resource:
      * `id` - ID of the associated resource.
      * `type` - Type of the associated resource.
    * `location` - Location details:
      * `region` - Region.
      * `availability_zone` - Availability zone.
  * `current_tasks` - Ongoing asynchronous tasks related to the floating IP. Each element exports:
    * `id` - Identifier of the current task.
    * `link` - Link to the task details.
    * `status` - Current global status of the current task.
    * `type` - Type of the current task.
    * `errors` - Errors that occurred on the task:
      * `message` - Error description.
