package ovh

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	resourceschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	acctestresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/ovh/go-ovh/ovh"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/ovhwrap"
	"go.uber.org/ratelimit"
)

func newVpsTestResource(t *testing.T, newResource func() fwresource.Resource, method, apiPath string, status int, body string) *vpsResource {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("/1.0/auth/time", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, time.Now().Unix())
	})
	mux.HandleFunc(apiPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client, err := ovh.NewClient(server.URL+"/1.0", "key", "secret", "consumer")
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	r := newResource().(*vpsResource)
	r.config = &Config{OVHClient: ovhwrap.NewClient(client, ratelimit.NewUnlimited())}
	return r
}

func newVpsTestState(t *testing.T, r fwresource.Resource, model *VpsModel) tfsdk.State {
	t.Helper()
	ctx := context.Background()

	var schemaResp fwresource.SchemaResponse
	r.Schema(ctx, fwresource.SchemaRequest{}, &schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("schema diagnostics: %v", schemaResp.Diagnostics)
	}

	state := tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
	}
	if model != nil {
		if diags := state.Set(ctx, model); diags.HasError() {
			t.Fatalf("unexpected diagnostics: %v", diags)
		}
	}
	return state
}

func TestVpsResourceSchemaModelVersionValidation(t *testing.T) {
	ctx := context.Background()
	schema := VpsResourceSchema(ctx)
	model := schema.Attributes["model"].(resourceschema.SingleNestedAttribute)
	version := model.Attributes["version"].(resourceschema.StringAttribute)
	versionValidator := version.Validators[0]
	expectedDescription := `value must be one of: ["2013v1" "2014v1" "2015v1" "2017v1" "2017v2" "2017v3" "2018v1" "2018v2" "2019v1" "2025v1" "2027v1"]`

	if got := versionValidator.Description(ctx); got != expectedDescription {
		t.Fatalf("expected plan type validator description %q, got %q", expectedDescription, got)
	}

	for _, planType := range []string{
		"2013v1",
		"2014v1",
		"2015v1",
		"2017v1",
		"2017v2",
		"2017v3",
		"2018v1",
		"2018v2",
		"2019v1",
		"2025v1",
		"2027v1",
	} {
		t.Run(planType, func(t *testing.T) {
			var response validator.StringResponse

			versionValidator.ValidateString(ctx, validator.StringRequest{
				ConfigValue: types.StringValue(planType),
			}, &response)

			if response.Diagnostics.HasError() {
				t.Fatalf("expected plan type %q to be accepted, got diagnostics: %#v", planType, response.Diagnostics)
			}
		})
	}

	var response validator.StringResponse
	versionValidator.ValidateString(ctx, validator.StringRequest{
		ConfigValue: types.StringValue("unsupported-vps-plan"),
	}, &response)
	if !response.Diagnostics.HasError() {
		t.Fatal("expected an unsupported plan type to be rejected")
	}
}

const testAccVpsBasic = `
data "ovh_me" "myaccount" {}

data "ovh_order_cart" "mycart" {
  ovh_subsidiary = data.ovh_me.myaccount.ovh_subsidiary
}

data "ovh_order_cart_product_plan" "vps" {
  cart_id        = data.ovh_order_cart.mycart.id
  price_capacity = "renew"
  product        = "vps"
  plan_code      = "vps-le-2-2-40"
}

resource "ovh_vps" "myvps" {
  display_name = "%s"
  netboot_mode = "rescue"

  image_id = "45b2f222-ab10-44ed-863f-720942762b6f"
  public_ssh_key = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABgQDSD76EaLUzJjf70W8W2uU9FzEyl68di67Bd20qtYfBLJpFJuX/RJC9StI1y1RnXXqC1Lf/Yo+yJzvNx0iqLxCX1G7g0XYex74HkgC6a2QeNhp9M56ANZtA3TKKAbkZ1xobfhOPWpq3lEFp7dgJctcILBPL3l6OjKf6NIxHo5yF67Vy4D0nWl5utumNdWhhlX7MtVQooszLyIwPlNO+DzD3ZnJFCt2Z1jdRkhm/Oobtx17CZ+5SN23tgHXS6pLOgM6w30M11zkI510z95IAIHhRT7MbiXICkvG/0qHuSftz1j/CcHFbttNB27dH86vByumfSEgRKaoRkCqrn64IWrSsFr3Smsf7gZWLBlYLliGPyn8Tsr9bT5pRul6yTvVbfZ31RREBr1I0Lp4q++d+fIpa3LtMGRaMb9huJYy8cwW/Vfzbxsqfz9xzjIOFNcYl7J9l4cvz3hgSlai2Jgngw5ShNVlxcIKUdiynZWm09nQudlYNHgor9ID+JACzCfPkUZ8"

  ovh_subsidiary = data.ovh_order_cart.mycart.ovh_subsidiary
  plan = [
    {
      duration     = "P1M"
      plan_code    = data.ovh_order_cart_product_plan.vps.plan_code
      pricing_mode = "default"

      configuration = [
        {
          label = "vps_datacenter"
          value = "WAW"
        },
        {
          label = "vps_os"
          value = "Debian 10"
        }
      ]
    }
  ]
}
`

