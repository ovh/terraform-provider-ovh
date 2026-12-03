package ovh

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/ovh/go-ovh/ovh"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/helpers"
)

func init() {
	resource.AddTestSweepers("ovh_cloud_managed_kubernetes_nodepool", &resource.Sweeper{
		Name: "ovh_cloud_managed_kubernetes_nodepool",
		F:    testSweepCloudManagedKubernetesNodepool,
	})
}

func testSweepCloudManagedKubernetesNodepool(region string) error {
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

		pools, err := helpers.GetAllPagesV2[CloudManagedKubernetesNodepoolAPIResponse](ctx, client, managedKubernetesNodepoolEndpoint(serviceName, cluster.Id, ""))
		if err != nil {
			return err
		}

		for _, pool := range pools {
			endpoint := managedKubernetesNodepoolEndpoint(serviceName, cluster.Id, pool.Id)
			if pool.ResourceStatus != "DELETING" {
				if err := client.Delete(endpoint, nil); err != nil {
					if apiErr, ok := err.(*ovh.APIError); ok && apiErr.Code == 404 {
						continue
					}

					return fmt.Errorf("delete %s: %w", endpoint, err)
				}
			}

			pending := append([]string{"DELETING", "READY"}, cloudResourceBusy...)
			if err := waitForCloudResourceStatus(ctx, client, endpoint, "managed Kubernetes nodepool", pool.Id, pending, []string{"DELETED"}); err != nil {
				return fmt.Errorf("wait for deletion of %s: %w", endpoint, err)
			}
		}
	}

	return nil
}

func testAccCloudManagedKubernetesNodepoolConfig(serviceName, region, name string, desiredNodes int, label string) string {
	return testAccCloudManagedKubernetesConfig(serviceName, region, name, true) + fmt.Sprintf(`
resource "ovh_cloud_managed_kubernetes_nodepool" "test" {
  service_name          = ovh_cloud_managed_kubernetes.test.service_name
  managed_kubernetes_id = ovh_cloud_managed_kubernetes.test.id
  name                  = "%s"
  desired_nodes         = %d

  node_config = { flavor = "b3-8" }

  template = {
    metadata = { labels = { team = "%s" } }
  }
}
`, name, desiredNodes, label)
}

func testAccCloudManagedKubernetesNodepoolImportStateIdFunc(resourceName string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return "", fmt.Errorf("resource not found: %s", resourceName)
		}
		a := rs.Primary.Attributes
		return a["service_name"] + "/" + a["managed_kubernetes_id"] + "/" + a["id"], nil
	}
}

func TestAccCloudManagedKubernetesNodepool_basic(t *testing.T) {
	serviceName := os.Getenv("OVH_CLOUD_PROJECT_SERVICE_TEST")
	region := os.Getenv("OVH_CLOUD_PROJECT_KUBE_REGION_TEST")
	name := acctest.RandomWithPrefix(test_prefix)
	importIdFunc := testAccCloudManagedKubernetesNodepoolImportStateIdFunc("ovh_cloud_managed_kubernetes_nodepool.test")
	var importId string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheckCloudManagedKubernetes(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccCloudManagedKubernetesNodepoolConfig(serviceName, region, name, 1, "a"),
				Check: resource.ComposeTestCheckFunc(
					// Saved for the import step, which runs after the nodepool left the state.
					func(s *terraform.State) (err error) {
						importId, err = importIdFunc(s)
						return err
					},
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes_nodepool.test", "name", name),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes_nodepool.test", "desired_nodes", "1"),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes_nodepool.test", "node_config.flavor", "b3-8"),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes_nodepool.test", "template.metadata.labels.team", "a"),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes_nodepool.test", "resource_status", "READY"),
					resource.TestCheckResourceAttrPair("ovh_cloud_managed_kubernetes_nodepool.test", "managed_kubernetes_id", "ovh_cloud_managed_kubernetes.test", "id"),
					resource.TestCheckResourceAttrSet("ovh_cloud_managed_kubernetes_nodepool.test", "id"),
					resource.TestCheckResourceAttrSet("ovh_cloud_managed_kubernetes_nodepool.test", "checksum"),
					resource.TestCheckResourceAttrSet("ovh_cloud_managed_kubernetes_nodepool.test", "billing_type"),
					resource.TestCheckResourceAttrSet("ovh_cloud_managed_kubernetes_nodepool.test", "current_state.status.current_nodes"),
				),
			},
			{
				// Forgets the nodepool without destroying it, so the next step can import it into the state.
				Config: testAccCloudManagedKubernetesConfig(serviceName, region, name, true) + `
removed {
  from = ovh_cloud_managed_kubernetes_nodepool.test
  lifecycle { destroy = false }
}
`,
			},
			{
				Config:             testAccCloudManagedKubernetesNodepoolConfig(serviceName, region, name, 1, "a"),
				ResourceName:       "ovh_cloud_managed_kubernetes_nodepool.test",
				ImportState:        true,
				ImportStatePersist: true,
				ImportStateIdFunc:  func(*terraform.State) (string, error) { return importId, nil },
			},
			{
				// Apply no-op after the import: records the nodepool dependencies in the
				// state so the post-test destroy deletes it before the cluster.
				Config: testAccCloudManagedKubernetesNodepoolConfig(serviceName, region, name, 1, "a"),
			},
		},
	})
}

func TestAccCloudManagedKubernetesNodepool_update(t *testing.T) {
	serviceName := os.Getenv("OVH_CLOUD_PROJECT_SERVICE_TEST")
	region := os.Getenv("OVH_CLOUD_PROJECT_KUBE_REGION_TEST")
	name := acctest.RandomWithPrefix(test_prefix)
	config := func(desiredNodes int, label, threshold string) string {
		return strings.Replace(testAccCloudManagedKubernetesNodepoolConfig(serviceName, region, name, desiredNodes, label),
			`  node_config = { flavor = "b3-8" }`,
			fmt.Sprintf(`  node_config = { flavor = "b3-8" }
  autoscaler = {
    enabled   = true
    min_nodes = %d
    max_nodes = %d
    scale_down = { utilization_threshold = %s }
  }`, desiredNodes, desiredNodes, threshold), 1)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheckCloudManagedKubernetes(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(1, "a", "0.6"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes_nodepool.test", "desired_nodes", "1"),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes_nodepool.test", "autoscaler.scale_down.utilization_threshold", "0.6"),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes_nodepool.test", "template.metadata.labels.team", "a"),
				),
			},
			{
				Config: config(2, "b", "0.61"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes_nodepool.test", "desired_nodes", "2"),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes_nodepool.test", "autoscaler.scale_down.utilization_threshold", "0.61"),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes_nodepool.test", "template.metadata.labels.team", "b"),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes_nodepool.test", "resource_status", "READY"),
				),
			},
			{
				Config: strings.Replace(testAccCloudManagedKubernetesNodepoolConfig(serviceName, region, name, 2, "b"),
					`  node_config = { flavor = "b3-8" }`,
					`  node_config = { flavor = "b3-8" }
  autoscaler = { enabled = false }`, 1),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes_nodepool.test", "autoscaler.enabled", "false"),
					resource.TestCheckResourceAttr("ovh_cloud_managed_kubernetes_nodepool.test", "resource_status", "READY"),
				),
			},
		},
	})
}
