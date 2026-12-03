package ovh

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testAccDataSourceCloudStorageBlockVolumeConfig = `
resource "ovh_cloud_storage_block_volume" "volume" {
  service_name = "%s"
  name         = "%s"
  size         = 10
  region       = "%s"
  volume_type  = "CLASSIC"
  %s
}

data "ovh_cloud_storage_block_volume" "volume" {
  service_name = "%s"
  id           = ovh_cloud_storage_block_volume.volume.id
}
`

func TestAccDataSourceCloudStorageBlockVolume_basic(t *testing.T) {
	serviceName := os.Getenv("OVH_CLOUD_PROJECT_SERVICE_TEST")
	region := os.Getenv("OVH_CLOUD_PROJECT_REGION_TEST")
	volumeName := acctest.RandomWithPrefix(test_prefix)
	// Optional: only set for 3AZ regions, where the API reports an availability zone.
	az := os.Getenv("OVH_CLOUD_PROJECT_AZ_TEST")

	azConfig := ""
	if az != "" {
		azConfig = fmt.Sprintf("availability_zone = %q", az)
	}

	config := fmt.Sprintf(
		testAccDataSourceCloudStorageBlockVolumeConfig,
		serviceName, volumeName, region, azConfig,
		serviceName,
	)

	checks := []resource.TestCheckFunc{
		resource.TestCheckResourceAttr("data.ovh_cloud_storage_block_volume.volume", "service_name", serviceName),
		resource.TestCheckResourceAttrPair(
			"data.ovh_cloud_storage_block_volume.volume", "id",
			"ovh_cloud_storage_block_volume.volume", "id",
		),
		resource.TestCheckResourceAttr("data.ovh_cloud_storage_block_volume.volume", "name", volumeName),
		resource.TestCheckResourceAttr("data.ovh_cloud_storage_block_volume.volume", "size", "10"),
		resource.TestCheckResourceAttr("data.ovh_cloud_storage_block_volume.volume", "volume_type", "CLASSIC"),
		resource.TestCheckResourceAttr("data.ovh_cloud_storage_block_volume.volume", "region", region),
		resource.TestCheckResourceAttrSet("data.ovh_cloud_storage_block_volume.volume", "resource_status"),
	}
	if az != "" {
		checks = append(checks, resource.TestCheckResourceAttr("data.ovh_cloud_storage_block_volume.volume", "availability_zone", az))
	}

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheckCloud(t)
			testAccCheckCloudProjectExists(t)
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  resource.ComposeAggregateTestCheckFunc(checks...),
			},
		},
	})
}
