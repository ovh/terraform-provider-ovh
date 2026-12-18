package ovh

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/helpers"
)

func init() {
	resource.AddTestSweepers("ovh_network_defense_vac_policy", &resource.Sweeper{
		Name: "ovh_network_defense_vac_policy",
		F:    testSweepNetworkDefenseVacPolicy,
	})
}

// testSweepNetworkDefenseVacPolicy deletes the policies an aborted acceptance run
// left on OVH_VAC_RESOURCE. A leftover policy keeps the OVH_VAC_PREFIX CIDRs, so the next run gets a 409.
func testSweepNetworkDefenseVacPolicy(region string) error {
	client, err := sharedClientForRegion(region)
	if err != nil {
		return fmt.Errorf("error getting client: %s", err)
	}

	resourceName := os.Getenv("OVH_VAC_RESOURCE")
	if resourceName == "" {
		return nil
	}

	type vacPolicy struct {
		Id         string `json:"id"`
		TargetSpec *struct {
			Name string `json:"name"`
		} `json:"targetSpec"`
	}

	endpoint := "/v2/networkDefense/vac/resource/" + url.PathEscape(resourceName) + "/policy"
	policies, err := helpers.GetAllPagesV2[vacPolicy](context.Background(), client, endpoint)
	if err != nil {
		return fmt.Errorf("error listing VAC policies: %s", err)
	}

	for _, p := range policies {
		if p.TargetSpec == nil || !strings.HasPrefix(p.TargetSpec.Name, test_prefix) {
			continue
		}
		policyEndpoint := endpoint + "/" + url.PathEscape(p.Id)
		if err := client.Delete(policyEndpoint, nil); err != nil {
			return fmt.Errorf("error deleting VAC policy %s: %s", p.Id, err)
		}
		// The policy holds the OVH_VAC_PREFIX CIDRs until the async deletion ends.
		if err := helpers.WaitForAPIv2ResourceDeleted(context.Background(), client, policyEndpoint); err != nil {
			return fmt.Errorf("error waiting for VAC policy %s deletion: %s", p.Id, err)
		}
	}

	return nil
}

func testAccCheckNetworkDefenseVacPolicyDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "ovh_network_defense_vac_policy" {
			continue
		}

		endpoint := "/v2/networkDefense/vac/resource/" + url.PathEscape(rs.Primary.Attributes["resource_name"]) + "/policy/" + url.PathEscape(rs.Primary.ID)
		err := testAccOVHClient.Get(endpoint, nil)
		if err == nil {
			return fmt.Errorf("VAC policy %s still exists", rs.Primary.ID)
		}
		if !helpers.IsNotFound(err) {
			return fmt.Errorf("error checking VAC policy %s was destroyed: %w", rs.Primary.ID, err)
		}
	}
	return nil
}

// testAccVacPrefixes reads OVH_VAC_PREFIX as a comma-separated list. With 2+ CIDRs the tests
// cover the API returning targets in another order than the config. The list is sorted because
// an import sorts targets by CIDR, so ImportStateVerify then matches the config order.
func testAccVacPrefixes() []string {
	var prefixes []string
	for _, p := range strings.Split(os.Getenv("OVH_VAC_PREFIX"), ",") {
		if p = strings.TrimSpace(p); p != "" {
			prefixes = append(prefixes, p)
		}
	}
	slices.Sort(prefixes)
	return prefixes
}

func testAccVacTargetsHCL() string {
	var b strings.Builder
	for _, p := range testAccVacPrefixes() {
		fmt.Fprintf(&b, "      { prefix = { cidr = %q } },\n", p)
	}
	return b.String()
}

// target_spec keeps the config order. current_state keeps the API order, so it is checked as a set.
func testAccCheckVacPolicyTargets(res string) resource.TestCheckFunc {
	prefixes := testAccVacPrefixes()
	checks := []resource.TestCheckFunc{
		resource.TestCheckResourceAttr(res, "target_spec.targets.#", fmt.Sprint(len(prefixes))),
		resource.TestCheckResourceAttr(res, "current_state.targets.#", fmt.Sprint(len(prefixes))),
	}
	for i, p := range prefixes {
		checks = append(checks,
			resource.TestCheckResourceAttr(res, fmt.Sprintf("target_spec.targets.%d.prefix.cidr", i), p),
			resource.TestCheckTypeSetElemNestedAttrs(res, "current_state.targets.*", map[string]string{"prefix.cidr": p}),
		)
	}
	return resource.ComposeTestCheckFunc(checks...)
}

