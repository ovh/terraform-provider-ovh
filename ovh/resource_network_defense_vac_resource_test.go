package ovh

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/helpers"
)

// A terminated VAC either leaves the v2 route (404) or stays listed in /services
// with a resource state other than "active".
func testAccCheckNetworkDefenseVacResourceDestroy(s *terraform.State) error {
	if err := testAccCheckNetworkDefenseVacPolicyDestroy(s); err != nil {
		return err
	}

	for _, rs := range s.RootModule().Resources {
		if rs.Type != "ovh_network_defense_vac_resource" {
			continue
		}

		err := testAccOVHClient.Get("/v2/networkDefense/vac/resource/"+url.PathEscape(rs.Primary.ID), nil)
		if helpers.IsNotFound(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("error checking VAC %s was destroyed: %w", rs.Primary.ID, err)
		}

		var serviceIds []int
		if err := testAccOVHClient.Get("/services?resourceName="+url.QueryEscape(rs.Primary.ID), &serviceIds); err != nil {
			return fmt.Errorf("error listing services of VAC %s: %w", rs.Primary.ID, err)
		}
		for _, id := range serviceIds {
			var service struct {
				Resource struct {
					State string `json:"state"`
				} `json:"resource"`
			}
			if err := testAccOVHClient.Get(fmt.Sprintf("/services/%d", id), &service); err != nil {
				if helpers.IsNotFound(err) {
					continue
				}
				return fmt.Errorf("error getting service %d of VAC %s: %w", id, rs.Primary.ID, err)
			}
			if service.Resource.State == "active" {
				return fmt.Errorf("VAC %s is still active (service %d)", rs.Primary.ID, id)
			}
		}
	}
	return nil
}

// The policy runs on the ordered VAC, so the test needs no existing VAC.
func testAccNetworkDefenseVacResourceConfig(name string) string {
	return fmt.Sprintf(`
data "ovh_me" "myaccount" {}

resource "ovh_network_defense_vac_resource" "vac" {
  name           = "%s"
  ovh_subsidiary = data.ovh_me.myaccount.ovh_subsidiary
  plan = [
    {
      plan_code    = "vac"
      duration     = "P1M"
      pricing_mode = "default"
    }
  ]
}

resource "ovh_network_defense_vac_policy" "policy" {
  resource_name = ovh_network_defense_vac_resource.vac.id
  target_spec = {
    name        = "testacc-vac-policy"
    profile_id  = "%s"
    sensitivity = "MEDIUM"
    targets = [
%s    ]
  }
}

data "ovh_network_defense_vac_resource" "vac" {
  resource_name = ovh_network_defense_vac_resource.vac.id
}

data "ovh_network_defense_vac_profile" "profile" {
  profile_id = ovh_network_defense_vac_policy.policy.target_spec.profile_id
}

data "ovh_network_defense_vac_policy" "policy" {
  resource_name = ovh_network_defense_vac_policy.policy.resource_name
  policy_id     = ovh_network_defense_vac_policy.policy.id
}
`, name, os.Getenv("OVH_VAC_PROFILE"), testAccVacTargetsHCL())
}

func TestAccResourceNetworkDefenseVacResource_basic(t *testing.T) {
	const res = "ovh_network_defense_vac_resource.vac"
	const policy = "ovh_network_defense_vac_policy.policy"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheckOrderNetworkDefenseVac(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckNetworkDefenseVacResourceDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccNetworkDefenseVacResourceConfig("testacc-vac"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr(res, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(res, "name", "testacc-vac"),
					resource.TestCheckResourceAttr(res, "resource_status", "READY"),
					resource.TestCheckResourceAttrSet(res, "order.order_id"),
					resource.TestCheckResourceAttrPair("data.ovh_network_defense_vac_resource.vac", "id", res, "id"),
					resource.TestCheckResourceAttrSet("data.ovh_network_defense_vac_resource.vac", "iam.urn"),
					resource.TestCheckResourceAttrSet("data.ovh_network_defense_vac_profile.profile", "name"),
					resource.TestCheckResourceAttr(policy, "resource_status", "READY"),
					resource.TestCheckResourceAttr(policy, "current_state.sensitivity", "MEDIUM"),
					testAccCheckVacPolicyTargets(policy),
					resource.TestCheckResourceAttrPair("data.ovh_network_defense_vac_policy.policy", "id", policy, "id"),
				),
			},
			{
				Config: testAccNetworkDefenseVacResourceConfig("testacc-vac-renamed"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(res, "name", "testacc-vac-renamed"),
					resource.TestCheckResourceAttr(res, "resource_status", "READY"),
				),
			},
			{
				ResourceName:            res,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"plan", "plan_option", "ovh_subsidiary", "order"},
			},
			{
				ResourceName:      policy,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs := s.RootModule().Resources[policy]
					return rs.Primary.Attributes["resource_name"] + "/" + rs.Primary.Attributes["id"], nil
				},
				ImportStateVerifyIdentifierAttribute: "id",
				ImportStateVerifyIgnore:              []string{"force"},
			},
		},
	})
}
