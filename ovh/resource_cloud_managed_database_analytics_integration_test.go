package ovh

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	managedDatabaseIntegrationTestPath     = managedDatabasePostgresqlTestItemPath + "/integration"
	managedDatabaseIntegrationTestItemPath = managedDatabaseIntegrationTestPath + "/i1"
)

// managedDatabaseIntegrationTestAnswer is an integration as the API returns it: without its parameters,
// and with the dates apiv2 puts in when v1 gives none.
func managedDatabaseIntegrationTestAnswer(status string) string {
	return `{"id": "i1", "sourceServiceId": "` + managedDatabasePostgresqlTestId + `", "destinationServiceId": "dst", "type": "GRAFANA_DATASOURCE",
		"status": "` + status + `", "checksum": "c1", "createdAt": "1970-01-01T00:00:00Z", "updatedAt": "1970-01-01T00:00:00Z"}`
}

func newManagedDatabaseIntegrationTestResource(t *testing.T, answers map[string][]managedDatabaseTestAnswer) (*cloudManagedDatabaseIntegrationResource, func(string) []string) {
	t.Helper()
	config, bodies := newManagedDatabaseTestConfig(t, answers)
	r := NewCloudManagedDatabaseIntegrationResource().(*cloudManagedDatabaseIntegrationResource)
	r.config = config
	return r, bodies
}

func managedDatabaseIntegrationTestParameters(value string) types.Map {
	return types.MapValueMust(types.StringType, map[string]attr.Value{"datasource_name": types.StringValue(value)})
}

func managedDatabaseIntegrationTestPlan() CloudManagedDatabaseIntegrationModel {
	return CloudManagedDatabaseIntegrationModel{
		ServiceName:          types.StringValue("pj"),
		Engine:               types.StringValue("postgresql"),
		ServiceId:            types.StringValue(managedDatabasePostgresqlTestId),
		SourceServiceId:      types.StringValue(managedDatabasePostgresqlTestId),
		DestinationServiceId: types.StringValue("dst"),
		Type:                 types.StringValue("GRAFANA_DATASOURCE"),
		Parameters:           managedDatabaseIntegrationTestParameters("pg"),
		Id:                   types.StringUnknown(),
		Status:               types.StringUnknown(),
		Checksum:             types.StringUnknown(),
	}
}

// managedDatabaseIntegrationTestState is the integration once created, with the parameters of the plan.
func managedDatabaseIntegrationTestState() CloudManagedDatabaseIntegrationModel {
	state := managedDatabaseIntegrationTestPlan()
	state.Id = types.StringValue("i1")
	state.Status = types.StringValue("READY")
	state.Checksum = types.StringValue("c1")
	return state
}