func testAccNetworkDefenseVacPolicyConfig(name, sensitivity string, enabled bool) string {
	return fmt.Sprintf(`
resource "ovh_network_defense_vac_policy" "policy" {
  resource_name = "%s"
  target_spec = {
    name        = "%s"
    enabled     = %t
    profile_id  = "%s"
    sensitivity = "%s"
    targets = [
%s    ]
  }
}

data "ovh_network_defense_vac_policy" "policy" {
  resource_name = ovh_network_defense_vac_policy.policy.resource_name
  policy_id     = ovh_network_defense_vac_policy.policy.id
}
`, os.Getenv("OVH_VAC_RESOURCE"), name, enabled, os.Getenv("OVH_VAC_PROFILE"), sensitivity, testAccVacTargetsHCL())
}

func TestAccResourceNetworkDefenseVacPolicy_basic(t *testing.T) {
	name := acctest.RandomWithPrefix(test_prefix)
	res := "ovh_network_defense_vac_policy.policy"
	data := "data.ovh_network_defense_vac_policy.policy"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheckNetworkDefenseVac(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckNetworkDefenseVacPolicyDestroy,
		Steps: []resource.TestStep{
			// The update step switches MEDIUM to HIGH, so fail before creating anything
			// if OVH_VAC_PROFILE does not offer every sensitivity.
			{
				Config: fmt.Sprintf(`
data "ovh_network_defense_vac_profile" "profile" {
  profile_id = "%s"
}
`, os.Getenv("OVH_VAC_PROFILE")),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckTypeSetElemAttr("data.ovh_network_defense_vac_profile.profile", "sensitivities.*", "LOW"),
					resource.TestCheckTypeSetElemAttr("data.ovh_network_defense_vac_profile.profile", "sensitivities.*", "MEDIUM"),
					resource.TestCheckTypeSetElemAttr("data.ovh_network_defense_vac_profile.profile", "sensitivities.*", "HIGH"),
				),
			},
			{
				Config: testAccNetworkDefenseVacPolicyConfig(name, "MEDIUM", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(res, "id"),
					resource.TestCheckResourceAttr(res, "resource_status", "READY"),
					resource.TestCheckResourceAttr(res, "current_state.name", name),
					resource.TestCheckResourceAttr(res, "current_state.sensitivity", "MEDIUM"),
					testAccCheckVacPolicyTargets(res),
					resource.TestCheckResourceAttrPair(data, "id", res, "id"),
					resource.TestCheckResourceAttr(data, "target_spec.name", name),
				),
			},
			{
				Config: testAccNetworkDefenseVacPolicyConfig(name, "HIGH", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(res, "resource_status", "READY"),
					resource.TestCheckResourceAttr(res, "current_state.sensitivity", "HIGH"),
				),
			},
			{
				Config: testAccNetworkDefenseVacPolicyConfig(name, "HIGH", false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(res, "resource_status", "READY"),
					resource.TestCheckResourceAttr(res, "target_spec.enabled", "false"),
					resource.TestCheckResourceAttr(res, "current_state.enabled", "false"),
				),
			},
			{
				ResourceName:      res,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs := s.RootModule().Resources[res]
					return rs.Primary.Attributes["resource_name"] + "/" + rs.Primary.Attributes["id"], nil
				},
				ImportStateVerifyIdentifierAttribute: "id",
				ImportStateVerifyIgnore:              []string{"force"},
			},
			// Dropping the line must turn the policy back on, as the docs promise.
			{
				Config: strings.Replace(testAccNetworkDefenseVacPolicyConfig(name, "HIGH", true), "    enabled     = true\n", "", 1),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(res, "target_spec.enabled", "true"),
					resource.TestCheckResourceAttr(res, "current_state.enabled", "true"),
				),
			},
		},
	})
}
