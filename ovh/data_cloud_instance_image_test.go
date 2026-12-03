package ovh

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccDataSourceCloudInstanceImage_basic(t *testing.T) {
	serviceName := os.Getenv("OVH_CLOUD_PROJECT_SERVICE_TEST")
	region := os.Getenv("OVH_CLOUD_PROJECT_REGION_TEST")
	imageID := resolveInstanceImageID(t, serviceName, region, testAccInstanceImageName)

	config := fmt.Sprintf(`
data "ovh_cloud_instance_image" "test" {
  service_name = "%s"
  id           = "%s"
}
`, serviceName, imageID)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheckCloudInstanceV2(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.ovh_cloud_instance_image.test", "id", imageID),
					resource.TestCheckResourceAttrSet("data.ovh_cloud_instance_image.test", "name"),
					resource.TestCheckResourceAttrSet("data.ovh_cloud_instance_image.test", "size"),
					resource.TestCheckResourceAttrSet("data.ovh_cloud_instance_image.test", "status"),
					resource.TestCheckResourceAttrSet("data.ovh_cloud_instance_image.test", "os_type"),
					resource.TestCheckResourceAttr("data.ovh_cloud_instance_image.test", "location.region", region),
					resource.TestCheckResourceAttr("data.ovh_cloud_instance_image.test", "region", region),
				),
			},
		},
	})
}
