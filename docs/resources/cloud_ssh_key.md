---
subcategory : "Cloud Project"
---

# ovh_cloud_ssh_key (Resource)

**This resource uses a Beta API.** Creates an SSH key in a Public Cloud project.

~> SSH keys are **immutable** — both `name` and `public_key` force resource replacement if changed.

~> Destroying the resource deletes every key of that name in every region of the project, whatever its public key and however it was created. Terraform waits until the key is gone before it reports the destroy done.

## Example Usage

```terraform
resource "ovh_cloud_ssh_key" "my_key" {
  service_name = "aaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
  name         = "my-deploy-key"
  public_key   = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample user@host"
}
```

## Argument Reference

The following arguments are supported:

* `service_name` - (Optional) The id of the public cloud project. If omitted, the `OVH_CLOUD_PROJECT_SERVICE` environment variable is used. **Changing this value recreates the resource.**
* `name` - (Required) SSH key name. Must be unique within the project. Used as the resource identifier. **Changing this value recreates the resource.**
* `public_key` - (Required) SSH public key content (e.g. the contents of `~/.ssh/id_ed25519.pub`). **Changing this value recreates the resource.**

## Attributes Reference

The following attributes are exported:

* `service_name` - The id of the public cloud project.
* `name` - SSH key name.
* `public_key` - SSH public key content.
* `created_at` - Creation date of the SSH key (RFC 3339 format).
* `updated_at` - Last update date of the SSH key (RFC 3339 format).

## Import

An SSH key can be imported using the `service_name` and the `name` of the key, separated by "/":

```hcl
import {
  to = ovh_cloud_ssh_key.key
  id = "<service_name>/<name>"
}
```

```bash
terraform import ovh_cloud_ssh_key.key <service_name>/<name>
```
