package ovh

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

func TestOkmsServiceKeyRejectPlainHSMImport(t *testing.T) {
	isolateOkmsTestCredentials(t)
	for _, tc := range []struct{ name, fields string }{
		{"symmetric", `kty = "oct", k = "Wc7IgEZzWicZf1LTJUtA0w"`},
		{"rsa_private", `kty = "RSA", d = "private"`},
		{"ec_private", `kty = "EC", d = "private"`},
		{"rsa_factor", `kty = "RSA", p = "private"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			endpoint := newOkmsServiceKeyTestAPI(t, "SOFTWARE")
			config := func(level string) string {
				return fmt.Sprintf(`
provider "ovh" {
  endpoint           = %q
  application_key    = "key"
  application_secret = "secret"
  consumer_key       = "consumer"
}
resource "ovh_okms_service_key_jwk" "test" {
  okms_id          = "kms"
  name             = "test"
  protection_level = %q
  keys             = [{ %s, key_ops = ["encrypt"] }]
}
`, endpoint, level, tc.fields)
			}
			const address = "ovh_okms_service_key_jwk.test"
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{Config: config("SOFTWARE"), Check: resource.TestCheckResourceAttr(address, "protection_level", "SOFTWARE")},
					{Config: config("HSM"), PlanOnly: true, ExpectError: regexp.MustCompile("HSM import requires a public JWK")},
					{
						Config: config("SOFTWARE"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionNoop)},
						},
					},
				},
			})
		})
	}
}
