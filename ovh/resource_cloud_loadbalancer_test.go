package ovh

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const testAccResourceCloudLoadbalancerNamePrefix = "tf-test-lb-v2-"

func TestAccCloudLoadbalancer_basic(t *testing.T) {
	serviceName := os.Getenv("OVH_CLOUD_PROJECT_SERVICE_TEST")
	region := os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_REGION_TEST")
	vipNetworkId := os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_VIP_NETWORK_ID_TEST")
	vipSubnetId := os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_VIP_SUBNET_ID_TEST")
	flavorName := "SMALL"

	lbName := acctest.RandomWithPrefix(testAccResourceCloudLoadbalancerNamePrefix)

	config := fmt.Sprintf(`
resource "ovh_cloud_loadbalancer" "test" {
  service_name = "%s"
  name         = "%s"
  region       = "%s"
  flavor_name  = "%s"

  network = {
    id        = "%s"
    subnet_id = "%s"
  }
}
`, serviceName, lbName, region, flavorName, vipNetworkId, vipSubnetId)

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheckCloudLoadbalancer(t)
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "service_name", serviceName),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "name", lbName),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "region", region),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "network.id", vipNetworkId),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "network.subnet_id", vipSubnetId),
					resource.TestCheckNoResourceAttr("ovh_cloud_loadbalancer.test", "network.ip"),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "flavor_name", flavorName),
					resource.TestCheckResourceAttrSet("ovh_cloud_loadbalancer.test", "id"),
					resource.TestCheckResourceAttrSet("ovh_cloud_loadbalancer.test", "checksum"),
					resource.TestCheckResourceAttrSet("ovh_cloud_loadbalancer.test", "created_at"),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "resource_status", "READY"),
					resource.TestCheckResourceAttrSet("ovh_cloud_loadbalancer.test", "current_state.name"),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "current_state.network.id", vipNetworkId),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "current_state.network.subnet_id", vipSubnetId),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "current_state.network.addresses.0.type", "FIXED"),
					resource.TestCheckResourceAttrSet("ovh_cloud_loadbalancer.test", "current_state.network.addresses.0.ip"),
					resource.TestCheckResourceAttrSet("ovh_cloud_loadbalancer.test", "current_state.operating_status"),
					resource.TestCheckResourceAttrSet("ovh_cloud_loadbalancer.test", "current_state.provisioning_status"),
				),
			},
			// Test import
			{
				ResourceName:      "ovh_cloud_loadbalancer.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testAccCloudLoadbalancerImportStateIdFunc("ovh_cloud_loadbalancer.test"),
			},
		},
	})
}

func TestAccCloudLoadbalancer_pinnedVipIp(t *testing.T) {
	serviceName := os.Getenv("OVH_CLOUD_PROJECT_SERVICE_TEST")
	region := os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_REGION_TEST")
	vipNetworkId := os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_VIP_NETWORK_ID_TEST")
	vipSubnetId := os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_VIP_SUBNET_ID_TEST")
	vipIp := os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_VIP_IP_TEST")
	flavorName := "SMALL"

	lbName := acctest.RandomWithPrefix(testAccResourceCloudLoadbalancerNamePrefix)

	configTemplate := `
resource "ovh_cloud_loadbalancer" "test" {
  service_name = "%s"
  name         = "%s"
  region       = "%s"
  flavor_name  = "%s"

  network = {
    id        = "%s"
    subnet_id = "%s"
    %s
  }
}
`
	config := fmt.Sprintf(configTemplate, serviceName, lbName, region, flavorName, vipNetworkId, vipSubnetId, fmt.Sprintf("ip = %q", vipIp))
	configWithoutIP := fmt.Sprintf(configTemplate, serviceName, lbName, region, flavorName, vipNetworkId, vipSubnetId, "")

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheckCloudLoadbalancer(t)
			if vipIp == "" {
				t.Skip("OVH_CLOUD_PROJECT_LOADBALANCER_VIP_IP_TEST not set")
			}
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "network.ip", vipIp),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "current_state.network.addresses.0.ip", vipIp),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "current_state.network.addresses.0.type", "FIXED"),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "resource_status", "READY"),
				),
			},
			// The API keeps the pinned address in its spec; the state must not drift back to it.
			{
				Config: configWithoutIP,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("ovh_cloud_loadbalancer.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("ovh_cloud_loadbalancer.test", "network.ip"),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "current_state.network.addresses.0.ip", vipIp),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "current_state.network.addresses.0.type", "FIXED"),
				),
			},
		},
	})
}

