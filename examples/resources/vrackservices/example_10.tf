# Netboot of a dedicated server from an existing Vrack Services imported into Terraform

locals {
  vrack_services_id = "vrs-xxx-xxx-xxx-xxx" # already associated to the vRack of the dedicated server
}

import {
  to = ovh_vrackservices.my-vrackservices
  id = local.vrack_services_id
}

resource "ovh_vrackservices" "my-vrackservices" {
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
