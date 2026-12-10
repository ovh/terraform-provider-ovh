package ovh

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	ovhtypes "github.com/ovh/terraform-provider-ovh/v2/ovh/types"
)

const (
	subnetDisplayName = "tf.test.subnet"
	cidr              = "192.168.0.0/24"
	serviceRangeCidr  = "192.168.0.0/29"
	vlan              = "30"

	subnetDisplayNameUpdated = "tf.test.subnet.updated"
	cidrUpdated              = "10.120.0.0/24"
	serviceRangeCidrUpdated  = "10.120.0.0/29"

	// BGP range in cidr, past serviceRangeCidr; its first and last addresses are reserved
	bgpRangeCidr      = "192.168.0.16/28"
	bgpClientPeer     = "192.168.0.21"
	clientASN         = "64600"
	infrastructureASN = "65000"

	// Netboot IP in cidr, outside serviceRangeCidr
	netbootIP          = "192.168.0.100"
	netbootDisplayName = "tf.test.netboot"
)

// testAccVrackServicesBGPInfraPeers returns one infrastructure peer per edge device of the region:
// 4, or 2 on the LABEU lab platform.
func testAccVrackServicesBGPInfraPeers(region string) []string {
	peers := []string{"192.168.0.17", "192.168.0.18", "192.168.0.19", "192.168.0.20"}
	if strings.HasPrefix(region, "labeu-") {
		return peers[:2]
	}
	return peers
}

// testAccHCLStringList renders values as an HCL list of strings.
func testAccHCLStringList(values []string) string {
	return `["` + strings.Join(values, `", "`) + `"]`
}

const testAccStorageEfsConfig = `
	data "ovh_storage_efs" "tf-acc-efs" {
		service_name = "%s"
	}
`

// #1 - region
// #2 - plan_option and target_spec
const testAccVrackServicesConfig = `
	data "ovh_me" "myaccount" {}

	resource "ovh_vrackservices" "tf-acc-vrackservices" {
		ovh_subsidiary = data.ovh_me.myaccount.ovh_subsidiary
		plan = [
			{
				plan_code = "vrack-services"
				duration = "P1M"
				pricing_mode = "default"

				configuration = [
					{
						label = "region_name"
						value = "%s"
					}
				]
			}
		]
		
		%s
	}
`

const testAccVrackServicesBGPPlanOption = `
		plan_option = [
			{
				plan_code    = "bgp-beta-vrack-services"
				duration     = "P1M"
				pricing_mode = "default"
				quantity     = 1
			}
		]
`

// #1 - vrackServiceName
// #2 - vrackServicesServiceName
const testAccVrackVrackServicesBinding = `
	resource "ovh_vrack_vrackservices" "vrack-vrackservices-binding" {
		service_name   = "%s"
		vrack_services = ovh_vrackservices.tf-acc-vrackservices.id
	}
`

func testCheckAttrNull(resource, attr string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resource]
		if !ok {
			return fmt.Errorf("resource not found")
		}

		if _, ok := rs.Primary.Attributes[attr]; ok {
			return fmt.Errorf("expected %s to be null", attr)
		}
		return nil
	}
}