// managedDatabaseIntegrationTestImport returns the answer to the import of i1, which holds its private
// state.
func managedDatabaseIntegrationTestImport(t *testing.T, r *cloudManagedDatabaseIntegrationResource) fwresource.ImportStateResponse {
	t.Helper()
	resp := fwresource.ImportStateResponse{State: managedDatabaseObjectTestState(t, r, nil)}
	resp.Private = newZero(resp.Private)
	r.ImportState(context.Background(), fwresource.ImportStateRequest{ID: "pj/postgresql/" + managedDatabasePostgresqlTestId + "/i1"}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	return resp
}

// newZero returns a new zero value of the type p points to, which works for a type internal to the
// framework, such as the private state data.
func newZero[T any](p *T) *T {
	return new(T)
}

func TestCloudManagedDatabasePostgresqlIntegrationCreate(t *testing.T) {
	ctx := context.Background()
	r, bodies := newManagedDatabaseIntegrationTestResource(t, map[string][]managedDatabaseTestAnswer{
		// v1 answers a 5xx of Aiven with this 409.
		"POST " + managedDatabaseIntegrationTestPath:    {{http.StatusConflict, `{"class": "Client::Conflict::SystemUnavailable", "message": "system is unavailable"}`}, {http.StatusOK, managedDatabaseIntegrationTestAnswer("CREATING")}},
		"GET " + managedDatabaseIntegrationTestItemPath: {{http.StatusOK, managedDatabaseIntegrationTestAnswer("CREATING")}, {http.StatusOK, managedDatabaseIntegrationTestAnswer("READY")}},
	})

	plan := managedDatabaseIntegrationTestPlan()
	resp := fwresource.CreateResponse{State: managedDatabaseObjectTestState(t, r, nil)}
	r.Create(ctx, fwresource.CreateRequest{Plan: managedDatabaseObjectTestPlan(t, r, &plan)}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}

	posts := bodies("POST " + managedDatabaseIntegrationTestPath)
	if len(posts) != 2 {
		t.Fatalf("expected the POST to be retried once after the 409, got %d POST", len(posts))
	}
	assertManagedDatabaseJSON(t, json.RawMessage(posts[1]), `{
		"sourceServiceId": "`+managedDatabasePostgresqlTestId+`",
		"destinationServiceId": "dst",
		"type": "GRAFANA_DATASOURCE",
		"parameters": {"datasource_name": "pg"}
	}`)
	var got CloudManagedDatabaseIntegrationModel
	resp.Diagnostics.Append(resp.State.Get(ctx, &got)...)
	if got.Status.ValueString() != "READY" || !got.Parameters.Equal(plan.Parameters) || !resp.State.Raw.IsFullyKnown() {
		t.Errorf("unexpected state: %v", resp.State.Raw)
	}
}

func TestCloudManagedDatabasePostgresqlIntegrationRead(t *testing.T) {
	ctx := context.Background()
	r, _ := newManagedDatabaseIntegrationTestResource(t, map[string][]managedDatabaseTestAnswer{
		"GET " + managedDatabaseIntegrationTestItemPath: {{http.StatusOK, managedDatabaseIntegrationTestAnswer("READY")}},
	})

	state := managedDatabaseIntegrationTestState()
	resp := fwresource.ReadResponse{State: managedDatabaseObjectTestState(t, r, &state)}
	r.Read(ctx, fwresource.ReadRequest{State: managedDatabaseObjectTestState(t, r, &state)}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	// The API doesn't return the parameters: the state keeps them.
	var got CloudManagedDatabaseIntegrationModel
	resp.Diagnostics.Append(resp.State.Get(ctx, &got)...)
	if !got.Parameters.Equal(state.Parameters) {
		t.Errorf("unexpected parameters %s", got.Parameters)
	}
}

func TestCloudManagedDatabasePostgresqlIntegrationModifyPlan(t *testing.T) {
	ctx := context.Background()
	r := NewCloudManagedDatabaseIntegrationResource().(*cloudManagedDatabaseIntegrationResource)
	imported := managedDatabaseIntegrationTestImport(t, r).Private

	for name, tc := range map[string]struct {
		current, planned types.Map
		imported         bool
		replace          bool
	}{
		"unchanged": {managedDatabaseIntegrationTestParameters("pg"), managedDatabaseIntegrationTestParameters("pg"), false, false},
		"changed":   {managedDatabaseIntegrationTestParameters("pg"), managedDatabaseIntegrationTestParameters("other"), false, true},
		"removed":   {managedDatabaseIntegrationTestParameters("pg"), types.MapNull(types.StringType), false, true},
		"added":     {types.MapNull(types.StringType), managedDatabaseIntegrationTestParameters("pg"), false, true},
		// An import has no parameters: setting them adopts the integration.
		"imported": {types.MapNull(types.StringType), managedDatabaseIntegrationTestParameters("pg"), true, false},
	} {
		t.Run(name, func(t *testing.T) {
			state := managedDatabaseIntegrationTestState()
			state.Parameters = tc.current
			plan := state
			plan.Parameters = tc.planned
			req := fwresource.ModifyPlanRequest{
				Plan:  managedDatabaseObjectTestPlan(t, r, &plan),
				State: managedDatabaseObjectTestState(t, r, &state),
			}
			if tc.imported {
				req.Private = imported
			}
			resp := fwresource.ModifyPlanResponse{Plan: managedDatabaseObjectTestPlan(t, r, &plan)}
			r.ModifyPlan(ctx, req, &resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
			}
			if replace := len(resp.RequiresReplace) > 0; replace != tc.replace {
				t.Errorf("unexpected RequiresReplace %v", resp.RequiresReplace)
			}
		})
	}
}

// After an import, setting the parameters only records them, and clears the import mark.
func TestCloudManagedDatabasePostgresqlIntegrationUpdate(t *testing.T) {
	ctx := context.Background()
	r, bodies := newManagedDatabaseIntegrationTestResource(t, map[string][]managedDatabaseTestAnswer{
		"GET " + managedDatabaseIntegrationTestItemPath: {{http.StatusOK, managedDatabaseIntegrationTestAnswer("READY")}},
	})

	state := managedDatabaseIntegrationTestState()
	state.Parameters = types.MapNull(types.StringType)
	plan := managedDatabaseIntegrationTestPlan()
	plan.Id = state.Id
	private := managedDatabaseIntegrationTestImport(t, r).Private
	resp := fwresource.UpdateResponse{State: managedDatabaseObjectTestState(t, r, &state), Private: private}
	r.Update(ctx, fwresource.UpdateRequest{
		Plan:    managedDatabaseObjectTestPlan(t, r, &plan),
		State:   managedDatabaseObjectTestState(t, r, &state),
		Private: private,
	}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	if imported, _ := resp.Private.GetKey(ctx, managedDatabaseIntegrationImported); imported != nil {
		t.Errorf("the integration is still marked as imported")
	}

	for _, request := range bodies("") {
		if method, _, _ := strings.Cut(request, " "); method != http.MethodGet {
			t.Errorf("unexpected request %s", request)
		}
	}
	var got CloudManagedDatabaseIntegrationModel
	resp.Diagnostics.Append(resp.State.Get(ctx, &got)...)
	if !got.Parameters.Equal(plan.Parameters) || got.Status.ValueString() != "READY" || !resp.State.Raw.IsFullyKnown() {
		t.Errorf("unexpected state: %v", resp.State.Raw)
	}
}

// v1 refuses an integration of a service that is neither its source nor its destination.
func TestCloudManagedDatabasePostgresqlIntegrationValidateConfig(t *testing.T) {
	ctx := context.Background()
	r := NewCloudManagedDatabaseIntegrationResource().(*cloudManagedDatabaseIntegrationResource)

	for name, tc := range map[string]struct {
		source, destination string
		valid               bool
	}{
		"source":      {managedDatabasePostgresqlTestId, "dst", true},
		"destination": {"src", managedDatabasePostgresqlTestId, true},
		"neither":     {"src", "dst", false},
	} {
		t.Run(name, func(t *testing.T) {
			model := managedDatabaseIntegrationTestPlan()
			model.SourceServiceId = types.StringValue(tc.source)
			model.DestinationServiceId = types.StringValue(tc.destination)
			plan := managedDatabaseObjectTestPlan(t, r, &model)
			var resp fwresource.ValidateConfigResponse
			r.ValidateConfig(ctx, fwresource.ValidateConfigRequest{Config: tfsdk.Config{Schema: plan.Schema, Raw: plan.Raw}}, &resp)
			if resp.Diagnostics.HasError() == tc.valid {
				t.Errorf("unexpected diagnostics: %v", resp.Diagnostics)
			}
		})
	}
}

func TestCloudManagedDatabasePostgresqlIntegrationDelete(t *testing.T) {
	ctx := context.Background()
	r, _ := newManagedDatabaseIntegrationTestResource(t, map[string][]managedDatabaseTestAnswer{
		"DELETE " + managedDatabaseIntegrationTestItemPath: {{http.StatusOK, managedDatabaseIntegrationTestAnswer("DELETING")}},
		"GET " + managedDatabaseIntegrationTestItemPath:    {{http.StatusOK, managedDatabaseIntegrationTestAnswer("DELETING")}, {http.StatusNotFound, `{"message": "integration not found"}`}},
	})

	state := managedDatabaseIntegrationTestState()
	resp := fwresource.DeleteResponse{State: managedDatabaseObjectTestState(t, r, &state)}
	r.Delete(ctx, fwresource.DeleteRequest{State: managedDatabaseObjectTestState(t, r, &state)}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
}

// newManagedDatabaseIntegrationLiveLikeTestAPI returns the endpoint of a fake API holding at most one
// integration of the tested PostgreSQL service, i1, which, as with v1, is created and deleted at once
// and returned without its parameters. It also returns a function giving the bodies of the POST
// received.
func newManagedDatabaseIntegrationLiveLikeTestAPI(t *testing.T) (string, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var posts []string
	exists := false
	mux := http.NewServeMux()
	mux.HandleFunc("/1.0/auth/time", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, time.Now().Unix())
	})
	mux.HandleFunc("/1.0/auth/details", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"account": "xx1111-ovh", "method": "provider"}`)
	})
	mux.HandleFunc("POST "+managedDatabaseIntegrationTestPath, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		body, _ := io.ReadAll(r.Body)
		posts, exists = append(posts, string(body)), true
		fmt.Fprint(w, managedDatabaseIntegrationTestAnswer("READY"))
	})
	mux.HandleFunc(managedDatabaseIntegrationTestItemPath, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case !exists:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"message": "integration not found"}`)
		case r.Method == http.MethodDelete:
			exists = false
			fmt.Fprint(w, managedDatabaseIntegrationTestAnswer("DELETING"))
		default:
			fmt.Fprint(w, managedDatabaseIntegrationTestAnswer("READY"))
		}
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server.URL + "/1.0", func() []string {
		mu.Lock()
		defer mu.Unlock()
		return posts
	}
}

