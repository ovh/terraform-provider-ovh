---
subcategory : "Account Management (IAM)"
---

# ovh_me_identity_user

Creates an identity user.

## Example Usage

Use an ephemeral variable to keep the initial password out of the plan and state.
This example requires Terraform 1.11.1 or later ([hashicorp/terraform#36619](https://github.com/hashicorp/terraform/pull/36619)) or OpenTofu 1.11 or later.

```terraform
variable "initial_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "ovh_me_identity_user" "my_user" {
  description = "Some custom description"
  email       = "my_login@example.com"
  group       = "DEFAULT"
  login       = "my_login"
  password_wo = var.initial_password
}
```

## Argument Reference

Set exactly one of `password` and `password_wo`. OVHcloud accepts the password only when creating the user.
Changing either argument does not rotate the password.

When switching to `password_wo`, protect the migration plan, earlier plans and state backups. They can still contain the old password.
The provider skips HTTP request and response logging for user creation.
A literal or a non-ephemeral variable can still expose the password in saved plans, even if marked sensitive.

* `description` - User description.
* `email` - User's email.
* `group` - User's group.
* `login` - User's login suffix.
* `password` - Sensitive initial password stored in the plan and state.
* `password_wo` - Write-only initial password (Terraform 1.11+ or OpenTofu 1.11+). Supply the ephemeral value again when applying a saved plan.

## Attributes Reference

* `urn` - URN of the user, used when writing IAM policies
* `creation` - Creation date of this user.
* `last_update` - Last update of this user.
* `password_last_update` - When the user changed his password for the last time.
* `status` - Current user's status.

## Import

Import an identity user by login. With the example above, provide a value for `initial_password` even during import.
The provider does not send this value to OVHcloud during import.

```bash
$ terraform import ovh_me_identity_user.my_user login
```