func TestAccResourceVrackServices_basic(t *testing.T) {
	region := os.Getenv("OVH_VRACK_SERVICES_REGION")
	subnetAZ := os.Getenv("OVH_VRACK_SERVICES_SUBNET_AZ")
	vrackServiceName := os.Getenv("OVH_VRACK_SERVICE_TEST")
	storageEfsServiceName := os.Getenv("OVH_STORAGE_EFS_SERVICE_TEST")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheckVrackServices(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Step 1 - input validation
				Config: fmt.Sprintf(testAccStorageEfsConfig, storageEfsServiceName),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.ovh_storage_efs.tf-acc-efs", "region", region),
				),
			},
			{
				// Step 2 - order
				Config: fmt.Sprintf(testAccVrackServicesConfig, region, `
						target_spec = {
							subnets = []
						}
					`),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.region", region),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.configuration_status.status", "DRAFT"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "resource_status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.#", "0"),
					testCheckAttrNull("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.id"),
					testCheckAttrNull("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.client_asn"),
				),
			},
			{
				// Step 3 - import resource to state
				ResourceName:            "ovh_vrackservices.tf-acc-vrackservices",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"plan", "ovh_subsidiary", "order"},

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.region", region),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.configuration_status.status", "DRAFT"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "resource_status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.#", "0"),
					resource.TestMatchResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "id", regexp.MustCompile(`^vrs-[a-z0-9-]+$`)),
				),
			},
			{
				// Step 4 - associate to a vRack
				Config: fmt.Sprintf(testAccVrackServicesConfig, region,
					`
						target_spec = {
							subnets = []
						}
					`) +
					fmt.Sprintf(testAccVrackVrackServicesBinding, vrackServiceName),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrack_vrackservices.vrack-vrackservices-binding", "service_name", vrackServiceName),
				),
			},
			{
				// Step 5 - update resource - add subnet with an empty service range
				Config: fmt.Sprintf(testAccVrackServicesConfig, region,
					fmt.Sprintf(`
						target_spec = {
							subnets = [
								{
									az           = "%s"
									cidr         = "%s"
									display_name = "%s"
									vlan         = %s
								},
							]
							services = {
								service_range = [
									{
										cidr              = "%s"
										subnet_cidr       = "%s"
										service_endpoints = []
									},
								]
							}
						}
					`, subnetAZ, cidr, subnetDisplayName, vlan, serviceRangeCidr, cidr),
				) +
					fmt.Sprintf(testAccVrackVrackServicesBinding, vrackServiceName),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.region", region),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.configuration_status.status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "resource_status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.vrack_id", vrackServiceName),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.#", "1"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.az", subnetAZ),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.cidr", cidr),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.display_name", subnetDisplayName),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.vlan", vlan),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.#", "1"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.0.cidr", serviceRangeCidr),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.0.subnet_cidr", cidr),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.0.service_endpoints.#", "0"),
				),
			},
			{
				// Step 6 - update resource - update subnet displayName, vlan, cidr and service range cidr
				Config: fmt.Sprintf(testAccVrackServicesConfig, region,
					fmt.Sprintf(`
						target_spec = {
							subnets = [
								{
									az           = "%s"
									cidr         = "%s"
									display_name = "%s"
								},
							]
							services = {
								service_range = [
									{
										cidr              = "%s"
										subnet_cidr       = "%s"
										service_endpoints = []
									},
								]
							}
						}
					`, subnetAZ, cidrUpdated, subnetDisplayNameUpdated, serviceRangeCidrUpdated, cidrUpdated),
				) +
					fmt.Sprintf(testAccVrackVrackServicesBinding, vrackServiceName),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.region", region),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.configuration_status.status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "resource_status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.#", "1"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.az", subnetAZ),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.cidr", cidrUpdated),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.display_name", subnetDisplayNameUpdated),
					testCheckAttrNull("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.vlan"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.#", "1"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.0.cidr", serviceRangeCidrUpdated),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.0.subnet_cidr", cidrUpdated),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.0.service_endpoints.#", "0"),
				),
			},
			{
				// Step 7 - update resource - add service endpoint
				Config: fmt.Sprintf(testAccStorageEfsConfig, storageEfsServiceName) +
					fmt.Sprintf(testAccVrackServicesConfig, region,
						fmt.Sprintf(`
						target_spec = {
							subnets = [
								{
									az           = "%s"
									cidr         = "%s"
									display_name = "%s"
								},
							]
							services = {
								service_range = [
									{
										cidr              = "%s"
										subnet_cidr       = "%s"
										service_endpoints = [
											{
												managed_service_urn = data.ovh_storage_efs.tf-acc-efs.iam.urn
											}
										]
									},
								]
							}
						}
					`, subnetAZ, cidrUpdated, subnetDisplayNameUpdated, serviceRangeCidrUpdated, cidrUpdated),
					) +
					fmt.Sprintf(testAccVrackVrackServicesBinding, vrackServiceName),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.region", region),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.configuration_status.status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "resource_status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.#", "1"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.az", subnetAZ),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.cidr", cidrUpdated),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.display_name", subnetDisplayNameUpdated),
					testCheckAttrNull("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.vlan"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.#", "1"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.0.cidr", serviceRangeCidrUpdated),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.0.subnet_cidr", cidrUpdated),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.0.service_endpoints.#", "1"),
					resource.TestCheckResourceAttrPair(
						"ovh_vrackservices.tf-acc-vrackservices",
						"target_spec.services.service_range.0.service_endpoints.0.managed_service_urn",
						"data.ovh_storage_efs.tf-acc-efs", "iam.urn",
					),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.services.service_range.0.service_endpoints.#", "1"),
				),
			},
			{
				// Step 8 - update resource - delete service endpoint
				Config: fmt.Sprintf(testAccVrackServicesConfig, region,
					fmt.Sprintf(`
						target_spec = {
							subnets = [
								{
									az           = "%s"
									cidr         = "%s"
									display_name = "%s"
								},
							]
							services = {
								service_range = [
									{
										cidr              = "%s"
										subnet_cidr       = "%s"
										service_endpoints = []
									},
								]
							}
						}
					`, subnetAZ, cidrUpdated, subnetDisplayNameUpdated, serviceRangeCidrUpdated, cidrUpdated),
				) +
					fmt.Sprintf(testAccVrackVrackServicesBinding, vrackServiceName),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.region", region),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.configuration_status.status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "resource_status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.#", "1"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.az", subnetAZ),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.cidr", cidrUpdated),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.display_name", subnetDisplayNameUpdated),
					testCheckAttrNull("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.vlan"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.#", "1"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.0.cidr", serviceRangeCidrUpdated),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.0.subnet_cidr", cidrUpdated),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.0.service_endpoints.#", "0"),
				),
			},
			{
				// Step 9 - update resource - delete subnet and service range
				Config: fmt.Sprintf(testAccVrackServicesConfig, region, `
						target_spec = {
							subnets = []
						}
					`) +
					fmt.Sprintf(testAccVrackVrackServicesBinding, vrackServiceName),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.region", region),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.configuration_status.status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "resource_status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.#", "0"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.subnets.#", "0"),
				),
			},
			{
				// Step 10 - update resource - add subnet with a service endpoint
				Config: fmt.Sprintf(testAccStorageEfsConfig, storageEfsServiceName) +
					fmt.Sprintf(testAccVrackServicesConfig, region,
						fmt.Sprintf(`
						target_spec = {
							subnets = [
								{
									az           = "%s"
									cidr         = "%s"
									display_name = "%s"
								},
							]
							services = {
								service_range = [
									{
										cidr              = "%s"
										subnet_cidr       = "%s"
										service_endpoints = [
											{
												managed_service_urn = data.ovh_storage_efs.tf-acc-efs.iam.urn
											}
										]
									},
								]
							}
						}
					`, subnetAZ, cidr, subnetDisplayName, serviceRangeCidr, cidr),
					) +
					fmt.Sprintf(testAccVrackVrackServicesBinding, vrackServiceName),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.region", region),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.configuration_status.status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "resource_status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.#", "1"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.az", subnetAZ),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.cidr", cidr),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.display_name", subnetDisplayName),
					testCheckAttrNull("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.vlan"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.#", "1"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.0.cidr", serviceRangeCidr),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.0.subnet_cidr", cidr),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.0.service_endpoints.#", "1"),
					resource.TestCheckResourceAttrPair(
						"ovh_vrackservices.tf-acc-vrackservices",
						"target_spec.services.service_range.0.service_endpoints.0.managed_service_urn",
						"data.ovh_storage_efs.tf-acc-efs", "iam.urn",
					),
				),
			},
			{
				// Step 11 - dissociate from vRack
				Config: fmt.Sprintf(testAccStorageEfsConfig, storageEfsServiceName) +
					fmt.Sprintf(testAccVrackServicesConfig, region,
						fmt.Sprintf(`
						target_spec = {
							subnets = [
								{
									az           = "%s"
									cidr         = "%s"
									display_name = "%s"
								},
							]
							services = {
								service_range = [
									{
										cidr              = "%s"
										subnet_cidr       = "%s"
										service_endpoints = [
											{
												managed_service_urn = data.ovh_storage_efs.tf-acc-efs.iam.urn
											}
										]
									},
								]
							}
						}
					`, subnetAZ, cidr, subnetDisplayName, serviceRangeCidr, cidr),
					),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.region", region),
					// VrackServices resource state not updated yet, need a refresh
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.configuration_status.status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "resource_status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.#", "1"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.az", subnetAZ),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.cidr", cidr),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.display_name", subnetDisplayName),
					testCheckAttrNull("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.vlan"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.#", "1"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.0.cidr", serviceRangeCidr),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.0.subnet_cidr", cidr),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.services.service_range.0.service_endpoints.#", "1"),
					resource.TestCheckResourceAttrPair(
						"ovh_vrackservices.tf-acc-vrackservices",
						"target_spec.services.service_range.0.service_endpoints.0.managed_service_urn",
						"data.ovh_storage_efs.tf-acc-efs", "iam.urn",
					),
				),
			},
			{
				// Step 12 - refresh to force state update on VrackService resource (current_state.configuration_status)
				PlanOnly:     true,
				RefreshState: true,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.configuration_status.status", "DRAFT"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.configuration_status.reason", "MISSING_VRACK_ASSOCIATION"),
					testCheckAttrNull("ovh_vrackservices.tf-acc-vrackservices", "current_state.vrack_id"),
				),
			},
			{
				// Step 13 - update resource - delete subnet
				Config: fmt.Sprintf(testAccVrackServicesConfig, region, `
						target_spec = {
							subnets = []
						}
					`) +
					fmt.Sprintf(testAccVrackVrackServicesBinding, vrackServiceName),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.region", region),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.configuration_status.status", "DRAFT"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "resource_status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.#", "0"),
				),
			},
		},
	})
}

