package ovh

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	acctestresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/ovh/go-ovh/ovh"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/helpers"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/ovhwrap"
	"go.uber.org/ratelimit"
)

// The resources whose DELETE with force=true deletes or detaches what uses them.
var cloudForceDestroyResources = map[string]func(*Config) resource.Resource{
	"ovh_cloud_storage_block_volume":         func(c *Config) resource.Resource { return &cloudStorageBlockVolumeResource{config: c} },
	"ovh_cloud_storage_block_volume_backup":  func(c *Config) resource.Resource { return &cloudStorageBlockVolumeBackupResource{config: c} },
	"ovh_cloud_storage_file_share":           func(c *Config) resource.Resource { return &cloudStorageFileShareResource{config: c} },
	"ovh_cloud_instance_snapshot":            func(c *Config) resource.Resource { return &cloudInstanceSnapshotResource{config: c} },
	"ovh_cloud_loadbalancer_pool":            func(c *Config) resource.Resource { return &cloudLoadbalancerPoolResource{config: c} },
	"ovh_cloud_network_private_vrack":        func(c *Config) resource.Resource { return &cloudNetworkPrivateVrackResource{config: c} },
	"ovh_cloud_network_private_vrack_subnet": func(c *Config) resource.Resource { return &cloudNetworkPrivateSubnetResource{config: c} },
	"ovh_cloud_gateway":                      func(c *Config) resource.Resource { return &cloudGatewayResource{config: c} },
	"ovh_cloud_key_manager_container":        func(c *Config) resource.Resource { return &cloudKeyManagerContainerResource{config: c} },
	"ovh_cloud_key_manager_secret":           func(c *Config) resource.Resource { return &cloudKeyManagerSecretResource{config: c} },
}

// newCloudForceDestroyTestConfig serves the API with handler, /auth/time excepted.
func newCloudForceDestroyTestConfig(t *testing.T, handler http.HandlerFunc) *Config {
	t.Helper()
	for _, name := range []string{"OVH_CLIENT_ID", "OVH_CLIENT_SECRET", "OVH_ACCESS_TOKEN"} {
		t.Setenv(name, "")
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(req.URL.Path, "/auth/time") {
			fmt.Fprint(w, time.Now().Unix())
			return
		}
		handler(w, req)
	}))
	t.Cleanup(server.Close)

	client, err := ovh.NewClient(server.URL, "key", "secret", "consumer")
	if err != nil {
		t.Fatal(err)
	}
	return &Config{OVHClient: ovhwrap.NewClient(client, ratelimit.NewUnlimited())}
}

func cloudResourceSchema(t *testing.T, r resource.Resource) (schema.Schema, tftypes.Object) {
	t.Helper()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	return resp.Schema, resp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
}

// cloudForceDestroyValues fills every root string attribute, force_destroy when the resource has it, and leaves the rest null.
func cloudForceDestroyValues(objectType tftypes.Object, forceDestroy any) tftypes.Value {
	values := map[string]tftypes.Value{}
	for name, attributeType := range objectType.AttributeTypes {
		if attributeType.Is(tftypes.String) {
			values[name] = tftypes.NewValue(attributeType, "test-"+name)
			continue
		}
		values[name] = tftypes.NewValue(attributeType, nil)
	}
	if _, ok := values["force_destroy"]; ok {
		values["force_destroy"] = tftypes.NewValue(tftypes.Bool, forceDestroy)
	}
	return tftypes.NewValue(objectType, values)
}