// Setting the parameters of an integration created without them recreates it, since the API can't
// change them. Setting those of an imported integration only records them.
func TestCloudManagedDatabasePostgresqlIntegrationLiveLikePlan(t *testing.T) {
	endpoint, posts := newManagedDatabaseIntegrationLiveLikeTestAPI(t)
	integration := "ovh_cloud_managed_database_integration.integration"
	provider := fmt.Sprintf(`
provider "ovh" {
  endpoint           = %q
  application_key    = "key"
  application_secret = "secret"
  consumer_key       = "consumer"
}
`, endpoint)
	config := func(parameters, blocks string) string {
		return provider + fmt.Sprintf(`
resource "ovh_cloud_managed_database_integration" "integration" {
  service_name           = "pj"
  engine                 = "postgresql"
  service_id             = %[1]q
  source_service_id      = %[1]q
  destination_service_id = "dst"
  type                   = "GRAFANA_DATASOURCE"
  parameters             = %[2]s
}
%[3]s`, managedDatabasePostgresqlTestId, parameters, blocks)
	}
	// posted checks the number of POST received, and the parameters of the last one.
	posted := func(count int, parameters map[string]string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			bodies := posts()
			if len(bodies) != count {
				return fmt.Errorf("expected %d POST, got %d", count, len(bodies))
			}
			var body managedDatabaseIntegrationCreation
			if err := json.Unmarshal([]byte(bodies[count-1]), &body); err != nil {
				return err
			}
			if !maps.Equal(body.Parameters, parameters) {
				return fmt.Errorf("unexpected parameters in the POST: %v", body.Parameters)
			}
			return nil
		}
	}
	parameters := map[string]string{"datasource_name": "pg"}
	action := func(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
		return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(integration, action)}}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("null", ""),
				Check:  posted(1, nil),
			},
			{
				Config:           config(`{ datasource_name = "pg" }`, ""),
				ConfigPlanChecks: action(plancheck.ResourceActionReplace),
				Check:            posted(2, parameters),
			},
			{
				Config: provider + `
removed {
  from = ovh_cloud_managed_database_integration.integration
  lifecycle {
    destroy = false
  }
}
`,
			},
			{
				Config: config(`{ datasource_name = "pg" }`, fmt.Sprintf(`
import {
  to = ovh_cloud_managed_database_integration.integration
  id = "pj/postgresql/%s/i1"
}
`, managedDatabasePostgresqlTestId)),
				ConfigPlanChecks: action(plancheck.ResourceActionUpdate),
				Check: resource.ComposeTestCheckFunc(
					posted(2, parameters),
					resource.TestCheckResourceAttr(integration, "parameters.datasource_name", "pg"),
				),
			},
		},
	})
}