// TestAccResourceVrackServices_bgpOption orders the BGP option on an existing vRack Services,
// configures it, then terminates it.
func TestAccResourceVrackServices_bgpOption(t *testing.T) {
	region := os.Getenv("OVH_VRACK_SERVICES_REGION")
	subnetAZ := os.Getenv("OVH_VRACK_SERVICES_SUBNET_AZ")
	infraPeers := testAccVrackServicesBGPInfraPeers(region)
	allowedPrefix := os.Getenv("OVH_VRACK_SERVICES_BGP_ALLOWED_PREFIX_TEST")
	skipAllowedPrefix := func() (bool, error) { return allowedPrefix == "", nil }

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheckVrackServicesBGP(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Step 1 - order without BGP option
				Config: fmt.Sprintf(testAccVrackServicesConfig, region,
					fmt.Sprintf(`
						target_spec = {
							subnets = [
								{
									az   = "%s"
									cidr = "%s"
								},
							]
						}
					`, subnetAZ, cidr),
				),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "resource_status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.#", "1"),
					testCheckAttrNull("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.id"),
					testCheckAttrNull("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.client_asn"),
				),
			},
			{
				// Step 2 - order BGP option on the existing vRack Services
				Config: fmt.Sprintf(testAccVrackServicesConfig, region,
					testAccVrackServicesBGPPlanOption+fmt.Sprintf(`
						target_spec = {
							subnets = [
								{
									az   = "%s"
									cidr = "%s"
								},
							]
						}
					`, subnetAZ, cidr),
				),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "resource_status", "READY"),
					resource.TestMatchResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.id", regexp.MustCompile(`^bgp-[a-z0-9-]+$`)),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.configuration_status.status", "DRAFT"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.client_asn", "64512"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.infrastructure_asn", "65534"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.bgp_range.#", "0"),
				),
			},
			{
				// Step 3 - configure BGP
				Config: fmt.Sprintf(testAccVrackServicesConfig, region,
					testAccVrackServicesBGPPlanOption+fmt.Sprintf(`
						target_spec = {
							subnets = [
								{
									az   = "%s"
									cidr = "%s"
								},
							]
							bgp = {
								client_asn         = %s
								infrastructure_asn = %s
								bgp_range = [
									{
										cidr                 = "%s"
										subnet_cidr          = "%s"
										client_peers         = ["%s"]
										infrastructure_peers = %s
									},
								]
							}
						}
					`, subnetAZ, cidr, clientASN, infrastructureASN, bgpRangeCidr, cidr, bgpClientPeer, testAccHCLStringList(infraPeers)),
				),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "resource_status", "READY"),
					resource.TestMatchResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.id", regexp.MustCompile(`^bgp-[a-z0-9-]+$`)),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.client_asn", clientASN),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.infrastructure_asn", infrastructureASN),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.client_asn", clientASN),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.infrastructure_asn", infrastructureASN),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.bgp_range.#", "1"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.bgp_range.0.cidr", bgpRangeCidr),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.bgp_range.0.subnet_cidr", cidr),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.bgp_range.0.client_peers.0", bgpClientPeer),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.bgp_range.0.infrastructure_peers.#", strconv.Itoa(len(infraPeers))),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.bgp_range.#", "1"),
				),
			},
			{
				// Step 4 - add an allowed prefix: a block of the account parked and eligible for BGP,
				// routed to the BGP by the API
				SkipFunc: skipAllowedPrefix,
				Config: fmt.Sprintf(testAccVrackServicesConfig, region,
					testAccVrackServicesBGPPlanOption+fmt.Sprintf(`
						target_spec = {
							subnets = [
								{
									az   = "%s"
									cidr = "%s"
								},
							]
							bgp = {
								client_asn         = %s
								infrastructure_asn = %s
								allowed_prefixes = {
									ipv4 = ["%s"]
									ipv6 = []
								}
								bgp_range = [
									{
										cidr                 = "%s"
										subnet_cidr          = "%s"
										client_peers         = ["%s"]
										infrastructure_peers = %s
									},
								]
							}
						}
					`, subnetAZ, cidr, clientASN, infrastructureASN, allowedPrefix, bgpRangeCidr, cidr, bgpClientPeer, testAccHCLStringList(infraPeers)),
				),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "resource_status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.allowed_prefixes.ipv4.#", "1"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.allowed_prefixes.ipv4.0", allowedPrefix),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.allowed_prefixes.ipv4.#", "1"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.allowed_prefixes.ipv4.0", allowedPrefix),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.configuration_status.status", "READY"),
				),
			},
			{
				// Step 5 - remove the allowed prefix, which unroutes the block; bgp_range stays in the config,
				// as omitting a non-empty one plans its removal
				SkipFunc: skipAllowedPrefix,
				Config: fmt.Sprintf(testAccVrackServicesConfig, region,
					testAccVrackServicesBGPPlanOption+fmt.Sprintf(`
						target_spec = {
							subnets = [
								{
									az   = "%s"
									cidr = "%s"
								},
							]
							bgp = {
								client_asn         = %s
								infrastructure_asn = %s
								allowed_prefixes = {
									ipv4 = []
									ipv6 = []
								}
								bgp_range = [
									{
										cidr                 = "%s"
										subnet_cidr          = "%s"
										client_peers         = ["%s"]
										infrastructure_peers = %s
									},
								]
							}
						}
					`, subnetAZ, cidr, clientASN, infrastructureASN, bgpRangeCidr, cidr, bgpClientPeer, testAccHCLStringList(infraPeers)),
				),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "resource_status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.allowed_prefixes.ipv4.#", "0"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.allowed_prefixes.ipv4.#", "0"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.configuration_status.reason", "MISSING_ALLOWED_PREFIX"),
				),
			},
			{
				// Step 6 - import resource to state
				ResourceName:            "ovh_vrackservices.tf-acc-vrackservices",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"plan", "plan_option", "ovh_subsidiary", "order"},
			},
			{
				// Step 7 - reset BGP ranges
				Config: fmt.Sprintf(testAccVrackServicesConfig, region,
					testAccVrackServicesBGPPlanOption+fmt.Sprintf(`
						target_spec = {
							subnets = [
								{
									az   = "%s"
									cidr = "%s"
								},
							]
							bgp = {
								bgp_range = []
							}
						}
					`, subnetAZ, cidr),
				),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "resource_status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.bgp_range.#", "0"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.bgp_range.#", "0"),
				),
			},
			{
				// Step 8 - terminate BGP option: the termination is only requested, Agora suspends then
				// deletes the BGP later, so it is still there once applied
				Config: fmt.Sprintf(testAccVrackServicesConfig, region,
					fmt.Sprintf(`
						target_spec = {
							subnets = [
								{
									az   = "%s"
									cidr = "%s"
								},
							]
						}
					`, subnetAZ, cidr),
				),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "resource_status", "READY"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "plan_option.#", "0"),
					resource.TestMatchResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.id", regexp.MustCompile(`^bgp-[a-z0-9-]+$`)),
				),
			},
		},
	})
}

// TestAccResourceVrackServices_bgpDoubleOrder orders a vRack Services along with its BGP option.
func TestAccResourceVrackServices_bgpDoubleOrder(t *testing.T) {
	region := os.Getenv("OVH_VRACK_SERVICES_REGION")
	subnetAZ := os.Getenv("OVH_VRACK_SERVICES_SUBNET_AZ")
	infraPeers := testAccVrackServicesBGPInfraPeers(region)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheckVrackServicesBGP(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Step 1 - order vRack Services and BGP option at once, with a BGP configuration
				Config: fmt.Sprintf(testAccVrackServicesConfig, region,
					testAccVrackServicesBGPPlanOption+fmt.Sprintf(`
						target_spec = {
							subnets = [
								{
									az   = "%s"
									cidr = "%s"
								},
							]
							bgp = {
								client_asn         = %s
								infrastructure_asn = %s
								bgp_range = [
									{
										cidr                 = "%s"
										subnet_cidr          = "%s"
										client_peers         = ["%s"]
										infrastructure_peers = %s
									},
								]
							}
						}
					`, subnetAZ, cidr, clientASN, infrastructureASN, bgpRangeCidr, cidr, bgpClientPeer, testAccHCLStringList(infraPeers)),
				),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "resource_status", "READY"),
					resource.TestMatchResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.id", regexp.MustCompile(`^bgp-[a-z0-9-]+$`)),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.#", "1"),
					testCheckAttrNull("ovh_vrackservices.tf-acc-vrackservices", "target_spec.subnets.0.vlan"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.client_asn", clientASN),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.infrastructure_asn", infrastructureASN),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.client_asn", clientASN),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.infrastructure_asn", infrastructureASN),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.bgp_range.#", "1"),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.bgp_range.0.cidr", bgpRangeCidr),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.bgp_range.0.subnet_cidr", cidr),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.bgp_range.0.client_peers.0", bgpClientPeer),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "target_spec.bgp.bgp_range.0.infrastructure_peers.#", strconv.Itoa(len(infraPeers))),
					resource.TestCheckResourceAttr("ovh_vrackservices.tf-acc-vrackservices", "current_state.bgp.bgp_range.#", "1"),
				),
			},
			{
				// Step 2 - import resource to state
				ResourceName:            "ovh_vrackservices.tf-acc-vrackservices",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"plan", "plan_option", "ovh_subsidiary", "order"},
			},
		},
	})
}

// #1 - subnet AZ
// #2 - dhcp of the service range
func testAccVrackServicesNetbootTargetSpec(subnetAZ, dhcp string) string {
	return fmt.Sprintf(`
		target_spec = {
			subnets = [
				{
					az   = "%s"
					cidr = "%s"
				},
			]
			services = {
				service_range = [
					{
						cidr              = "%s"
						subnet_cidr       = "%s"
						service_endpoints = []
						%s
					},
				]
			}
		}
	`, subnetAZ, cidr, serviceRangeCidr, cidr, dhcp)
}

const testAccVrackServicesEligibleDedicatedServerInterfaces = `
	data "ovh_vrackservices_eligible_dedicated_server_interfaces" "eligible" {
		vrack_services_id = ovh_vrack_vrackservices.vrack-vrackservices-binding.vrack_services
	}
`

// testCheckAttrListed checks that one of the resource attributes matching the pattern has the value.
func testCheckAttrListed(resource string, attrPattern *regexp.Regexp, value string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resource]
		if !ok {
			return fmt.Errorf("resource not found")
		}

		for name, attrValue := range rs.Primary.Attributes {
			if attrPattern.MatchString(name) && attrValue == value {
				return nil
			}
		}
		return fmt.Errorf("expected %q to be listed in %s", value, attrPattern)
	}
}