func TestAccCloudLoadbalancer_update(t *testing.T) {
	serviceName := os.Getenv("OVH_CLOUD_PROJECT_SERVICE_TEST")
	region := os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_REGION_TEST")
	vipNetworkId := os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_VIP_NETWORK_ID_TEST")
	vipSubnetId := os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_VIP_SUBNET_ID_TEST")
	flavorName := "SMALL"

	lbName := acctest.RandomWithPrefix(testAccResourceCloudLoadbalancerNamePrefix)
	updatedName := acctest.RandomWithPrefix(testAccResourceCloudLoadbalancerNamePrefix)

	configTemplate := `
resource "ovh_cloud_loadbalancer" "test" {
  service_name = "%s"
  name         = "%s"
  region       = "%s"
  flavor_name  = "%s"
  description  = "%s"

  network = {
    id        = "%s"
    subnet_id = "%s"
  }
}
`

	config := fmt.Sprintf(configTemplate, serviceName, lbName, region, flavorName, "initial description", vipNetworkId, vipSubnetId)
	updatedConfig := fmt.Sprintf(configTemplate, serviceName, updatedName, region, flavorName, "updated description", vipNetworkId, vipSubnetId)

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheckCloudLoadbalancer(t)
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "name", lbName),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "description", "initial description"),
				),
			},
			{
				Config: updatedConfig,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "name", updatedName),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "description", "updated description"),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "network.id", vipNetworkId),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "network.subnet_id", vipSubnetId),
					resource.TestCheckResourceAttrSet("ovh_cloud_loadbalancer.test", "id"),
					resource.TestCheckResourceAttrSet("ovh_cloud_loadbalancer.test", "checksum"),
				),
			},
		},
	})
}

func TestAccCloudLoadbalancer_subnetOnly(t *testing.T) {
	serviceName := os.Getenv("OVH_CLOUD_PROJECT_SERVICE_TEST")
	region := os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_REGION_TEST")
	vipNetworkId := os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_VIP_NETWORK_ID_TEST")
	vipSubnetId := os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_VIP_SUBNET_ID_TEST")
	flavorName := "SMALL"

	lbName := acctest.RandomWithPrefix(testAccResourceCloudLoadbalancerNamePrefix)
	updatedName := acctest.RandomWithPrefix(testAccResourceCloudLoadbalancerNamePrefix)

	configTemplate := `
resource "ovh_cloud_loadbalancer" "test" {
  service_name = "%s"
  name         = "%s"
  region       = "%s"
  flavor_name  = "%s"
  description  = "%s"

  network = {
    subnet_id = "%s"
  }
}
`

	config := fmt.Sprintf(configTemplate, serviceName, lbName, region, flavorName, "initial description", vipSubnetId)
	updatedConfig := fmt.Sprintf(configTemplate, serviceName, updatedName, region, flavorName, "updated description", vipSubnetId)

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheckCloudLoadbalancer(t)
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "network.subnet_id", vipSubnetId),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "resource_status", "READY"),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "current_state.network.id", vipNetworkId),
				),
			},
			{
				Config: updatedConfig,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("ovh_cloud_loadbalancer.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "name", updatedName),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "description", "updated description"),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "current_state.network.id", vipNetworkId),
				),
			},
		},
	})
}

