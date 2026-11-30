# Netboot added to a Vrack Services created by Terraform and associated to a vRack

locals {
  region     = "eu-west-lim"
  vrack_name = "pn-000000"
}

data "ovh_me" "myaccount" {}

resource "ovh_vrackservices" "my-vrackservices" {
  ovh_subsidiary = data.ovh_me.myaccount.ovh_subsidiary
  plan = [
    {
      plan_code    = "vrack-services"
      duration     = "P1M"
      pricing_mode = "default"

      configuration = [
        {
          label = "region_name"
          value = local.region
        }
      ]
    }
  ]
  target_spec = {
    subnets = [
      {
        az   = "eu-west-lim-a"
        cidr = "10.0.0.0/24"
      },
    ]
    services = {
      service_range = [
        {
          cidr              = "10.0.0.0/29"
          subnet_cidr       = "10.0.0.0/24"
          service_endpoints = []
          # Second apply only: add dhcp once the Vrack Services is created and associated to the vRack
          dhcp = {
            display_name = "my-netboot"
            dedicated_server_interface_associations = [
              {
                uuid = "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
                ip   = "10.0.0.10"
              },
            ]
          }
        },
      ]
    }
  }
}

resource "ovh_vrack_vrackservices" "vrack-vrackservices-binding" {
  service_name   = local.vrack_name
  vrack_services = ovh_vrackservices.my-vrackservices.id
}