func TestAccResourceVrackServices_netboot(t *testing.T) {
	region := os.Getenv("OVH_VRACK_SERVICES_REGION")
	subnetAZ := os.Getenv("OVH_VRACK_SERVICES_SUBNET_AZ")
	vrackServiceName := os.Getenv("OVH_VRACK_SERVICE_TEST")
	interfaceUUID := os.Getenv("OVH_VRACK_SERVICES_NETBOOT_INTERFACE_UUID_TEST")

	const (
		resourceName   = "ovh_vrackservices.tf-acc-vrackservices"
		targetRange    = "target_spec.services.service_range.0."
		currentRange   = "current_state.services.service_range.0."
		associationsNb = "dhcp.dedicated_server_interface_associations.#"
	)

	binding := fmt.Sprintf(testAccVrackVrackServicesBinding, vrackServiceName)

	// dhcp and its attributes are Optional+Computed: once applied, what the API reports must leave
	// nothing to change, including when dhcp or one of its attributes is omitted.
	emptyPlan := resource.ConfigPlanChecks{
		PostApplyPreRefresh:  []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheckVrackServicesNetboot(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Step 1 - order with an untagged subnet and its service range
				Config: fmt.Sprintf(testAccVrackServicesConfig, region, testAccVrackServicesNetbootTargetSpec(subnetAZ, "")),

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "resource_status", "READY"),
					resource.TestCheckResourceAttr(resourceName, "target_spec.services.service_range.#", "1"),
					testCheckAttrNull(resourceName, targetRange+associationsNb),
					testCheckAttrNull(resourceName, currentRange+associationsNb),
					testCheckAttrNull(resourceName, currentRange+"dhcp_configuration_status.status"),
				),
			},
			{
				// Step 2 - associate to the vRack of the dedicated server: its interface becomes eligible
				Config: fmt.Sprintf(testAccVrackServicesConfig, region, testAccVrackServicesNetbootTargetSpec(subnetAZ, "")) +
					binding + testAccVrackServicesEligibleDedicatedServerInterfaces,

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_vrack_vrackservices.vrack-vrackservices-binding", "service_name", vrackServiceName),
					testCheckAttrListed(
						"data.ovh_vrackservices_eligible_dedicated_server_interfaces.eligible",
						regexp.MustCompile(`^eligible_interfaces\.\d+\.dedicated_server_interfaces\.\d+\.uuid$`),
						interfaceUUID,
					),
				),
			},
			{
				// Step 3 - netboot the dedicated server interface
				Config: fmt.Sprintf(testAccVrackServicesConfig, region,
					testAccVrackServicesNetbootTargetSpec(subnetAZ, fmt.Sprintf(`
						dhcp = {
							display_name = "%s"
							dedicated_server_interface_associations = [
								{
									uuid = "%s"
									ip   = "%s"
								},
							]
						}
					`, netbootDisplayName, interfaceUUID, netbootIP)),
				) + binding,

				ConfigPlanChecks: emptyPlan,

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "resource_status", "READY"),
					resource.TestCheckResourceAttr(resourceName, targetRange+"dhcp.display_name", netbootDisplayName),
					resource.TestCheckResourceAttr(resourceName, targetRange+associationsNb, "1"),
					resource.TestCheckResourceAttr(resourceName, targetRange+"dhcp.dedicated_server_interface_associations.0.uuid", interfaceUUID),
					resource.TestCheckResourceAttr(resourceName, targetRange+"dhcp.dedicated_server_interface_associations.0.ip", netbootIP),
				),
			},
			{
				// Step 4 - refresh: current state of the netboot
				Config: fmt.Sprintf(testAccVrackServicesConfig, region,
					testAccVrackServicesNetbootTargetSpec(subnetAZ, fmt.Sprintf(`
						dhcp = {
							display_name = "%s"
							dedicated_server_interface_associations = [
								{
									uuid = "%s"
									ip   = "%s"
								},
							]
						}
					`, netbootDisplayName, interfaceUUID, netbootIP)),
				) + binding,

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, currentRange+"dhcp_configuration_status.status", "READY"),
					resource.TestCheckResourceAttr(resourceName, currentRange+"dhcp.display_name", netbootDisplayName),
					resource.TestCheckResourceAttr(resourceName, currentRange+associationsNb, "1"),
					resource.TestCheckResourceAttr(resourceName, currentRange+"dhcp.dedicated_server_interface_associations.0.uuid", interfaceUUID),
					resource.TestCheckResourceAttr(resourceName, currentRange+"dhcp.dedicated_server_interface_associations.0.ip", netbootIP),
					resource.TestCheckResourceAttr(resourceName, currentRange+"dhcp.dedicated_server_interface_associations.0.netboot", "true"),
				),
			},
			{
				// Step 5 - import: without a prior state, dhcp is rebuilt from the API
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"plan", "ovh_subsidiary", "order"},
			},
			{
				// Step 6 - unbind the dedicated server interface, display_name omitted is kept
				Config: fmt.Sprintf(testAccVrackServicesConfig, region,
					testAccVrackServicesNetbootTargetSpec(subnetAZ, `
						dhcp = {
							dedicated_server_interface_associations = []
						}
					`),
				) + binding,

				ConfigPlanChecks: emptyPlan,

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "resource_status", "READY"),
					resource.TestCheckResourceAttr(resourceName, targetRange+associationsNb, "0"),
					resource.TestCheckResourceAttr(resourceName, targetRange+"dhcp.display_name", netbootDisplayName),
				),
			},
			{
				// Step 7 - dhcp omitted: the DHCP configuration is kept
				Config: fmt.Sprintf(testAccVrackServicesConfig, region, testAccVrackServicesNetbootTargetSpec(subnetAZ, "")) + binding,

				ConfigPlanChecks: emptyPlan,

				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "resource_status", "READY"),
					resource.TestCheckResourceAttr(resourceName, targetRange+associationsNb, "0"),
					resource.TestCheckResourceAttr(resourceName, targetRange+"dhcp.display_name", netbootDisplayName),
					resource.TestCheckResourceAttr(resourceName, currentRange+"dhcp_configuration_status.status", "DRAFT"),
					resource.TestCheckResourceAttr(resourceName, currentRange+associationsNb, "0"),
				),
			},
		},
	})
}

// testDhcpAssociations builds DHCP associations from uuid, ip pairs.
func testDhcpAssociations(pairs ...string) ovhtypes.TfListNestedValue[TargetSpecServicesServiceRangeDhcpDedicatedServerInterfaceAssociationsValue] {
	type association = TargetSpecServicesServiceRangeDhcpDedicatedServerInterfaceAssociationsValue

	elems := make([]attr.Value, 0, len(pairs)/2)
	for idx := 0; idx < len(pairs); idx += 2 {
		elems = append(elems, association{
			Uuid:  ovhtypes.NewTfStringValue(pairs[idx]),
			Ip:    ovhtypes.NewTfStringValue(pairs[idx+1]),
			state: attr.ValueStateKnown,
		})
	}

	return ovhtypes.TfListNestedValue[association]{
		ListValue: basetypes.NewListValueMust(association{}.Type(context.Background()), elems),
	}
}

func testDhcp(displayName ovhtypes.TfStringValue, pairs ...string) TargetSpecServicesServiceRangeDhcpValue {
	return TargetSpecServicesServiceRangeDhcpValue{
		DisplayName:                          displayName,
		DedicatedServerInterfaceAssociations: testDhcpAssociations(pairs...),
		state:                                attr.ValueStateKnown,
	}
}

func testServiceRange(cidr, subnetCidr string, dhcp TargetSpecServicesServiceRangeDhcpValue) TargetSpecServicesServiceRangeValue {
	type endpoint = TargetSpecServicesServiceRangeServiceEndpointsValue

	return TargetSpecServicesServiceRangeValue{
		Cidr:       ovhtypes.NewTfStringValue(cidr),
		SubnetCidr: ovhtypes.NewTfStringValue(subnetCidr),
		Dhcp:       dhcp,
		ServiceEndpoints: ovhtypes.TfListNestedValue[endpoint]{
			ListValue: basetypes.NewListValueMust(endpoint{}.Type(context.Background()), []attr.Value{}),
		},
		state: attr.ValueStateKnown,
	}
}

func testVrackServicesModel(serviceRanges ...TargetSpecServicesServiceRangeValue) *VrackServicesModel {
	return &VrackServicesModel{
		TargetSpec: VrackServicesTargetSpecValue{
			Services: TargetSpecServicesValue{
				ServiceRange: newVrackServicesServiceRangeList(serviceRanges),
				state:        attr.ValueStateKnown,
			},
			state: attr.ValueStateKnown,
		},
	}
}

// testDhcpSummary renders the DHCP of each service range as "<display name>|<uuid>=<ip>,…",
// "null" or "unknown".
func testDhcpSummary(serviceRanges ovhtypes.TfListNestedValue[TargetSpecServicesServiceRangeValue]) []string {
	res := []string{}
	for _, serviceRange := range vrackServicesServiceRanges(serviceRanges) {
		switch {
		case serviceRange.Dhcp.IsNull():
			res = append(res, "null")
		case serviceRange.Dhcp.IsUnknown():
			res = append(res, "unknown")
		default:
			associations := []string{}
			for _, elem := range serviceRange.Dhcp.DedicatedServerInterfaceAssociations.Elements() {
				association := elem.(TargetSpecServicesServiceRangeDhcpDedicatedServerInterfaceAssociationsValue)
				associations = append(associations, association.Uuid.ValueString()+"="+association.Ip.ValueString())
			}
			res = append(res, serviceRange.Dhcp.DisplayName.String()+"|"+strings.Join(associations, ","))
		}
	}
	return res
}

