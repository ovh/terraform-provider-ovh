package ovh

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccDataSourceNetworkDefenseVacResourceAndProfile_basic(t *testing.T) {
	config := fmt.Sprintf(`
data "ovh_network_defense_vac_resource" "res" {
  resource_name = "%s"
}

data "ovh_network_defense_vac_profile" "profile" {
  profile_id = "%s"
}
`, os.Getenv("OVH_VAC_RESOURCE"), os.Getenv("OVH_VAC_PROFILE"))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheckNetworkDefenseVac(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.ovh_network_defense_vac_resource.res", "id", os.Getenv("OVH_VAC_RESOURCE")),
					resource.TestCheckResourceAttrSet("data.ovh_network_defense_vac_resource.res", "iam.urn"),
					resource.TestCheckResourceAttr("data.ovh_network_defense_vac_profile.profile", "id", os.Getenv("OVH_VAC_PROFILE")),
					resource.TestCheckResourceAttrSet("data.ovh_network_defense_vac_profile.profile", "name"),
				),
			},
		},
	})
}

func TestAccDataSourceNetworkDefenseVac_notFound(t *testing.T) {
	// Terraform wraps long error lines, so whitespace may be a newline.
	notFound := regexp.MustCompile(`status\s+code\s+404`)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheckNetworkDefenseVac(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
data "ovh_network_defense_vac_resource" "res" {
  resource_name = "00000000-0000-0000-0000-000000000000"
}
`,
				ExpectError: notFound,
			},
			{
				Config: fmt.Sprintf(`
data "ovh_network_defense_vac_policy" "policy" {
  resource_name = "%s"
  policy_id     = "00000000-0000-0000-0000-000000000000"
}
`, os.Getenv("OVH_VAC_RESOURCE")),
				ExpectError: notFound,
			},
			{
				Config: `
data "ovh_network_defense_vac_profile" "profile" {
  profile_id = "vac-profile-testacc-notfound"
}
`,
				ExpectError: notFound,
			},
		},
	})
}