// deleteQuery runs the Delete of r and returns the query string of its DELETE. The API answers 404, which ends the destroy.
func deleteQuery(t *testing.T, newResource func(*Config) resource.Resource, forceDestroy any) string {
	t.Helper()
	queries := []string{}
	config := newCloudForceDestroyTestConfig(t, func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodDelete {
			queries = append(queries, req.URL.RawQuery)
		}
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"message":"not found"}`)
	})
	r := newResource(config)
	resourceSchema, objectType := cloudResourceSchema(t, r)
	prior := tfsdk.State{Schema: resourceSchema, Raw: cloudForceDestroyValues(objectType, forceDestroy)}

	resp := resource.DeleteResponse{State: prior}
	r.Delete(context.Background(), resource.DeleteRequest{State: prior}, &resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("delete failed: %v", resp.Diagnostics)
	}
	if len(queries) != 1 {
		t.Fatalf("expected one DELETE, got %d", len(queries))
	}
	return queries[0]
}

func TestCloudForceDestroyDeleteQuery(t *testing.T) {
	for typeName, newResource := range cloudForceDestroyResources {
		for name, tt := range map[string]struct {
			forceDestroy any
			want         string
		}{
			"unset": {forceDestroy: nil, want: ""},
			"false": {forceDestroy: false, want: ""},
			"true":  {forceDestroy: true, want: "force=true"},
		} {
			t.Run(typeName+"/"+name, func(t *testing.T) {
				if got := deleteQuery(t, newResource, tt.forceDestroy); got != tt.want {
					t.Errorf("DELETE query = %q, want %q", got, tt.want)
				}
			})
		}
	}
}

// A refused delete must surface and keep the resource in the state.
func TestCloudForceDestroyRefusedDelete(t *testing.T) {
	for typeName, newResource := range cloudForceDestroyResources {
		t.Run(typeName, func(t *testing.T) {
			config := newCloudForceDestroyTestConfig(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusConflict)
				fmt.Fprint(w, `{"class":"Client::Conflict::ResourceInUse","message":"still in use"}`)
			})
			r := newResource(config)
			resourceSchema, objectType := cloudResourceSchema(t, r)
			prior := tfsdk.State{Schema: resourceSchema, Raw: cloudForceDestroyValues(objectType, nil)}

			resp := resource.DeleteResponse{State: prior}
			r.Delete(context.Background(), resource.DeleteRequest{State: prior}, &resp)

			if !resp.Diagnostics.HasError() {
				t.Fatal("expected the 409 to fail the destroy")
			}
			if detail := resp.Diagnostics.Errors()[0].Detail(); !strings.Contains(detail, "ResourceInUse") || !strings.Contains(detail, "still in use") {
				t.Errorf("error %q lacks the API class or message", detail)
			}
		})
	}
}

// force_destroy is not an API field: turning it on alone must reach the state without a PUT.
func TestCloudForceDestroyOnlyUpdate(t *testing.T) {
	ctx := context.Background()
	for typeName, newResource := range cloudForceDestroyResources {
		t.Run(typeName, func(t *testing.T) {
			config := newCloudForceDestroyTestConfig(t, func(w http.ResponseWriter, req *http.Request) {
				if req.Method != http.MethodGet {
					t.Errorf("unexpected %s %s", req.Method, req.URL.Path)
				}
				fmt.Fprint(w, `{"id":"test-id","checksum":"new","resourceStatus":"READY"}`)
			})
			r := newResource(config)
			resourceSchema, objectType := cloudResourceSchema(t, r)
			prior := tfsdk.State{Schema: resourceSchema, Raw: cloudForceDestroyValues(objectType, nil)}
			plan := tfsdk.Plan{Schema: resourceSchema, Raw: cloudForceDestroyValues(objectType, true)}

			resp := resource.UpdateResponse{State: prior}
			r.Update(ctx, resource.UpdateRequest{State: prior, Plan: plan}, &resp)

			if resp.Diagnostics.HasError() {
				t.Fatalf("update failed: %v", resp.Diagnostics)
			}
			assertForceDestroyState(t, resp.State.Raw)

			// The refresh must not lose it either.
			readResp := resource.ReadResponse{State: resp.State}
			r.Read(ctx, resource.ReadRequest{State: resp.State}, &readResp)
			if readResp.Diagnostics.HasError() {
				t.Fatalf("read failed: %v", readResp.Diagnostics)
			}
			assertForceDestroyState(t, readResp.State.Raw)
		})
	}
}

func assertForceDestroyState(t *testing.T, state tftypes.Value) {
	t.Helper()
	var values map[string]tftypes.Value
	if err := state.As(&values); err != nil {
		t.Fatal(err)
	}
	if !values["force_destroy"].Equal(tftypes.NewValue(tftypes.Bool, true)) {
		t.Errorf("force_destroy = %v, want true", values["force_destroy"])
	}
	if !values["id"].Equal(tftypes.NewValue(tftypes.String, "test-id")) {
		t.Errorf("id = %v, want test-id", values["id"])
	}
}

// An unknown id would replace every resource that references it, only because force_destroy was turned on.
func TestCloudForceDestroyPlanKeepsID(t *testing.T) {
	for typeName, newResource := range cloudForceDestroyResources {
		t.Run(typeName, func(t *testing.T) {
			resourceSchema, objectType := cloudResourceSchema(t, newResource(nil))
			prior := cloudForceDestroyValues(objectType, nil)

			var configValues map[string]tftypes.Value
			if err := cloudForceDestroyValues(objectType, true).As(&configValues); err != nil {
				t.Fatal(err)
			}
			for name, attribute := range resourceSchema.Attributes {
				if attribute.IsComputed() && !attribute.IsOptional() {
					configValues[name] = tftypes.NewValue(objectType.AttributeTypes[name], nil)
				}
			}
			config := tftypes.NewValue(objectType, configValues)
			proposed := proposeNewStateLikeTerraformCore(t, resourceSchema.Attributes, objectType, config, prior)

			dynamic := func(value tftypes.Value) *tfprotov6.DynamicValue {
				dynamicValue, err := tfprotov6.NewDynamicValue(objectType, value)
				if err != nil {
					t.Fatal(err)
				}
				return &dynamicValue
			}
			resp, err := providerserver.NewProtocol6(&OvhProvider{})().PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
				TypeName:         typeName,
				PriorState:       dynamic(prior),
				Config:           dynamic(config),
				ProposedNewState: dynamic(proposed),
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, diagnostic := range resp.Diagnostics {
				if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
					t.Fatalf("plan failed: %s: %s", diagnostic.Summary, diagnostic.Detail)
				}
			}
			if len(resp.RequiresReplace) > 0 {
				t.Errorf("turning on force_destroy replaces the resource: %v", describeAttributePaths(resp.RequiresReplace))
			}
			planned, err := resp.PlannedState.Unmarshal(objectType)
			if err != nil {
				t.Fatal(err)
			}
			assertForceDestroyState(t, planned)
		})
	}
}

// createOutOfBand creates a resource Terraform does not know and returns its endpoint once it is READY.
func createOutOfBand(t *testing.T, collection string, payload any) (string, error) {
	t.Helper()
	var created struct {
		Id string `json:"id"`
	}
	if err := testAccOVHClient.Post(collection, payload, &created); err != nil {
		return "", fmt.Errorf("create in %s: %w", collection, err)
	}
	endpoint := collection + "/" + url.PathEscape(created.Id)
	// Removes it when the test fails before the destroy does, or when the destroy must keep it.
	t.Cleanup(func() {
		if err := testAccOVHClient.Delete(endpoint, nil); err != nil && !isNotFoundAPIError(err) {
			t.Logf("delete %s: %v", endpoint, err)
		}
	})
	return endpoint, helpers.WaitForAPIv2ResourceStatusReady(context.Background(), testAccOVHClient, endpoint)
}

func isNotFoundAPIError(err error) bool {
	var apiErr *ovh.APIError
	return errors.As(err, &apiErr) && apiErr.Code == http.StatusNotFound
}

// A snapshot made outside Terraform blocks the destroy of its volume until force_destroy is applied.
func TestAccCloudStorageBlockVolume_forceDestroy(t *testing.T) {
	serviceName := os.Getenv("OVH_CLOUD_PROJECT_SERVICE_TEST")
	region := os.Getenv("OVH_CLOUD_PROJECT_REGION_TEST")
	volumeName := acctest.RandomWithPrefix(testAccResourceCloudStorageBlockVolumeNamePrefix)
	const resourceName = "ovh_cloud_storage_block_volume.volume"

	config := func(forceDestroy string) string {
		return fmt.Sprintf(`
resource "ovh_cloud_storage_block_volume" "volume" {
  service_name = "%s"
  name         = "%s"
  size         = 10
  region       = "%s"
  volume_type  = "CLASSIC"
  %s
}
`, serviceName, volumeName, region, forceDestroy)
	}

	var snapshotEndpoint string
	acctestresource.Test(t, acctestresource.TestCase{
		PreCheck: func() {
			testAccPreCheckCloud(t)
			testAccCheckCloudProjectExists(t)
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			err := testAccOVHClient.Get(snapshotEndpoint, nil)
			if isNotFoundAPIError(err) {
				return nil
			}
			return fmt.Errorf("the snapshot must be deleted with its volume, GET %s answered: %v", snapshotEndpoint, err)
		},
		Steps: []acctestresource.TestStep{
			{
				Config: config(""),
				Check: func(s *terraform.State) error {
					var err error
					snapshotEndpoint, err = createOutOfBand(t, "/v2/publicCloud/project/"+url.PathEscape(serviceName)+"/storage/block/snapshot",
						&CloudStorageBlockVolumeSnapshotCreatePayload{TargetSpec: &CloudStorageBlockVolumeSnapshotTargetSpec{
							Location: &CloudStorageBlockVolumeSnapshotLocation{Region: region},
							Name:     volumeName,
							VolumeId: s.RootModule().Resources[resourceName].Primary.ID,
						}})
					return err
				},
			},
			{
				Config:      config(""),
				Destroy:     true,
				ExpectError: regexp.MustCompile("HasDependentSnapshots"),
			},
			{
				Config: config("force_destroy = true"),
				ConfigPlanChecks: acctestresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate)},
				},
				Check: acctestresource.TestCheckResourceAttr(resourceName, "force_destroy", "true"),
			},
		},
	})
}

// A container made outside Terraform blocks the destroy of its secret until force_destroy is applied, then loses the secret and is kept.
func TestAccCloudKeyManagerSecret_forceDestroy(t *testing.T) {
	serviceName := os.Getenv("OVH_CLOUD_PROJECT_SERVICE_TEST")
	region := os.Getenv("OVH_CLOUD_PROJECT_REGION_TEST")
	name := acctest.RandomWithPrefix(test_prefix)

	const resourceName = "ovh_cloud_key_manager_secret.test"

	config := func(forceDestroy string) string {
		return fmt.Sprintf(`
resource "ovh_cloud_key_manager_secret" "test" {
  service_name = "%s"
  region       = "%s"
  name         = "%s"
  secret_type  = "OPAQUE"
  %s
}
`, serviceName, region, name, forceDestroy)
	}

	var containerEndpoint string
	acctestresource.Test(t, acctestresource.TestCase{
		PreCheck:                 func() { testAccPreCheckCloudKeyManager(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			var container CloudKeyManagerContainerAPIResponse
			if err := testAccOVHClient.Get(containerEndpoint, &container); err != nil {
				return fmt.Errorf("the container must be kept: %w", err)
			}
			if container.CurrentState != nil && len(container.CurrentState.SecretRefs) > 0 {
				return fmt.Errorf("the container still holds %v", container.CurrentState.SecretRefs)
			}
			return nil
		},
		Steps: []acctestresource.TestStep{{
			Config: config(""),
			Check: func(s *terraform.State) error {
				var err error
				containerEndpoint, err = createOutOfBand(t, "/v2/publicCloud/project/"+url.PathEscape(serviceName)+"/keyManager/container",
					&CloudKeyManagerContainerCreatePayload{TargetSpec: &CloudKeyManagerContainerTargetSpec{
						Location: &CloudKeyManagerLocation{Region: region},
						Name:     name,
						Type:     "GENERIC",
						SecretRefs: []CloudKeyManagerSecretRef{{
							Name:   "my-secret",
							Secret: &CloudKeyManagerSecretID{ID: s.RootModule().Resources[resourceName].Primary.ID},
						}},
					}})
				return err
			},
		}, {
			Config:      config(""),
			Destroy:     true,
			ExpectError: regexp.MustCompile("ResourceInUse"),
		}, {
			Config: config("force_destroy = true"),
			ConfigPlanChecks: acctestresource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate)},
			},
			Check: acctestresource.TestCheckResourceAttr(resourceName, "force_destroy", "true"),
		}},
	})
}
