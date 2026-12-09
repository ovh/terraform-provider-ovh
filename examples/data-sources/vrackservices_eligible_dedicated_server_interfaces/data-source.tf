data "ovh_vrackservices_eligible_dedicated_server_interfaces" "eligible" {
  vrack_services_id = "vrs-xxx-xxx-xxx-xxx"
}

# UUID of the eligible interfaces, by dedicated server name
output "eligible_interface_uuids" {
  value = {
    for interface in flatten(data.ovh_vrackservices_eligible_dedicated_server_interfaces.eligible.eligible_interfaces[*].dedicated_server_interfaces) :
    interface.server_name => interface.uuid...
  }
}