// testAccCloudManagedIntegrationTestCase integrates the tested service of the engine with the existing
// service of its INTEGRATION_DESTINATION setting, by an integration of its INTEGRATION_TYPE setting,
// which must link the engine to the engine of the destination, with the parameters of its optional
// INTEGRATION_PARAMETERS setting, a map such as { topic = "logs" }.
func testAccCloudManagedIntegrationTestCase(t *testing.T, category managedDatabaseCategory, engine string) resource.TestCase {
	name := acctest.RandomWithPrefix(test_prefix)
	destination, integrationType := testAccCloudManagedServiceEnv(category, engine, "INTEGRATION_DESTINATION"), testAccCloudManagedServiceEnv(category, engine, "INTEGRATION_TYPE")
	service := "ovh" + category.typeName("")
	integration := service + "_integration.integration"
	parameters := "null"
	if value := os.Getenv(testAccCloudManagedServiceEnv(category, engine, "INTEGRATION_PARAMETERS")); value != "" {
		parameters = value
	}

	return resource.TestCase{
		PreCheck: func() {
			testAccPreCheckCloudManagedService(t, category, engine)
			checkEnvOrSkip(t, destination)
			checkEnvOrSkip(t, integrationType)
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckCloudManagedServiceDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccCloudManagedServiceConfig(category, engine, name, fmt.Sprintf("  description = %q", name), "") + fmt.Sprintf(`
resource "%[1]s_integration" "integration" {
  service_name           = %[1]s.db.service_name
  engine                 = %[1]s.db.engine
  service_id             = %[1]s.db.id
  source_service_id      = %[1]s.db.id
  destination_service_id = %[2]q
  type                   = %[3]q
  parameters             = %[4]s
}
`, service, os.Getenv(destination), os.Getenv(integrationType), parameters),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(integration, "status", "READY"),
					resource.TestCheckResourceAttrSet(integration, "id"),
				),
			},
			{
				ResourceName:      integration,
				ImportState:       true,
				ImportStateVerify: true,
				// The API doesn't return the parameters.
				ImportStateVerifyIgnore: []string{"parameters"},
				ImportStateIdFunc:       testAccCloudManagedImportStateIdFunc(integration),
			},
		},
	}
}

func TestAccCloudManagedDatabasePostgresqlIntegration_basic(t *testing.T) {
	resource.Test(t, testAccCloudManagedIntegrationTestCase(t, managedDatabaseFamily, "postgresql"))
}

func TestAccCloudManagedAnalyticsKafkaIntegration_basic(t *testing.T) {
	resource.Test(t, testAccCloudManagedIntegrationTestCase(t, managedAnalyticsFamily, "kafka"))
}