const testAccVpsDoNotSendPassword = `
data "ovh_me" "myaccount" {}

data "ovh_order_cart" "mycart" {
  ovh_subsidiary = data.ovh_me.myaccount.ovh_subsidiary
}

data "ovh_order_cart_product_plan" "vps" {
  cart_id        = data.ovh_order_cart.mycart.id
  price_capacity = "renew"
  product        = "vps"
  plan_code      = "vps-le-2-2-40"
}

resource "ovh_vps" "myvps" {
  display_name = "%s"
  netboot_mode = "rescue"

  image_id = "45b2f222-ab10-44ed-863f-720942762b6f"
  public_ssh_key = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABgQDSD76EaLUzJjf70W8W2uU9FzEyl68di67Bd20qtYfBLJpFJuX/RJC9StI1y1RnXXqC1Lf/Yo+yJzvNx0iqLxCX1G7g0XYex74HkgC6a2QeNhp9M56ANZtA3TKKAbkZ1xobfhOPWpq3lEFp7dgJctcILBPL3l6OjKf6NIxHo5yF67Vy4D0nWl5utumNdWhhlX7MtVQooszLyIwPlNO+DzD3ZnJFCt2Z1jdRkhm/Oobtx17CZ+5SN23tgHXS6pLOgM6w30M11zkI510z95IAIHhRT7MbiXICkvG/0qHuSftz1j/CcHFbttNB27dH86vByumfSEgRKaoRkCqrn64IWrSsFr3Smsf7gZWLBlYLliGPyn8Tsr9bT5pRul6yTvVbfZ31RREBr1I0Lp4q++d+fIpa3LtMGRaMb9huJYy8cwW/Vfzbxsqfz9xzjIOFNcYl7J9l4cvz3hgSlai2Jgngw5ShNVlxcIKUdiynZWm09nQudlYNHgor9ID+JACzCfPkUZ8"
  do_not_send_password = true

  ovh_subsidiary = data.ovh_order_cart.mycart.ovh_subsidiary
  plan = [
    {
      duration     = "P1M"
      plan_code    = data.ovh_order_cart_product_plan.vps.plan_code
      pricing_mode = "default"

      configuration = [
        {
          label = "vps_datacenter"
          value = "WAW"
        },
        {
          label = "vps_os"
          value = "Debian 10"
        }
      ]
    }
  ]
}
`

const testAccVpsReinstallImageOnly = `
data "ovh_me" "myaccount" {}

data "ovh_order_cart" "mycart" {
  ovh_subsidiary = data.ovh_me.myaccount.ovh_subsidiary
}

data "ovh_order_cart_product_plan" "vps" {
  cart_id        = data.ovh_order_cart.mycart.id
  price_capacity = "renew"
  product        = "vps"
  plan_code      = "vps-le-2-2-40"
}

resource "ovh_vps" "myvps" {
  display_name = "%s"
  netboot_mode = "rescue"

  image_id = "45b2f222-ab10-44ed-863f-720942762b6f"

  ovh_subsidiary = data.ovh_order_cart.mycart.ovh_subsidiary
  plan = [
    {
      duration     = "P1M"
      plan_code    = data.ovh_order_cart_product_plan.vps.plan_code
      pricing_mode = "default"

      configuration = [
        {
          label = "vps_datacenter"
          value = "WAW"
        },
        {
          label = "vps_os"
          value = "Debian 10"
        }
      ]
    }
  ]
}
`

