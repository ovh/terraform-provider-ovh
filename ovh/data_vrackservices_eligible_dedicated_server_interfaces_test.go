package ovh

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testAccVrackservicesEligibleDedicatedServerInterfacesDatasourceConfig_Basic = `
data "ovh_vrackservices_eligible_dedicated_server_interfaces" "eligible" {
  vrack_services_id = "%s"
}
`

// The vRack Services must be attached to a vRack. The dedicated server interfaces it lists depend
// on the account, so only the shape of the result is checked: the interfaces themselves are
// checked by TestAccResourceVrackServices_netboot.
func TestAccVrackservicesEligibleDedicatedServerInterfacesDataSource_basic(t *testing.T) {
	id := os.Getenv("OVH_TESTACC_VRACK_SERVICES_ID_TEST")
	config := fmt.Sprintf(testAccVrackservicesEligibleDedicatedServerInterfacesDatasourceConfig_Basic, id)

	const dataSourceName = "data.ovh_vrackservices_eligible_dedicated_server_interfaces.eligible"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheckVrackServicesData(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dataSourceName, "vrack_services_id", id),
					resource.TestCheckResourceAttrSet(dataSourceName, "eligible_interfaces.#"),
				),
			},
		},
	})
}
