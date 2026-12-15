package ovh

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/ovh/go-ovh/ovh"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/helpers"
)

func init() {
	resource.AddTestSweepers("ovh_cloud_managed_kubernetes", &resource.Sweeper{
		Name:         "ovh_cloud_managed_kubernetes",
		Dependencies: []string{"ovh_cloud_managed_kubernetes_nodepool"},
		F:            testSweepCloudManagedKubernetes,
	})
}

func testSweepCloudManagedKubernetes(region string) error {
	serviceName := os.Getenv("OVH_CLOUD_PROJECT_SERVICE_TEST")
	if serviceName == "" {
		return nil
	}

	client, err := sharedClientForRegion(region)
	if err != nil {
		return err
	}

	ctx := context.Background()
	clusters, err := helpers.GetAllPagesV2[CloudManagedKubernetesAPIResponse](ctx, client, managedKubernetesEndpoint(serviceName, ""))
	if err != nil {
		return err
	}

	for _, cluster := range clusters {
		if cluster.TargetSpec == nil || !strings.HasPrefix(cluster.TargetSpec.Name.ValueString(), test_prefix) {
			continue
		}

		endpoint := managedKubernetesEndpoint(serviceName, cluster.Id)
		if cluster.ResourceStatus != "DELETING" {
			if err := client.Delete(endpoint, nil); err != nil {
				if apiErr, ok := err.(*ovh.APIError); ok && apiErr.Code == 404 {
					continue
				}

				return fmt.Errorf("delete %s: %w", endpoint, err)
			}
		}

		pending := append([]string{"DELETING", "READY"}, cloudResourceBusy...)
		if err := waitForCloudResourceStatus(ctx, client, endpoint, "managed Kubernetes cluster", cluster.Id, pending, []string{"DELETED"}); err != nil {
			return fmt.Errorf("wait for deletion of %s: %w", endpoint, err)
		}
	}

	return nil
}

func testAccCloudManagedKubernetesConfig(serviceName, region, name string, autoUpgrade bool) string {
	return fmt.Sprintf(`
resource "ovh_cloud_managed_kubernetes" "test" {
  service_name = "%s"
  region       = "%s"
  plan         = "FREE"
  name         = "%s"

  cni     = { type = "CANAL" }
  network = { type = "PUBLIC" }

  auto_upgrade = {
    patch = { enabled = %t }
  }
}
`, serviceName, region, name, autoUpgrade)
}

func testAccCloudManagedKubernetesImportStateIdFunc(resourceName string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return "", fmt.Errorf("resource not found: %s", resourceName)
		}
		return rs.Primary.Attributes["service_name"] + "/" + rs.Primary.Attributes["id"], nil
	}
}

func TestAccCloudManagedKubernetes_basic(t *testing.T) {
	serviceName := os.Getenv("OVH_CLOUD_PROJECT_SERVICE_TEST")
	region := os.Getenv("OVH_CLOUD_PROJECT_KUBE_REGION_TEST")
	name := acctest.RandomWithPrefix(test_prefix)
	importIdFunc := testAccCloudManagedKubernetesImportStateIdFunc("ovh_cloud_managed_kubernetes.test")
	var importId string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheckCloudManagedKubernetes(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccCloudManagedKubernetesConfig(serviceName, region, name, true),
				Check: resource.ComposeTestCheckFunc(
					// Saved for the import step, which runs after the cluster left the state.
					func(s *terraform.State) (err error) {
						importId, err = importIdFunc(s)
						return err
					},
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes.test", "name", name),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes.test", "region", region),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes.test", "plan", "FREE"),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes.test", "cni.type", "CANAL"),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes.test", "network.type", "PUBLIC"),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes.test", "resource_status", "READY"),
					resource.TestCheckResourceAttrSet("ovh_cloud_managed_kubernetes.test", "id"),
					resource.TestCheckResourceAttrSet("ovh_cloud_managed_kubernetes.test", "version"),
					resource.TestCheckResourceAttrSet("ovh_cloud_managed_kubernetes.test", "checksum"),
					resource.TestCheckResourceAttrSet("ovh_cloud_managed_kubernetes.test", "current_state.deployed_version"),
					resource.TestCheckResourceAttrSet("ovh_cloud_managed_kubernetes.test", "current_state.api_server.access.public_endpoint.url"),
				),
			},
			{
				// Forgets the cluster without destroying it, so the next step can import it into the state.
				Config: `
removed {
  from = ovh_cloud_managed_kubernetes.test
  lifecycle { destroy = false }
}
`,
			},
			{
				Config:             testAccCloudManagedKubernetesConfig(serviceName, region, name, true),
				ResourceName:       "ovh_cloud_managed_kubernetes.test",
				ImportState:        true,
				ImportStatePersist: true,
				ImportStateIdFunc:  func(*terraform.State) (string, error) { return importId, nil },
			},
			{
				// The imported state must plan no change against the original config.
				Config:   testAccCloudManagedKubernetesConfig(serviceName, region, name, true),
				PlanOnly: true,
			},
		},
	})
}

// testAccCloudManagedKubernetesConfigAuthorizedIps adds an API server allowlist (an HCL list) to the
// base config.
func testAccCloudManagedKubernetesConfigAuthorizedIps(serviceName, region, name, rules string) string {
	return fmt.Sprintf(`
resource "ovh_cloud_managed_kubernetes" "test" {
  service_name = "%s"
  region       = "%s"
  plan         = "FREE"
  name         = "%s"

  cni     = { type = "CANAL" }
  network = { type = "PUBLIC" }

  api_server = {
    access = { authorized_ips = { rules = %s } }
  }
}
`, serviceName, region, name, rules)
}

