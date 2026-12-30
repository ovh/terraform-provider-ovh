package ovh

import (
	"encoding/base64"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-version"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"github.com/ovh/go-ovh/ovh"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/ovhwrap"
	"go.uber.org/ratelimit"
)

func init() {
	resource.AddTestSweepers("ovh_me_identity_user", &resource.Sweeper{
		Name: "ovh_me_identity_user",
		F:    testSweepMeIdentityUser,
	})
}

func testSweepMeIdentityUser(region string) error {
	client, err := sharedClientForRegion(region)
	if err != nil {
		return fmt.Errorf("error getting client: %s", err)
	}

	names := []string{}
	if err := client.Get("/me/identity/user", &names); err != nil {
		return fmt.Errorf("Error calling /me/identity/user:\n\t %q", err)
	}

	if len(names) == 0 {
		log.Print("[DEBUG] No identity users to sweep")
		return nil
	}

	for _, keyName := range names {
		if !strings.HasPrefix(keyName, test_prefix) {
			continue
		}

		log.Printf("[DEBUG] Identity user found %v", keyName)
		err = resource.Retry(5*time.Minute, func() *resource.RetryError {
			log.Printf("[INFO] Deleting identity user %v", keyName)
			if err := client.Delete(fmt.Sprintf("/me/identity/user/%s", keyName), nil); err != nil {
				return resource.RetryableError(err)
			}

			// Successful delete
			return nil
		})

		if err != nil {
			return err
		}
	}
	return nil
}

func TestMeIdentityUserPasswordArguments(t *testing.T) {
	for _, tt := range []struct {
		name      string
		arguments []string
		wantError bool
	}{
		{"password", []string{"password"}, false},
		{"write-only", []string{"password_wo"}, false},
		{"both", []string{"password", "password_wo"}, true},
		{"neither", nil, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			raw := map[string]interface{}{"login": "user", "email": "user@example.com"}
			for _, argument := range tt.arguments {
				raw[argument] = "test-password"
			}
			diags := resourceMeIdentityUser().Validate(terraform.NewResourceConfigRaw(raw))
			if diags.HasError() != tt.wantError {
				t.Fatalf("expected validation error = %t, got %v", tt.wantError, diags)
			}
		})
	}
}

func TestMeIdentityUserPasswordMigration(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/me/identity/user/user" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		fmt.Fprint(w, `{"login":"user","email":"user@example.com","group":"DEFAULT"}`)
	}))
	defer server.Close()

	client := &ovh.Client{Client: server.Client()}
	if err := client.SetEndpoint(server.URL); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{OVHClient: ovhwrap.NewClient(client, ratelimit.NewUnlimited())}
	prior := &terraform.InstanceState{ID: "user", Attributes: map[string]string{
		"login": "user", "email": "user@example.com", "group": "DEFAULT", "password": "previous",
	}}
	diff := &terraform.InstanceDiff{
		RawConfig: cty.ObjectVal(map[string]cty.Value{"password_wo": cty.StringVal("initial")}),
		Attributes: map[string]*terraform.ResourceAttrDiff{
			"password": {Old: "previous", NewRemoved: true},
		},
	}
	state, diags := resourceMeIdentityUser().Apply(t.Context(), prior, diff, cfg)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if state == nil || state.ID != "user" || state.Attributes["password"] != "" || state.Attributes["password_wo"] != "" {
		t.Fatal("expected the existing user without either password in state")
	}
}

func TestAccMeIdentityUser_basic(t *testing.T) {
	desc := "Identity user created by Terraform Acc."
	email := "tf_acceptance_tests@example.com"
	group := "DEFAULT"
	login := acctest.RandomWithPrefix(test_prefix)
	password := base64.StdEncoding.EncodeToString([]byte(acctest.RandomWithPrefix(test_prefix)))
	config := fmt.Sprintf(testAccMeIdentityUserConfig, desc, email, group, login, password)

	resource.Test(t, resource.TestCase{
		PreCheck:  func() { testAccPreCheckCredentials(t) },
		Providers: testAccProviders,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					checkIdentityUserResourceAttr("ovh_me_identity_user.user_1", desc, email, group, login)...,
				),
			},
		},
	})
}

func TestAccMeIdentityUser_update(t *testing.T) {
	desc := "Identity user created by Terraform Acc."
	email := "tf_acceptance_tests@example.com"
	group := "DEFAULT"
	login := acctest.RandomWithPrefix(test_prefix)
	password := base64.StdEncoding.EncodeToString([]byte(acctest.RandomWithPrefix(test_prefix)))

	newEmail := "tf_acceptance_tests_new@example.com"

	resource.Test(t, resource.TestCase{
		PreCheck:  func() { testAccPreCheckCredentials(t) },
		Providers: testAccProviders,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(testAccMeIdentityUserConfig, desc, email, group, login, password),
				Check: resource.ComposeTestCheckFunc(
					checkIdentityUserResourceAttr("ovh_me_identity_user.user_1", desc, email, group, login)...,
				),
			},
			{
				Config: fmt.Sprintf(testAccMeIdentityUserConfig, desc, newEmail, group, login, password),
				Check: resource.ComposeTestCheckFunc(
					checkIdentityUserResourceAttr("ovh_me_identity_user.user_1", desc, newEmail, group, login)...,
				),
			}},
	})
}

func TestAccMeIdentityUser_passwordWO(t *testing.T) {
	const name = "ovh_me_identity_user.user_1"
	login := acctest.RandomWithPrefix(test_prefix)
	password := base64.StdEncoding.EncodeToString([]byte(acctest.RandomWithPrefix(test_prefix)))
	variables := config.Variables{"initial_password": config.StringVariable(password)}
	step := func(email string, action plancheck.ResourceActionType) resource.TestStep {
		return resource.TestStep{
			Config:          fmt.Sprintf(testAccMeIdentityUserPasswordWOConfig, login, email),
			ConfigVariables: variables,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(name, action),
					plancheck.ExpectKnownValue(name, tfjsonpath.New("password"), knownvalue.Null()),
					plancheck.ExpectKnownValue(name, tfjsonpath.New("password_wo"), knownvalue.Null()),
				},
			},
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(name, "email", email),
				resource.TestCheckNoResourceAttr(name, "password"),
				resource.TestCheckNoResourceAttr(name, "password_wo"),
			),
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:  func() { testAccPreCheckCredentials(t) },
		Providers: testAccProviders,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			// Terraform 1.11.0 cannot plan a sensitive ephemeral variable (hashicorp/terraform#36619).
			tfversion.SkipBelow(version.Must(version.NewVersion("1.11.1"))),
		},
		Steps: []resource.TestStep{
			step("tf_acceptance_tests@example.com", plancheck.ResourceActionCreate),
			step("tf_acceptance_tests_new@example.com", plancheck.ResourceActionUpdate),
			{
				ConfigVariables:   variables,
				ResourceName:      name,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

const testAccMeIdentityUserPasswordWOConfig = `
variable "initial_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "ovh_me_identity_user" "user_1" {
  login       = %q
  email       = %q
  password_wo = var.initial_password
}
`

const testAccMeIdentityUserConfig = `
resource "ovh_me_identity_user" "user_1" {
	description = "%s"
  	email       = "%s"
  	group       = "%s"
  	login       = "%s"
  	password    = "%s"
}
`
