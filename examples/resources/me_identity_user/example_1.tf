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