var (
	testDhcpNull            = NewTargetSpecServicesServiceRangeDhcpValueNull()
	testDhcpUnknown         = NewTargetSpecServicesServiceRangeDhcpValueUnknown()
	testNameUnknown         = ovhtypes.TfStringValue{StringValue: basetypes.NewStringUnknown()}
	testAssociationsUnknown = ovhtypes.NewListNestedObjectValueOfUnknown[TargetSpecServicesServiceRangeDhcpDedicatedServerInterfaceAssociationsValue](context.Background())
)

func TestVrackServicesDhcpTargetSpecToUpdate(t *testing.T) {
	remote := testVrackServicesModel(
		testServiceRange("10.0.0.0/29", "10.0.0.0/24", testDhcp(ovhtypes.NewTfStringValue("remote"), "uuid-a", "10.0.0.10", "uuid-b", "10.0.0.11")),
		testServiceRange("10.0.1.0/29", "10.0.1.0/24", testDhcpNull),
	)

	testCases := map[string]struct {
		planned  []TargetSpecServicesServiceRangeValue
		expected []string
	}{
		"dhcp omitted keeps the remote one": {
			planned:  []TargetSpecServicesServiceRangeValue{testServiceRange("10.0.0.0/29", "10.0.0.0/24", testDhcpUnknown)},
			expected: []string{`"remote"|uuid-a=10.0.0.10,uuid-b=10.0.0.11`},
		},
		"null dhcp keeps the remote one": {
			planned:  []TargetSpecServicesServiceRangeValue{testServiceRange("10.0.0.0/29", "10.0.0.0/24", testDhcpNull)},
			expected: []string{`"remote"|uuid-a=10.0.0.10,uuid-b=10.0.0.11`},
		},
		"dhcp omitted without remote one stays unset": {
			planned:  []TargetSpecServicesServiceRangeValue{testServiceRange("10.0.1.0/29", "10.0.1.0/24", testDhcpUnknown)},
			expected: []string{"null"},
		},
		"configured dhcp is sent as written": {
			planned:  []TargetSpecServicesServiceRangeValue{testServiceRange("10.0.0.0/29", "10.0.0.0/24", testDhcp(ovhtypes.NewTfStringValue("planned"), "uuid-c", "10.0.0.12"))},
			expected: []string{`"planned"|uuid-c=10.0.0.12`},
		},
		"empty associations are sent as written": {
			planned:  []TargetSpecServicesServiceRangeValue{testServiceRange("10.0.0.0/29", "10.0.0.0/24", testDhcp(ovhtypes.NewTfStringValue("planned")))},
			expected: []string{`"planned"|`},
		},
		"display_name omitted keeps the remote one": {
			planned:  []TargetSpecServicesServiceRangeValue{testServiceRange("10.0.0.0/29", "10.0.0.0/24", testDhcp(testNameUnknown, "uuid-c", "10.0.0.12"))},
			expected: []string{`"remote"|uuid-c=10.0.0.12`},
		},
		"display_name omitted without remote one stays unknown": {
			planned:  []TargetSpecServicesServiceRangeValue{testServiceRange("10.0.1.0/29", "10.0.1.0/24", testDhcp(testNameUnknown, "uuid-c", "10.0.1.12"))},
			expected: []string{`<unknown>|uuid-c=10.0.1.12`},
		},
		"associations omitted keep the remote ones": {
			planned: []TargetSpecServicesServiceRangeValue{testServiceRange("10.0.0.0/29", "10.0.0.0/24", TargetSpecServicesServiceRangeDhcpValue{
				DisplayName:                          ovhtypes.NewTfStringValue("planned"),
				DedicatedServerInterfaceAssociations: testAssociationsUnknown,
				state:                                attr.ValueStateKnown,
			})},
			expected: []string{`"planned"|uuid-a=10.0.0.10,uuid-b=10.0.0.11`},
		},
		"associations omitted without remote ones are empty": {
			planned: []TargetSpecServicesServiceRangeValue{testServiceRange("10.0.1.0/29", "10.0.1.0/24", TargetSpecServicesServiceRangeDhcpValue{
				DisplayName:                          ovhtypes.NewTfStringValue("planned"),
				DedicatedServerInterfaceAssociations: testAssociationsUnknown,
				state:                                attr.ValueStateKnown,
			})},
			expected: []string{`"planned"|`},
		},
		"a service range is matched by cidr and subnet_cidr": {
			planned: []TargetSpecServicesServiceRangeValue{
				testServiceRange("10.0.1.0/29", "10.0.1.0/24", testDhcpUnknown),
				testServiceRange("10.0.0.8/29", "10.0.0.0/24", testDhcpUnknown),
				testServiceRange("10.0.0.0/29", "10.0.0.0/24", testDhcpUnknown),
			},
			expected: []string{"null", "null", `"remote"|uuid-a=10.0.0.10,uuid-b=10.0.0.11`},
		},
	}

	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			planned := testVrackServicesModel(testCase.planned...)

			serviceRanges := dhcpTargetSpecToUpdate(planned.TargetSpec.Services, remote)
			if serviceRanges == nil {
				t.Fatal("expected service ranges")
			}
			if actual := testDhcpSummary(*serviceRanges); !reflect.DeepEqual(actual, testCase.expected) {
				t.Errorf("expected %v, got %v", testCase.expected, actual)
			}
		})
	}

	t.Run("services not set", func(t *testing.T) {
		if serviceRanges := dhcpTargetSpecToUpdate(TargetSpecServicesValue{}, remote); serviceRanges != nil {
			t.Errorf("expected no service ranges, got %v", serviceRanges)
		}

		updateData := (&VrackServicesModel{}).ToUpdate()
		setDhcpTargetSpecToUpdate(updateData, TargetSpecServicesValue{}, remote)
	})
}

// The service ranges are marshalled as is into the PUT body: a dhcp that is not set must be
// sent as null, and never as an object with null fields.
func TestVrackServicesDhcpTargetSpecToUpdate_payload(t *testing.T) {
	remote := &VrackServicesModel{}
	remotePayload := `{"targetSpec": {"subnets": [], "services": {"serviceRange": [
		{"cidr": "10.0.0.0/29", "subnetCidr": "10.0.0.0/24", "serviceEndpoints": [], "dhcp": {
			"displayName": null,
			"dedicatedServerInterfaceAssociations": [{"uuid": "uuid-a", "ip": "10.0.0.10"}]
		}},
		{"cidr": "10.0.1.0/29", "subnetCidr": "10.0.1.0/24", "serviceEndpoints": []}
	]}}}`
	if err := json.Unmarshal([]byte(remotePayload), remote); err != nil {
		t.Fatal(err)
	}

	planned := testVrackServicesModel(
		testServiceRange("10.0.0.0/29", "10.0.0.0/24", testDhcpUnknown),
		testServiceRange("10.0.1.0/29", "10.0.1.0/24", testDhcpUnknown),
		testServiceRange("10.0.2.0/29", "10.0.2.0/24", testDhcpNull),
		testServiceRange("10.0.3.0/29", "10.0.3.0/24", testDhcp(testNameUnknown)),
	)

	updateData := planned.ToUpdate()
	setDhcpTargetSpecToUpdate(updateData, planned.TargetSpec.Services, remote)

	payload, err := json.Marshal(updateData.TargetSpec.Services)
	if err != nil {
		t.Fatal(err)
	}

	expected := `{"serviceRange":[` +
		`{"cidr":"10.0.0.0/29","dhcp":{"dedicatedServerInterfaceAssociations":[{"ip":"10.0.0.10","uuid":"uuid-a"}],"displayName":null},"serviceEndpoints":[],"subnetCidr":"10.0.0.0/24"},` +
		`{"cidr":"10.0.1.0/29","dhcp":null,"serviceEndpoints":[],"subnetCidr":"10.0.1.0/24"},` +
		`{"cidr":"10.0.2.0/29","dhcp":null,"serviceEndpoints":[],"subnetCidr":"10.0.2.0/24"},` +
		`{"cidr":"10.0.3.0/29","dhcp":{"dedicatedServerInterfaceAssociations":[],"displayName":null},"serviceEndpoints":[],"subnetCidr":"10.0.3.0/24"}` +
		`]}`
	if string(payload) != expected {
		t.Errorf("expected %s\ngot %s", expected, payload)
	}

	// Without the helper, the planned service ranges still never carry an object with null fields
	payload, err = json.Marshal(planned.ToUpdate().TargetSpec.Services)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), `"dedicatedServerInterfaceAssociations":null`) {
		t.Errorf("unexpected dhcp object with null fields in %s", payload)
	}
}