func TestAccCloudLoadbalancer_networkIdRemoved(t *testing.T) {
	serviceName := os.Getenv("OVH_CLOUD_PROJECT_SERVICE_TEST")
	region := os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_REGION_TEST")
	vipNetworkId := os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_VIP_NETWORK_ID_TEST")
	vipSubnetId := os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_VIP_SUBNET_ID_TEST")
	flavorName := "SMALL"

	lbName := acctest.RandomWithPrefix(testAccResourceCloudLoadbalancerNamePrefix)

	configWithNetworkId := fmt.Sprintf(`
resource "ovh_cloud_loadbalancer" "test" {
  service_name = "%s"
  name         = "%s"
  region       = "%s"
  flavor_name  = "%s"

  network = {
    id        = "%s"
    subnet_id = "%s"
  }
}
`, serviceName, lbName, region, flavorName, vipNetworkId, vipSubnetId)

	configWithoutNetworkId := fmt.Sprintf(`
resource "ovh_cloud_loadbalancer" "test" {
  service_name = "%s"
  name         = "%s"
  region       = "%s"
  flavor_name  = "%s"

  network = {
    subnet_id = "%s"
  }
}
`, serviceName, lbName, region, flavorName, vipSubnetId)

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheckCloudLoadbalancer(t)
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: configWithNetworkId,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "network.id", vipNetworkId),
					resource.TestCheckResourceAttr("ovh_cloud_loadbalancer.test", "resource_status", "READY"),
				),
			},
			{
				Config: configWithoutNetworkId,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

// TestAccCloudLoadbalancer_floatingIpAttachDetach attaches, swaps then detaches
// an existing floating IP through network.ip without replacing the load balancer.
func TestAccCloudLoadbalancer_floatingIpAttachDetach(t *testing.T) {
	const rn = "ovh_cloud_loadbalancer.test"

	serviceName := os.Getenv("OVH_CLOUD_PROJECT_SERVICE_TEST")
	region := os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_REGION_TEST")
	flavorName := "SMALL"

	netName := acctest.RandomWithPrefix("tf-test-lb-net")
	subnetName := acctest.RandomWithPrefix("tf-test-lb-subnet")
	gwName := acctest.RandomWithPrefix("tf-test-lb-fip-gw")
	fipDescription := acctest.RandomWithPrefix("tf-test-lb-fip")
	lbName := acctest.RandomWithPrefix(testAccResourceCloudLoadbalancerNamePrefix)

	prerequisites := testAccCloudInstanceNetSubnetConfig(serviceName, region, netName, subnetName) + fmt.Sprintf(`
resource "ovh_cloud_gateway" "gw" {
  service_name = ovh_cloud_network_private_vrack.net.service_name
  name         = "%s"
  region       = "%s"
  subnet_ids   = [ovh_cloud_network_private_vrack_subnet.subnet.id]

  external_gateway = {
    enabled = true
    model   = "S"
  }
}

resource "ovh_cloud_floating_ip" "fip" {
  service_name = "%s"
  region       = "%s"
  description  = "%s"
}

resource "ovh_cloud_floating_ip" "fip_b" {
  service_name = "%s"
  region       = "%s"
  description  = "%s-b"
}
`, gwName, region, serviceName, region, fipDescription, serviceName, region, fipDescription)

	lbTemplate := `
resource "ovh_cloud_loadbalancer" "test" {
  service_name = "%s"
  name         = "%s"
  region       = "%s"
  flavor_name  = "%s"

  network = {
    subnet_id = ovh_cloud_network_private_vrack_subnet.subnet.id
    %s
  }

  # A floating IP can only be associated once the subnet is attached to a gateway
  # with an external gateway enabled.
  depends_on = [ovh_cloud_gateway.gw]
}
`

	configWithoutFIP := prerequisites + fmt.Sprintf(lbTemplate, serviceName, lbName, region, flavorName, "")
	configWithFIP := prerequisites + fmt.Sprintf(lbTemplate, serviceName, lbName, region, flavorName, "ip = ovh_cloud_floating_ip.fip.id")
	configWithFIPB := prerequisites + fmt.Sprintf(lbTemplate, serviceName, lbName, region, flavorName, "ip = ovh_cloud_floating_ip.fip_b.id")

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheckCredentials(t)
			checkEnvOrSkip(t, "OVH_CLOUD_PROJECT_SERVICE_TEST")
			checkEnvOrSkip(t, "OVH_CLOUD_PROJECT_LOADBALANCER_REGION_TEST")
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: configWithoutFIP,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(rn, "resource_status", "READY"),
					resource.TestCheckNoResourceAttr(rn, "network.ip"),
					resource.TestCheckResourceAttr(rn, "current_state.network.addresses.#", "1"),
					resource.TestCheckResourceAttr(rn, "current_state.network.addresses.0.type", "FIXED"),
				),
			},
			{
				Config: configWithFIP,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(rn, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(rn, "resource_status", "READY"),
					resource.TestCheckResourceAttrPair(rn, "network.ip", "ovh_cloud_floating_ip.fip", "id"),
					resource.TestCheckTypeSetElemNestedAttrs(rn, "current_state.network.addresses.*", map[string]string{"type": "FLOATING"}),
					resource.TestCheckTypeSetElemAttrPair(rn, "current_state.network.addresses.*.ip", "ovh_cloud_floating_ip.fip", "id"),
				),
			},
			{
				ResourceName:      rn,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testAccCloudLoadbalancerImportStateIdFunc(rn),
			},
			{
				Config: configWithFIPB,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(rn, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(rn, "resource_status", "READY"),
					resource.TestCheckResourceAttrPair(rn, "network.ip", "ovh_cloud_floating_ip.fip_b", "id"),
					resource.TestCheckResourceAttr(rn, "current_state.network.addresses.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(rn, "current_state.network.addresses.*", map[string]string{"type": "FLOATING"}),
					resource.TestCheckTypeSetElemAttrPair(rn, "current_state.network.addresses.*.ip", "ovh_cloud_floating_ip.fip_b", "id"),
				),
			},
			{
				Config: configWithoutFIP,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(rn, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(rn, "resource_status", "READY"),
					resource.TestCheckNoResourceAttr(rn, "network.ip"),
					resource.TestCheckResourceAttr(rn, "current_state.network.addresses.#", "1"),
					resource.TestCheckResourceAttr(rn, "current_state.network.addresses.0.type", "FIXED"),
				),
			},
		},
	})
}

func testAccPreCheckCloudLoadbalancer(t *testing.T) {
	testAccPreCheckCredentials(t)
	if os.Getenv("OVH_CLOUD_PROJECT_SERVICE_TEST") == "" {
		t.Skip("OVH_CLOUD_PROJECT_SERVICE_TEST not set")
	}
	if os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_REGION_TEST") == "" {
		t.Skip("OVH_CLOUD_PROJECT_LOADBALANCER_REGION_TEST not set")
	}
	if os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_VIP_NETWORK_ID_TEST") == "" {
		t.Skip("OVH_CLOUD_PROJECT_LOADBALANCER_VIP_NETWORK_ID_TEST not set")
	}
	if os.Getenv("OVH_CLOUD_PROJECT_LOADBALANCER_VIP_SUBNET_ID_TEST") == "" {
		t.Skip("OVH_CLOUD_PROJECT_LOADBALANCER_VIP_SUBNET_ID_TEST not set")
	}
}

func testAccCloudLoadbalancerImportStateIdFunc(resourceName string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return "", fmt.Errorf("not found: %s", resourceName)
		}
		return fmt.Sprintf("%s/%s", rs.Primary.Attributes["service_name"], rs.Primary.Attributes["id"]), nil
	}
}
