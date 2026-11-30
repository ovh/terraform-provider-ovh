package ovh

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccDataSourceCloudStorageObjectBuckets_basic(t *testing.T) {
	serviceName := os.Getenv("OVH_CLOUD_PROJECT_SERVICE_TEST")
	region := os.Getenv("OVH_CLOUD_PROJECT_STORAGE_REGION_TEST")

	bucketName := acctest.RandomWithPrefix(test_prefix)

	config := fmt.Sprintf(`
resource "ovh_cloud_storage_object_bucket" "bucket" {
  service_name = "%s"
  name         = "%s"
  region       = "%s"
}

data "ovh_cloud_storage_object_buckets" "buckets" {
  service_name = "%s"
  region       = "%s"

  depends_on = [ovh_cloud_storage_object_bucket.bucket]
}
`, serviceName, bucketName, region, serviceName, region)

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheckCloudStorageObjectBucket(t)
			testAccCheckCloudProjectExists(t)
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckCloudStorageObjectBucketDestroy,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.ovh_cloud_storage_object_buckets.buckets", "service_name", serviceName),
					resource.TestCheckResourceAttr("data.ovh_cloud_storage_object_buckets.buckets", "region", region),
					resource.TestCheckResourceAttrSet("data.ovh_cloud_storage_object_buckets.buckets", "buckets.0.id"),
					resource.TestCheckResourceAttrSet("data.ovh_cloud_storage_object_buckets.buckets", "buckets.0.name"),
					resource.TestCheckResourceAttrSet("data.ovh_cloud_storage_object_buckets.buckets", "buckets.0.checksum"),
					resource.TestCheckResourceAttrSet("data.ovh_cloud_storage_object_buckets.buckets", "buckets.0.resource_status"),
					resource.TestCheckResourceAttr("data.ovh_cloud_storage_object_buckets.buckets", "buckets.0.region", region),
					resource.TestCheckResourceAttr("data.ovh_cloud_storage_object_buckets.buckets", "buckets.0.location.region", region),
					resource.TestCheckResourceAttr("data.ovh_cloud_storage_object_buckets.buckets", "buckets.0.current_state.location.region", region),
				),
			},
		},
	})
}