func TestVrackServicesDhcpTargetSpecFromRemote(t *testing.T) {
	remote := testVrackServicesModel(
		testServiceRange("10.0.0.0/29", "10.0.0.0/24", testDhcp(ovhtypes.NewTfStringValue("remote"), "uuid-b", "10.0.0.11")),
		testServiceRange("10.0.1.0/29", "10.0.1.0/24", testDhcpNull),
	)
	state := testVrackServicesModel(
		testServiceRange("10.0.0.0/29", "10.0.0.0/24", testDhcp(ovhtypes.NewTfStringValue("state"), "uuid-a", "10.0.0.10", "uuid-b", "10.0.0.11")),
		testServiceRange("10.0.1.0/29", "10.0.1.0/24", testDhcp(ovhtypes.NewTfStringValue("state"), "uuid-c", "10.0.1.10")),
	)

	actual := testDhcpSummary(dhcpTargetSpecFromRemote(state.TargetSpec.Services.ServiceRange, remote))
	expected := []string{`"remote"|uuid-b=10.0.0.11`, "null"}
	if !reflect.DeepEqual(actual, expected) {
		t.Errorf("expected %v, got %v", expected, actual)
	}

	null := ovhtypes.TfListNestedValue[TargetSpecServicesServiceRangeValue]{}
	if !dhcpTargetSpecFromRemote(null, remote).IsNull() {
		t.Error("expected null service ranges to stay null")
	}
}

func TestVrackServicesReorderDhcpAssociations(t *testing.T) {
	name := ovhtypes.NewTfStringValue("name")
	reference := testVrackServicesModel(
		testServiceRange("10.0.0.0/29", "10.0.0.0/24", testDhcp(name, "uuid-c", "10.0.0.12", "uuid-a", "10.0.0.10", "uuid-b", "10.0.0.11")),
		testServiceRange("10.0.1.0/29", "10.0.1.0/24", testDhcpUnknown),
	).TargetSpec.Services.ServiceRange

	testCases := map[string]struct {
		serviceRanges []TargetSpecServicesServiceRangeValue
		expected      []string
	}{
		"reference order is followed": {
			serviceRanges: []TargetSpecServicesServiceRangeValue{
				testServiceRange("10.0.0.0/29", "10.0.0.0/24", testDhcp(name, "uuid-a", "10.0.0.10", "uuid-b", "10.0.0.11", "uuid-c", "10.0.0.12")),
			},
			expected: []string{`"name"|uuid-c=10.0.0.12,uuid-a=10.0.0.10,uuid-b=10.0.0.11`},
		},
		"missing association": {
			serviceRanges: []TargetSpecServicesServiceRangeValue{
				testServiceRange("10.0.0.0/29", "10.0.0.0/24", testDhcp(name, "uuid-b", "10.0.0.11", "uuid-c", "10.0.0.12")),
			},
			expected: []string{`"name"|uuid-c=10.0.0.12,uuid-b=10.0.0.11`},
		},
		"associations missing from the reference come last, in their order": {
			serviceRanges: []TargetSpecServicesServiceRangeValue{
				testServiceRange("10.0.0.0/29", "10.0.0.0/24", testDhcp(name, "uuid-z", "10.0.0.20", "uuid-b", "10.0.0.11", "uuid-y", "10.0.0.21", "uuid-c", "10.0.0.12")),
			},
			expected: []string{`"name"|uuid-c=10.0.0.12,uuid-b=10.0.0.11,uuid-z=10.0.0.20,uuid-y=10.0.0.21`},
		},
		"no reference order": {
			serviceRanges: []TargetSpecServicesServiceRangeValue{
				testServiceRange("10.0.1.0/29", "10.0.1.0/24", testDhcp(name, "uuid-b", "10.0.1.11", "uuid-a", "10.0.1.10")),
				testServiceRange("10.0.2.0/29", "10.0.2.0/24", testDhcp(name, "uuid-b", "10.0.2.11", "uuid-a", "10.0.2.10")),
				testServiceRange("10.0.0.0/29", "10.0.0.0/24", testDhcpNull),
			},
			expected: []string{`"name"|uuid-b=10.0.1.11,uuid-a=10.0.1.10`, `"name"|uuid-b=10.0.2.11,uuid-a=10.0.2.10`, "null"},
		},
	}

	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			serviceRanges := newVrackServicesServiceRangeList(testCase.serviceRanges)

			if actual := testDhcpSummary(reorderDhcpAssociations(serviceRanges, reference)); !reflect.DeepEqual(actual, testCase.expected) {
				t.Errorf("expected %v, got %v", testCase.expected, actual)
			}
		})
	}
}

// A refresh must store the remote current state, including the values already known in the
// prior state, and the remote DHCP target specification in the order of the prior state.
func TestRefreshVrackServicesState(t *testing.T) {
	const payload = `{
		"id": "vrs-test",
		"checksum": "%s",
		"resourceStatus": "READY",
		"currentState": {
			"region": "eu-west-lim",
			"vrackId": "pn-000000",
			"subnets": [{"az": "eu-west-lim-a", "cidr": "10.0.0.0/24"}],
			"services": {"serviceRange": [{
				"cidr": "10.0.0.0/29",
				"subnetCidr": "10.0.0.0/24",
				"remainingIps": 3,
				"usedIps": 0,
				"usedReservedIps": %d,
				"remainingReservedIps": %d,
				"serviceEndpoints": [],
				"dhcp": {"displayName": "netboot", "dedicatedServerInterfaceAssociations": [%s]},
				"dhcpConfigurationStatus": {"status": "%s", "reason": %s}
			}]}
		},
		"targetSpec": {
			"subnets": [{"az": "eu-west-lim-a", "cidr": "10.0.0.0/24"}],
			"services": {"serviceRange": [{
				"cidr": "10.0.0.0/29",
				"subnetCidr": "10.0.0.0/24",
				"serviceEndpoints": [],
				"dhcp": {"displayName": "netboot", "dedicatedServerInterfaceAssociations": [%s]}
			}]}
		}
	}`

	unmarshal := func(payload string) *VrackServicesModel {
		model := &VrackServicesModel{}
		if err := json.Unmarshal([]byte(payload), model); err != nil {
			t.Fatal(err)
		}
		return model
	}

	type currentAssociation = CurrentStateServicesServiceRangeDhcpDedicatedServerInterfaceAssociationsValue
	currentRange := func(model *VrackServicesModel) CurrentStateServicesServiceRangeValue {
		return model.CurrentState.Services.ServiceRange.Elements()[0].(CurrentStateServicesServiceRangeValue)
	}

	t.Run("same number of associations", func(t *testing.T) {
		// Prior state: uuid-b then uuid-a, uuid-a not netbooting yet
		state := unmarshal(fmt.Sprintf(payload, "checksum-1", 1, 3,
			`{"uuid": "uuid-b", "ip": "10.0.0.11", "netboot": true}, {"uuid": "uuid-a", "ip": "10.0.0.10", "netboot": false}`,
			"READY", "null",
			`{"uuid": "uuid-b", "ip": "10.0.0.11"}, {"uuid": "uuid-a", "ip": "10.0.0.10"}`))
		// Remote: other order, uuid-a netboots and moved to another IP
		remote := unmarshal(fmt.Sprintf(payload, "checksum-2", 2, 2,
			`{"uuid": "uuid-a", "ip": "10.0.0.12", "netboot": true}, {"uuid": "uuid-b", "ip": "10.0.0.11", "netboot": true}`,
			"READY", "null",
			`{"uuid": "uuid-a", "ip": "10.0.0.12"}, {"uuid": "uuid-b", "ip": "10.0.0.11"}`))

		refreshVrackServicesState(state, remote)

		if !state.CurrentState.Equal(remote.CurrentState) {
			t.Error("expected the remote current state")
		}
		current := currentRange(state)
		if actual := current.UsedReservedIps.ValueInt64(); actual != 2 {
			t.Errorf("expected used_reserved_ips 2, got %d", actual)
		}
		first := current.Dhcp.DedicatedServerInterfaceAssociations.Elements()[0].(currentAssociation)
		if first.Uuid.ValueString() != "uuid-a" || !first.Netboot.ValueBool() || first.Ip.ValueString() != "10.0.0.12" {
			t.Errorf("expected the remote association uuid-a, got %s %s netboot=%t", first.Uuid.ValueString(), first.Ip.ValueString(), first.Netboot.ValueBool())
		}

		expected := []string{`"netboot"|uuid-b=10.0.0.11,uuid-a=10.0.0.12`}
		if actual := testDhcpSummary(state.TargetSpec.Services.ServiceRange); !reflect.DeepEqual(actual, expected) {
			t.Errorf("expected target dhcp %v, got %v", expected, actual)
		}
		if actual := state.Checksum.ValueString(); actual != "checksum-2" {
			t.Errorf("expected checksum-2, got %s", actual)
		}
	})

	t.Run("association removed by the API", func(t *testing.T) {
		state := unmarshal(fmt.Sprintf(payload, "checksum-1", 1, 3,
			`{"uuid": "uuid-a", "ip": "10.0.0.10", "netboot": true}`,
			"READY", "null",
			`{"uuid": "uuid-a", "ip": "10.0.0.10"}`))
		remote := unmarshal(fmt.Sprintf(payload, "checksum-2", 1, 3,
			``, "DRAFT", `"MISSING_DEDICATED_SERVER_INTERFACE_ASSOCIATIONS"`, ``))

		refreshVrackServicesState(state, remote)

		status := currentRange(state).DhcpConfigurationStatus
		if status.Status.ValueString() != "DRAFT" || status.Reason.ValueString() != "MISSING_DEDICATED_SERVER_INTERFACE_ASSOCIATIONS" {
			t.Errorf("expected DRAFT / MISSING_DEDICATED_SERVER_INTERFACE_ASSOCIATIONS, got %s / %s", status.Status.ValueString(), status.Reason.ValueString())
		}

		expected := []string{`"netboot"|`}
		if actual := testDhcpSummary(state.TargetSpec.Services.ServiceRange); !reflect.DeepEqual(actual, expected) {
			t.Errorf("expected target dhcp %v, got %v", expected, actual)
		}
	})
}

