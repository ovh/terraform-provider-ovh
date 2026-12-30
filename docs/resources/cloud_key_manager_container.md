---
subcategory : "Key Manager"
---

# ovh_cloud_key_manager_container

Creates a container in the Barbican Key Manager service for a public cloud project. Containers hold references to secrets and are typically used to group related secrets such as TLS certificates.

~> By default, a destroy or a replacement of the container fails while a load balancer listener uses it as a TLS certificate. With `force_destroy = true`, it is removed from these listeners, even when they are not managed by this configuration, and they are kept. Apply the change before the destroy or the replacement: the value in the state is the one used. In both cases, it fails when the container is the last certificate of a listener.

## Example Usage

Create a certificate container referencing a certificate and a private key secret:

```terraform
resource "ovh_cloud_key_manager_secret" "certificate" {
  service_name = "Public cloud project ID"
  region       = "GRA"
  name         = "my-certificate"
  secret_type  = "CERTIFICATE"
}

resource "ovh_cloud_key_manager_secret" "private_key" {
  service_name = "Public cloud project ID"
  region       = "GRA"
  name         = "my-private-key"
  secret_type  = "PRIVATE"
}

resource "ovh_cloud_key_manager_container" "container" {
  service_name = "Public cloud project ID"
  region       = "GRA"
  name         = "my-certificate-container"
  type         = "CERTIFICATE"

  secret_refs = [
    {
      name      = "certificate"
      secret_id = ovh_cloud_key_manager_secret.certificate.id
    },
    {
      name      = "private_key"
      secret_id = ovh_cloud_key_manager_secret.private_key.id
    }
  ]
}
```

## Argument Reference

The following arguments are supported:

* `service_name` - (Optional) Service name of the resource representing the id of the cloud project. If omitted, the `OVH_CLOUD_PROJECT_SERVICE` environment variable is used. **Changing this value recreates the resource.**
* `region` - (Required, Forces new resource) Region where the container will be created.
* `availability_zone` - (Optional, Forces new resource) Availability zone where the container will be created.
* `name` - (Required, Forces new resource) Name of the container.
* `type` - (Required, Forces new resource) Type of the container. Possible values: `CERTIFICATE`, `GENERIC`, `RSA`.
* `secret_refs` - (Optional) List of secret references in the container. Each element supports:
  * `name` - (Required) Name of the secret reference (e.g., `certificate`, `private_key`, `public_key`).
  * `secret_id` - (Required) ID of the referenced secret.
* `force_destroy` - (Optional) Whether a destroy or a replacement of the resource also removes the container from the load balancer listeners that use it. When unset or `false`, the destroy fails while they exist. It is not sent to the API on create and update, and must be applied before the destroy to take effect.

## Attributes Reference

The following attributes are exported:

* `id` - ID of the container.
* `checksum` - Computed hash representing the current resource state.
* `created_at` - Creation date of the container.
* `updated_at` - Last update date of the container.
* `resource_status` - Container readiness status (`CREATING`, `DELETING`, `ERROR`, `OUT_OF_SYNC`, `READY`, `UPDATING`).
* `current_state` - Current state of the container as reported by OpenStack Barbican:
  * `name` - Name of the container.
  * `type` - Type of the container. Possible values: `CERTIFICATE`, `GENERIC`, `RSA`.
  * `container_ref` - OpenStack reference URL for the container.
  * `status` - Status of the container. Possible values: `ACTIVE`, `ERROR`.
  * `location` - Location of the container:
    * `region` - Region of the container.
    * `availability_zone` - Availability zone of the container.
  * `secret_refs` - List of secret references:
    * `name` - Name of the secret reference.
    * `secret_id` - ID of the referenced secret.

## Import

A Key Manager container can be imported using the `service_name` and `id`, separated by `/`:

```bash
$ terraform import ovh_cloud_key_manager_container.my_container service_name/container_id
```
