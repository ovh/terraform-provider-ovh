package ovh

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// Serve one key at a time, with the API's default only when protectionLevel is absent.
func newOkmsServiceKeyTestAPI(t *testing.T, want ...string) string {
	t.Helper()
	const path = "/v2/okms/resource/kms/serviceKey"
	var mu sync.Mutex
	var key map[string]any
	var posted []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch strings.TrimSuffix(r.URL.Path, "/") {
		case "/1.0/auth/time":
			fmt.Fprint(w, time.Now().Unix())
			return
		case "/1.0/auth/details":
			fmt.Fprint(w, `{"account":"xx1111-ovh","method":"provider"}`)
			return
		case path, path + "/key":
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}

		var body map[string]any
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("invalid service key request: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		}
		switch r.Method {
		case http.MethodPost:
			key = body
			key["id"], key["state"] = "key", "ACTIVE"
			if level, ok := key["protectionLevel"]; ok {
				posted = append(posted, fmt.Sprint(level))
			} else {
				posted = append(posted, "omitted")
				key["protectionLevel"] = "SOFTWARE"
			}
			if keys, ok := key["keys"].([]any); ok {
				kty := keys[0].(map[string]any)["kty"]
				key["type"] = kty
				key["keys"] = []map[string]any{{"kid": "key", "kty": kty}}
			}
		case http.MethodGet:
			if key == nil {
				http.NotFound(w, r)
				return
			}
		case http.MethodPut:
			if _, ok := body["protectionLevel"]; ok {
				t.Error("PUT must not contain protectionLevel")
			}
			key["name"] = body["name"]
		case http.MethodDelete:
			key = nil
			w.WriteHeader(http.StatusNoContent)
			return
		default:
			t.Errorf("unexpected method %s", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		response := key
		if key["name"] == "legacy" {
			// Model a pre-upgrade state where the level is first reported after a rename.
			response = maps.Clone(key)
			delete(response, "protectionLevel")
		}
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(func() {
		server.Close()
		if !slices.Equal(posted, want) {
			t.Errorf("POST protectionLevel values = %v, want %v", posted, want)
		}
	})
	return server.URL + "/1.0"
}

func isolateOkmsTestCredentials(t *testing.T) {
	t.Helper()
	// Keep local profiles and OAuth credentials from overriding the test provider.
	for _, name := range []string{"OVH_PROFILE", "OVH_ACCESS_TOKEN", "OVH_CLIENT_ID", "OVH_CLIENT_SECRET"} {
		t.Setenv(name, "")
	}
}

func TestOkmsServiceKeyProtectionLevel(t *testing.T) {
	isolateOkmsTestCredentials(t)

	for _, tc := range []struct {
		resourceType string
		arguments    string
	}{
		{"ovh_okms_service_key", `
  type       = "oct"
  size       = 256
  operations = ["encrypt", "decrypt"]`},
		{"ovh_okms_service_key_jwk", `
  keys = [{
    kty     = "EC"
    crv     = "P-256"
    x       = "V7a79Iv0RdykDIzhJhu5OvkCFJ8rFkFm5r11qwR9QeY"
    y       = "RSUYb-RPSkF5al1D2fnxerahFpHCHtmJRAlUeS1Ehtw"
    key_ops = ["verify"]
  }]`},
	} {
		t.Run(tc.resourceType, func(t *testing.T) {
			endpoint := newOkmsServiceKeyTestAPI(t, "omitted", "HSM", "HSM", "SOFTWARE")
			address := tc.resourceType + ".test"
			config := func(name, level string) string {
				return fmt.Sprintf(`
provider "ovh" {
  endpoint           = %q
  application_key    = "key"
  application_secret = "secret"
  consumer_key       = "consumer"
}

resource %q "test" {
  okms_id = "kms"
  name    = %q
%s
  %s
}
`, endpoint, tc.resourceType, name, tc.arguments, level)
			}
			action := func(expected plancheck.ResourceActionType) resource.ConfigPlanChecks {
				return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, expected)}}
			}
			hsmConfig := config("test", `protection_level = "HSM"`)
			checks := []resource.TestCheckFunc{resource.TestCheckResourceAttr(address, "protection_level", "HSM")}
			// Pass the key ID from one format to the next so the shared OVH client reads them in order.
			keyRef := address
			for _, dataSource := range []string{"ovh_okms_service_key", "ovh_okms_service_key_jwk", "ovh_okms_service_key_pem"} {
				hsmConfig += fmt.Sprintf(`
data %q "test" {
  okms_id = "kms"
  id      = %s.id
}
`, dataSource, keyRef)
				keyRef = "data." + dataSource + ".test"
				checks = append(checks, resource.TestCheckResourceAttr(keyRef, "protection_level", "HSM"))
			}
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config:      config("test", `protection_level = "invalid"`),
						ExpectError: regexp.MustCompile(`(?s)protection_level.*must be one of`),
					},
					{
						Config: config("legacy", ""),
						Check:  resource.TestCheckNoResourceAttr(address, "protection_level"),
					},
					{
						Config:           config("test", ""),
						ConfigPlanChecks: action(plancheck.ResourceActionUpdate),
						Check:            resource.TestCheckResourceAttr(address, "protection_level", "SOFTWARE"),
					},
					{
						Config:           hsmConfig,
						ConfigPlanChecks: action(plancheck.ResourceActionReplace),
						Check:            resource.ComposeTestCheckFunc(checks...),
					},
					{
						Config:           config("test", ""),
						ConfigPlanChecks: action(plancheck.ResourceActionNoop),
						Check:            resource.TestCheckResourceAttr(address, "protection_level", "HSM"),
					},
					{
						Config:           config("renamed", ""),
						ConfigPlanChecks: action(plancheck.ResourceActionUpdate),
						Check:            resource.TestCheckResourceAttr(address, "protection_level", "HSM"),
					},
					{
						Config: config("renamed", `protection_level = terraform_data.level.output`) + `
resource "terraform_data" "level" {
  input = "HSM"
}
`,
						PlanOnly:    true,
						ExpectError: regexp.MustCompile("Explicit protection level required|Unknown protection level"),
					},
					{
						Config:      config("renamed", `context = "changed"`),
						PlanOnly:    true,
						ExpectError: regexp.MustCompile("Explicit protection level required"),
					},
					{
						Config: config("renamed", `context = "changed"
  protection_level = "HSM"`),
						ConfigPlanChecks: action(plancheck.ResourceActionReplace),
						Check:            resource.TestCheckResourceAttr(address, "protection_level", "HSM"),
					},
					{
						Config: config("renamed", `context = "changed"
  protection_level = "SOFTWARE"`),
						ConfigPlanChecks: action(plancheck.ResourceActionReplace),
						Check:            resource.TestCheckResourceAttr(address, "protection_level", "SOFTWARE"),
					},
				},
			})
		})
	}
}