// The writable DHCP value embeds a nil pointer to the DHCP value, whose MarshalJSON must not be
// promoted to it.
func TestVrackServicesDhcpWritableValue_marshal(t *testing.T) {
	serviceRange := testServiceRange("10.0.0.0/29", "10.0.0.0/24", testDhcp(testNameUnknown, "uuid-a", "10.0.0.10"))

	payload, err := json.Marshal(serviceRange.ToUpdate())
	if err != nil {
		t.Fatal(err)
	}

	expected := `{"cidr":"10.0.0.0/29","dhcp":{"dedicatedServerInterfaceAssociations":[{"ip":"10.0.0.10","uuid":"uuid-a"}]},"serviceEndpoints":[],"subnetCidr":"10.0.0.0/24"}`
	if string(payload) != expected {
		t.Errorf("expected %s\ngot %s", expected, payload)
	}
}

func TestVrackServicesServiceEndpointsCount(t *testing.T) {
	type endpoint = TargetSpecServicesServiceRangeServiceEndpointsValue

	withEndpoints := func(nb int) TargetSpecServicesServiceRangeValue {
		elems := make([]attr.Value, 0, nb)
		for idx := 0; idx < nb; idx++ {
			elems = append(elems, endpoint{state: attr.ValueStateKnown})
		}

		serviceRange := testServiceRange(serviceRangeCidr, cidr, TargetSpecServicesServiceRangeDhcpValue{})
		serviceRange.ServiceEndpoints = ovhtypes.TfListNestedValue[endpoint]{
			ListValue: basetypes.NewListValueMust(endpoint{}.Type(context.Background()), elems),
		}
		return serviceRange
	}

	nullEndpoints := withEndpoints(0)
	nullEndpoints.ServiceEndpoints = ovhtypes.TfListNestedValue[endpoint]{}

	tests := map[string]struct {
		targetSpec VrackServicesTargetSpecValue
		want       int
	}{
		"null target spec":         {targetSpec: VrackServicesTargetSpecValue{}, want: 0},
		"no service range":         {targetSpec: testVrackServicesModel().TargetSpec, want: 0},
		"service range without it": {targetSpec: testVrackServicesModel(withEndpoints(0)).TargetSpec, want: 0},
		"null service endpoints":   {targetSpec: testVrackServicesModel(nullEndpoints).TargetSpec, want: 0},
		"one service range":        {targetSpec: testVrackServicesModel(withEndpoints(2)).TargetSpec, want: 2},
		"several service ranges": {
			targetSpec: testVrackServicesModel(withEndpoints(1), withEndpoints(0), withEndpoints(2)).TargetSpec,
			want:       3,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			if got := vrackServicesServiceEndpointsCount(test.targetSpec); got != test.want {
				t.Errorf("got %d service endpoints, want %d", got, test.want)
			}
		})
	}
}

// testAccCheckVrackServicesManagedServiceReleased checks that no vRack Services holds the managed service of the
// given data source anymore. A terminated vRack Services stays listed for a while: it would keep its service endpoints.
func testAccCheckVrackServicesManagedServiceReleased(dataSourceName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[dataSourceName]
		if !ok {
			return fmt.Errorf("%s not found in the state", dataSourceName)
		}
		urn := rs.Primary.Attributes["iam.urn"]
		if urn == "" {
			return fmt.Errorf("%s has no iam.urn", dataSourceName)
		}

		var allVrackServices []VrackServicesModel
		if err := testAccOVHClient.Get("/v2/vrackServices/resource", &allVrackServices); err != nil {
			return fmt.Errorf("calling Get /v2/vrackServices/resource: %w", err)
		}

		for _, vrackServices := range allVrackServices {
			if vrackServices.TargetSpec.IsNull() || vrackServices.TargetSpec.Services.IsNull() {
				continue
			}
			for _, serviceRange := range vrackServicesServiceRanges(vrackServices.TargetSpec.Services.ServiceRange) {
				if serviceRange.ServiceEndpoints.IsNull() || serviceRange.ServiceEndpoints.IsUnknown() {
					continue
				}
				for _, elem := range serviceRange.ServiceEndpoints.Elements() {
					serviceEndpoint := elem.(TargetSpecServicesServiceRangeServiceEndpointsValue)
					if serviceEndpoint.ManagedServiceUrn.ValueString() == urn {
						return fmt.Errorf("managed service %s is still attached to vRack Services %s", urn, vrackServices.Id.ValueString())
					}
				}
			}
		}

		return nil
	}
}

func TestWithoutVrackServicesServiceEndpoints(t *testing.T) {
	type endpoint = TargetSpecServicesServiceRangeServiceEndpointsValue

	withEndpoints := func(cidr string, dhcp TargetSpecServicesServiceRangeDhcpValue, nb int) TargetSpecServicesServiceRangeValue {
		elems := make([]attr.Value, 0, nb)
		for idx := 0; idx < nb; idx++ {
			elems = append(elems, endpoint{state: attr.ValueStateKnown})
		}

		serviceRange := testServiceRange(cidr, "192.168.0.0/24", dhcp)
		serviceRange.ServiceEndpoints = ovhtypes.TfListNestedValue[endpoint]{
			ListValue: basetypes.NewListValueMust(endpoint{}.Type(context.Background()), elems),
		}
		return serviceRange
	}

	dhcp := testDhcp(ovhtypes.NewTfStringValue(netbootDisplayName), "uuid-1", netbootIP)
	input := testVrackServicesModel(
		withEndpoints("192.168.0.0/29", dhcp, 2),
		withEndpoints("192.168.0.8/29", TargetSpecServicesServiceRangeDhcpValue{}, 0),
	).TargetSpec

	got := input
	got.Services.ServiceRange = withoutVrackServicesServiceEndpoints(input.Services.ServiceRange)

	if count := vrackServicesServiceEndpointsCount(got); count != 0 {
		t.Errorf("got %d service endpoints left, want 0", count)
	}
	if count := vrackServicesServiceEndpointsCount(input); count != 2 {
		t.Errorf("input modified: got %d service endpoints, want 2", count)
	}

	// The rest of the service ranges is kept
	gotRanges := vrackServicesServiceRanges(got.Services.ServiceRange)
	wantRanges := vrackServicesServiceRanges(input.Services.ServiceRange)
	if len(gotRanges) != len(wantRanges) {
		t.Fatalf("got %d service ranges, want %d", len(gotRanges), len(wantRanges))
	}
	for idx := range gotRanges {
		if newVrackServicesServiceRangeKey(gotRanges[idx]) != newVrackServicesServiceRangeKey(wantRanges[idx]) {
			t.Errorf("service range %d: got %v, want %v", idx,
				newVrackServicesServiceRangeKey(gotRanges[idx]), newVrackServicesServiceRangeKey(wantRanges[idx]))
		}
		if gotRanges[idx].ServiceEndpoints.IsNull() {
			t.Errorf("service range %d: service endpoints must be an empty list, not null", idx)
		}
	}
	if got, want := testDhcpSummary(got.Services.ServiceRange), testDhcpSummary(input.Services.ServiceRange); !reflect.DeepEqual(got, want) {
		t.Errorf("DHCP changed: got %v, want %v", got, want)
	}
}