func TestAccResourceVps_basic(t *testing.T) {
	displayName := acctest.RandomWithPrefix(test_prefix)
	config := fmt.Sprintf(
		testAccVpsBasic,
		displayName,
	)

	acctestresource.Test(t, acctestresource.TestCase{
		PreCheck:                 func() { testAccPreCheckOrderVPS(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []acctestresource.TestStep{
			{
				Config: config,
				Check: acctestresource.ComposeTestCheckFunc(
					acctestresource.TestCheckResourceAttr(
						"ovh_vps.myvps", "netboot_mode", "rescue"),
					acctestresource.TestCheckResourceAttr(
						"ovh_vps.myvps", "display_name", displayName),
					acctestresource.TestCheckResourceAttr(
						"ovh_vps.myvps", "public_ssh_key", "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABgQDSD76EaLUzJjf70W8W2uU9FzEyl68di67Bd20qtYfBLJpFJuX/RJC9StI1y1RnXXqC1Lf/Yo+yJzvNx0iqLxCX1G7g0XYex74HkgC6a2QeNhp9M56ANZtA3TKKAbkZ1xobfhOPWpq3lEFp7dgJctcILBPL3l6OjKf6NIxHo5yF67Vy4D0nWl5utumNdWhhlX7MtVQooszLyIwPlNO+DzD3ZnJFCt2Z1jdRkhm/Oobtx17CZ+5SN23tgHXS6pLOgM6w30M11zkI510z95IAIHhRT7MbiXICkvG/0qHuSftz1j/CcHFbttNB27dH86vByumfSEgRKaoRkCqrn64IWrSsFr3Smsf7gZWLBlYLliGPyn8Tsr9bT5pRul6yTvVbfZ31RREBr1I0Lp4q++d+fIpa3LtMGRaMb9huJYy8cwW/Vfzbxsqfz9xzjIOFNcYl7J9l4cvz3hgSlai2Jgngw5ShNVlxcIKUdiynZWm09nQudlYNHgor9ID+JACzCfPkUZ8"),
					acctestresource.TestCheckResourceAttr(
						"ovh_vps.myvps", "image_id", os.Getenv("OVH_VPS_IMAGE_ID")),
				),
			},
		},
	})
}

func TestAccResourceVps_doNotSendPassword(t *testing.T) {
	displayName := acctest.RandomWithPrefix(test_prefix)
	config := fmt.Sprintf(
		testAccVpsBasic,
		displayName,
	)

	acctestresource.Test(t, acctestresource.TestCase{
		PreCheck:                 func() { testAccPreCheckOrderVPS(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []acctestresource.TestStep{
			{
				Config: config,
				Check: acctestresource.ComposeTestCheckFunc(
					acctestresource.TestCheckResourceAttr(
						"ovh_vps.myvps", "netboot_mode", "rescue"),
					acctestresource.TestCheckResourceAttr(
						"ovh_vps.myvps", "display_name", displayName),
					acctestresource.TestCheckResourceAttr(
						"ovh_vps.myvps", "public_ssh_key", "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABgQDSD76EaLUzJjf70W8W2uU9FzEyl68di67Bd20qtYfBLJpFJuX/RJC9StI1y1RnXXqC1Lf/Yo+yJzvNx0iqLxCX1G7g0XYex74HkgC6a2QeNhp9M56ANZtA3TKKAbkZ1xobfhOPWpq3lEFp7dgJctcILBPL3l6OjKf6NIxHo5yF67Vy4D0nWl5utumNdWhhlX7MtVQooszLyIwPlNO+DzD3ZnJFCt2Z1jdRkhm/Oobtx17CZ+5SN23tgHXS6pLOgM6w30M11zkI510z95IAIHhRT7MbiXICkvG/0qHuSftz1j/CcHFbttNB27dH86vByumfSEgRKaoRkCqrn64IWrSsFr3Smsf7gZWLBlYLliGPyn8Tsr9bT5pRul6yTvVbfZ31RREBr1I0Lp4q++d+fIpa3LtMGRaMb9huJYy8cwW/Vfzbxsqfz9xzjIOFNcYl7J9l4cvz3hgSlai2Jgngw5ShNVlxcIKUdiynZWm09nQudlYNHgor9ID+JACzCfPkUZ8"),
					acctestresource.TestCheckResourceAttr(
						"ovh_vps.myvps", "do_not_send_password", "true"),
					acctestresource.TestCheckResourceAttr(
						"ovh_vps.myvps", "image_id", os.Getenv("OVH_VPS_IMAGE_ID")),
				),
			},
		},
	})
}

func TestAccResourceVps_reinstallImageOnly(t *testing.T) {
	displayName := acctest.RandomWithPrefix(test_prefix)
	config := fmt.Sprintf(
		testAccVpsReinstallImageOnly,
		displayName,
	)

	acctestresource.Test(t, acctestresource.TestCase{
		PreCheck:                 func() { testAccPreCheckOrderVPS(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []acctestresource.TestStep{
			{
				Config: config,
				Check: acctestresource.ComposeTestCheckFunc(
					acctestresource.TestCheckResourceAttr(
						"ovh_vps.myvps", "netboot_mode", "rescue"),
					acctestresource.TestCheckResourceAttr(
						"ovh_vps.myvps", "display_name", displayName),
					acctestresource.TestCheckResourceAttr(
						"ovh_vps.myvps", "image_id", os.Getenv("OVH_VPS_IMAGE_ID")),
				),
			},
		},
	})
}

// TestVpsWaitForVPSTasks tests that waitForVPSTasks correctly polls the tasks
// endpoint until no todo/doing tasks remain.
func TestVpsWaitForVPSTasks(t *testing.T) {
	ctx := context.Background()

	callCount := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/1.0/auth/time", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, time.Now().Unix())
	})
	mux.HandleFunc("/1.0/vps/test-vps/tasks", func(w http.ResponseWriter, r *http.Request) {
		callCount++
		state := r.URL.Query().Get("state")
		if callCount <= 2 {
			// First two calls: state=todo returns a task
			if state == "todo" {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `[12345]`)
				return
			}
			// First two calls: state=doing returns a task
			if state == "doing" {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `[67890]`)
				return
			}
		}
		// Third+ calls: both empty
		if state == "todo" || state == "doing" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `[]`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `[]`)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client, err := ovh.NewClient(server.URL+"/1.0", "key", "secret", "consumer")
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	r := &vpsResource{
		config: &Config{OVHClient: ovhwrap.NewClient(client, ratelimit.NewUnlimited())},
	}

	err = r.waitForVPSTasks(ctx, "test-vps")
	if err != nil {
		t.Fatalf("waitForVPSTasks failed: %v", err)
	}

	if callCount != 4 {
		t.Fatalf("expected 4 calls (todo+doing x2), got %d", callCount)
	}
}

// TestVpsWaitForVPSReinstall tests that waitForVPSReinstall correctly polls
// the tasks endpoint for a reinstallVm task until done.
func TestVpsWaitForVPSReinstall(t *testing.T) {
	ctx := context.Background()

	callCount := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/1.0/auth/time", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, time.Now().Unix())
	})
	mux.HandleFunc("/1.0/vps/test-vps/tasks", func(w http.ResponseWriter, r *http.Request) {
		callCount++
		state := r.URL.Query().Get("state")
		if callCount <= 2 {
			// First two calls: state=doing returns reinstall task in progress
			if state == "doing" {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `[{"id":12345,"state":"doing","type":"reinstallVm","progress":50,"date":"2026-12-18T10:00:00Z"}]`)
				return
			}
			// No state filter: return the reinstall task
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `[{"id":12345,"state":"doing","type":"reinstallVm","progress":50,"date":"2026-12-18T10:00:00Z"}]`)
			return
		}
		// Third call: state=doing returns task done
		if callCount == 3 {
			if state == "doing" {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `[{"id":12345,"state":"done","type":"reinstallVm","progress":100,"date":"2026-12-18T10:05:00Z"}]`)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `[{"id":12345,"state":"done","type":"reinstallVm","progress":100,"date":"2026-12-18T10:05:00Z"}]`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `[]`)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client, err := ovh.NewClient(server.URL+"/1.0", "key", "secret", "consumer")
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}

	r := &vpsResource{
		config: &Config{OVHClient: ovhwrap.NewClient(client, ratelimit.NewUnlimited())},
	}

	err = r.waitForVPSReinstall(ctx, "test-vps")
	if err != nil {
		t.Fatalf("waitForVPSReinstall failed: %v", err)
	}

	if callCount < 3 {
		t.Fatalf("expected at least 3 calls, got %d", callCount)
	}
}