func TestAccCloudManagedKubernetes_update(t *testing.T) {
	serviceName := os.Getenv("OVH_CLOUD_PROJECT_SERVICE_TEST")
	region := os.Getenv("OVH_CLOUD_PROJECT_KUBE_REGION_TEST")
	name := acctest.RandomWithPrefix(test_prefix)
	nameUpdated := name + "-upd"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheckCloudManagedKubernetes(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccCloudManagedKubernetesConfig(serviceName, region, name, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes.test", "name", name),
					// No default allowlist: an unrestricted API server reads as an empty list.
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes.test", "api_server.access.authorized_ips.rules.#", "0"),
				),
			},
			{
				Config: testAccCloudManagedKubernetesConfigAuthorizedIps(serviceName, region, nameUpdated, `[{ cidr = "203.0.113.0/24" }]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes.test", "name", nameUpdated),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes.test", "api_server.access.authorized_ips.rules.0.cidr", "203.0.113.0/24"),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes.test", "resource_status", "READY"),
				),
			},
			{
				// An empty list removes every restriction.
				Config: testAccCloudManagedKubernetesConfigAuthorizedIps(serviceName, region, nameUpdated, `[]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes.test", "api_server.access.authorized_ips.rules.#", "0"),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes.test", "current_state.api_server.access.authorized_ips.rules.#", "0"),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes.test", "resource_status", "READY"),
				),
			},
		},
	})
}

func testAccCloudManagedKubernetesLoadBalancerSubnetConfig(serviceName, region, name, networkID, subnetID, loadBalancerSubnet string) string {
	loadBalancerSubnetAttr := ""
	if loadBalancerSubnet != "" {
		loadBalancerSubnetAttr = "load_balancer_subnet_id = " + loadBalancerSubnet
	}

	return fmt.Sprintf(`
resource "ovh_cloud_managed_kubernetes" "test" {
  service_name = %q
  region       = %q
  plan         = "FREE"
  name         = %q

  cni = { type = "CANAL" }
  network = {
    type = "VRACK"
    vrack = {
      private_network_id = %q
      subnet_id          = %q
      %s
    }
  }
}
`, serviceName, region, name, networkID, subnetID, loadBalancerSubnetAttr)
}

func TestAccCloudManagedKubernetes_loadBalancerSubnet(t *testing.T) {
	serviceName := os.Getenv("OVH_CLOUD_PROJECT_SERVICE_TEST")
	region := os.Getenv("OVH_CLOUD_PROJECT_KUBE_REGION_TEST")
	networkID := os.Getenv("OVH_CLOUD_PROJECT_NETWORK_PRIVATE_TEST")
	subnetID := os.Getenv("OVH_CLOUD_PROJECT_NETWORK_PRIVATE_SUBNET_TEST")
	loadBalancerSubnetID := os.Getenv("OVH_CLOUD_PROJECT_KUBE_LB_SUBNET_ID_TEST")
	loadBalancerSubnetID2 := os.Getenv("OVH_CLOUD_PROJECT_KUBE_LB_SUBNET_ID_2_TEST")
	name := acctest.RandomWithPrefix(test_prefix)
	const resourceName = "ovh_cloud_managed_kubernetes.test"
	const subnetAttr = "network.vrack.load_balancer_subnet_id"

	config := func(subnet string) string {
		return testAccCloudManagedKubernetesLoadBalancerSubnetConfig(serviceName, region, name, networkID, subnetID, subnet)
	}
	update := func(subnet, expected string) resource.TestStep {
		check := resource.TestCheckNoResourceAttr(resourceName, subnetAttr)
		if expected != "" {
			check = resource.TestCheckResourceAttr(resourceName, subnetAttr, expected)
		}

		return resource.TestStep{
			Config: config(subnet),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate)},
			},
			Check: check,
		}
	}

	var importID string
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheckCloudManagedKubernetes(t)
			checkEnvOrSkip(t, "OVH_CLOUD_PROJECT_NETWORK_PRIVATE_TEST")
			checkEnvOrSkip(t, "OVH_CLOUD_PROJECT_NETWORK_PRIVATE_SUBNET_TEST")
			checkEnvOrSkip(t, "OVH_CLOUD_PROJECT_KUBE_LB_SUBNET_ID_TEST")
			checkEnvOrSkip(t, "OVH_CLOUD_PROJECT_KUBE_LB_SUBNET_ID_2_TEST")
			if loadBalancerSubnetID == loadBalancerSubnetID2 {
				t.Fatal("load balancer subnet IDs must be different")
			}
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(""),
				Check: func(s *terraform.State) (err error) {
					importID, err = testAccCloudManagedKubernetesImportStateIdFunc(resourceName)(s)
					return err
				},
			},
			update(fmt.Sprintf("%q", loadBalancerSubnetID), loadBalancerSubnetID),
			update(fmt.Sprintf("%q", loadBalancerSubnetID2), loadBalancerSubnetID2),
			update("null", ""),
			update(fmt.Sprintf("%q", loadBalancerSubnetID), loadBalancerSubnetID),
			update("", ""),
			update(fmt.Sprintf("%q", loadBalancerSubnetID2), loadBalancerSubnetID2),
			{
				Config: `
removed {
  from = ovh_cloud_managed_kubernetes.test
  lifecycle { destroy = false }
}
`,
			},
			{
				Config:             config(fmt.Sprintf("%q", loadBalancerSubnetID2)),
				ResourceName:       resourceName,
				ImportState:        true,
				ImportStatePersist: true,
				ImportStateIdFunc:  func(*terraform.State) (string, error) { return importID, nil },
			},
			update("", ""),
		},
	})
}