// TestAccResourceVrackServices_destroyWithServiceEndpoint orders a vRack Services, attaches a managed service to it,
// then lets the test framework destroy it while the service endpoint is still configured: the service endpoint is
// removed before the termination, which the destroy check verifies: no vRack Services holds the managed service anymore.
func TestAccResourceVrackServices_destroyWithServiceEndpoint(t *testing.T) {
	region := os.Getenv("OVH_VRACK_SERVICES_REGION")
	subnetAZ := os.Getenv("OVH_VRACK_SERVICES_SUBNET_AZ")
	vrackServiceName := os.Getenv("OVH_VRACK_SERVICE_TEST")
	storageEfsServiceName := os.Getenv("OVH_STORAGE_EFS_SERVICE_TEST")

	const resourceName = "ovh_vrackservices.tf-acc-vrackservices"

	// #1 - service endpoints of the service range
	config := func(serviceEndpoints string) string {
		return fmt.Sprintf(testAccStorageEfsConfig, storageEfsServiceName) +
			fmt.Sprintf(testAccVrackServicesConfig, region,
				fmt.Sprintf(`
						target_spec = {
							subnets = [
								{
									az           = "%s"
									cidr         = "%s"
									display_name = "%s"
								},
							]
							services = {
								service_range = [
									{
										cidr              = "%s"
										subnet_cidr       = "%s"
										service_endpoints = [%s]
									},
								]
							}
						}
					`, subnetAZ, cidr, subnetDisplayName, serviceRangeCidr, cidr, serviceEndpoints),
			) +
			fmt.Sprintf(testAccVrackVrackServicesBinding, vrackServiceName)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheckVrackServices(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckVrackServicesManagedServiceReleased("data.ovh_storage_efs.tf-acc-efs"),
		Steps: []resource.TestStep{
			{
				// Step 1 - order, attached to the vRack, without service endpoint
				Config: config(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "current_state.region", region),
					resource.TestCheckResourceAttr(resourceName, "resource_status", "READY"),
					resource.TestCheckResourceAttr(resourceName, "target_spec.services.service_range.0.service_endpoints.#", "0"),
				),
			},
			{
				// Step 2 - add a service endpoint, left in place for the destroy
				Config: config(`
											{
												managed_service_urn = data.ovh_storage_efs.tf-acc-efs.iam.urn
											}
										`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "resource_status", "READY"),
					resource.TestCheckResourceAttr(resourceName, "current_state.configuration_status.status", "READY"),
					resource.TestCheckResourceAttr(resourceName, "target_spec.services.service_range.0.service_endpoints.#", "1"),
					resource.TestCheckResourceAttrPair(
						resourceName, "target_spec.services.service_range.0.service_endpoints.0.managed_service_urn",
						"data.ovh_storage_efs.tf-acc-efs", "iam.urn",
					),
				),
			},
		},
	})
}

// TestAccResourceVrackServices_destroyWithFullConfiguration orders a vRack Services along with its BGP option,
// configures BGP, a service endpoint and the netboot of a dedicated server interface on the same subnet, then
// lets the test framework destroy it as is: the service endpoint is removed before the termination, in a target
// specification that still holds the BGP and the DHCP configurations.
func TestAccResourceVrackServices_destroyWithFullConfiguration(t *testing.T) {
	region := os.Getenv("OVH_VRACK_SERVICES_REGION")
	subnetAZ := os.Getenv("OVH_VRACK_SERVICES_SUBNET_AZ")
	vrackServiceName := os.Getenv("OVH_VRACK_SERVICE_TEST")
	storageEfsServiceName := os.Getenv("OVH_STORAGE_EFS_SERVICE_TEST")
	interfaceUUID := os.Getenv("OVH_VRACK_SERVICES_NETBOOT_INTERFACE_UUID_TEST")
	infraPeers := testAccVrackServicesBGPInfraPeers(region)

	const (
		resourceName = "ovh_vrackservices.tf-acc-vrackservices"
		targetRange  = "target_spec.services.service_range.0."
	)

	// #1 - content of the service range, after its CIDRs
	config := func(serviceRange string) string {
		return fmt.Sprintf(testAccStorageEfsConfig, storageEfsServiceName) +
			fmt.Sprintf(testAccVrackServicesConfig, region,
				testAccVrackServicesBGPPlanOption+fmt.Sprintf(`
						target_spec = {
							subnets = [
								{
									az   = "%s"
									cidr = "%s"
								},
							]
							bgp = {
								client_asn         = %s
								infrastructure_asn = %s
								bgp_range = [
									{
										cidr                 = "%s"
										subnet_cidr          = "%s"
										client_peers         = ["%s"]
										infrastructure_peers = %s
									},
								]
							}
							services = {
								service_range = [
									{
										cidr        = "%s"
										subnet_cidr = "%s"
										%s
									},
								]
							}
						}
					`, subnetAZ, cidr, clientASN, infrastructureASN, bgpRangeCidr, cidr, bgpClientPeer,
					testAccHCLStringList(infraPeers), serviceRangeCidr, cidr, serviceRange),
			) +
			fmt.Sprintf(testAccVrackVrackServicesBinding, vrackServiceName)
	}

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheckVrackServices(t)
			testAccPreCheckVrackServicesBGP(t)
			testAccPreCheckVrackServicesNetboot(t)
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckVrackServicesManagedServiceReleased("data.ovh_storage_efs.tf-acc-efs"),
		Steps: []resource.TestStep{
			{
				// Step 1 - order with the BGP option and its configuration, attached to the vRack
				Config: config(`service_endpoints = []`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "resource_status", "READY"),
					resource.TestMatchResourceAttr(resourceName, "current_state.bgp.id", regexp.MustCompile(`^bgp-[a-z0-9-]+$`)),
					resource.TestCheckResourceAttr(resourceName, "target_spec.bgp.bgp_range.#", "1"),
					resource.TestCheckResourceAttr(resourceName, targetRange+"service_endpoints.#", "0"),
				),
			},
			{
				// Step 2 - add a service endpoint and netboot the dedicated server interface, both left in place
				// for the destroy
				Config: config(fmt.Sprintf(`
										service_endpoints = [
											{
												managed_service_urn = data.ovh_storage_efs.tf-acc-efs.iam.urn
											}
										]
										dhcp = {
											display_name = "%s"
											dedicated_server_interface_associations = [
												{
													uuid = "%s"
													ip   = "%s"
												},
											]
										}
									`, netbootDisplayName, interfaceUUID, netbootIP)),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "resource_status", "READY"),
					resource.TestCheckResourceAttr(resourceName, "target_spec.bgp.bgp_range.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "target_spec.bgp.bgp_range.0.cidr", bgpRangeCidr),
					resource.TestCheckResourceAttr(resourceName, targetRange+"service_endpoints.#", "1"),
					resource.TestCheckResourceAttrPair(
						resourceName, targetRange+"service_endpoints.0.managed_service_urn",
						"data.ovh_storage_efs.tf-acc-efs", "iam.urn",
					),
					resource.TestCheckResourceAttr(resourceName, targetRange+"dhcp.display_name", netbootDisplayName),
					resource.TestCheckResourceAttr(resourceName, targetRange+"dhcp.dedicated_server_interface_associations.#", "1"),
					resource.TestCheckResourceAttr(resourceName, targetRange+"dhcp.dedicated_server_interface_associations.0.uuid", interfaceUUID),
				),
			},
		},
	})
}
