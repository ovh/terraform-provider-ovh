package ovh

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/ovh/go-ovh/ovh"
	"github.com/ovh/terraform-provider-ovh/v3/ovh/ovhwrap"
	"go.uber.org/ratelimit"
)

const deleteTestVrackServicesId = "vrs-test"

// TestVrackServicesDelete checks that the removal of the service endpoints
// before the termination never blocks it, whatever the error.
func TestVrackServicesDelete(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"OVH_CLIENT_ID", "OVH_CLIENT_SECRET", "OVH_ACCESS_TOKEN"} {
		t.Setenv(name, "")
	}

	const (
		withEndpoint    = `{"cidr":"192.168.0.0/29","subnetCidr":"192.168.0.0/24","serviceEndpoints":[{"managedServiceURN":"urn:v1:eu:resource:vrackServices:managed"}]}`
		withoutEndpoint = `{"cidr":"192.168.0.0/29","subnetCidr":"192.168.0.0/24","serviceEndpoints":[]}`
	)

	for name, tt := range map[string]struct {
		serviceRange  string
		removalStatus int
		removalBody   string
		wantRemoval   bool
		wantWarning   string
	}{
		"endpoints removal fails": {
			serviceRange:  withEndpoint,
			removalStatus: http.StatusInternalServerError,
			removalBody:   `{"message":"internal error"}`,
			wantRemoval:   true,
			wantWarning:   "internal error",
		},
		"endpoints removed": {
			serviceRange:  withEndpoint,
			removalStatus: http.StatusOK,
			removalBody:   `null`,
			wantRemoval:   true,
		},
		"no service endpoint": {
			serviceRange: withoutEndpoint,
		},
	} {
		t.Run(name, func(t *testing.T) {
			var removals, terminates int
			vrackServicesPath := "/v2/vrackServices/resource/" + deleteTestVrackServicesId
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case req.URL.Path == "/auth/time":
					fmt.Fprint(w, time.Now().Unix())
				case req.Method == http.MethodGet && req.URL.Path == vrackServicesPath:
					fmt.Fprintf(w, `{"id":%q,"resourceStatus":"READY","targetSpec":{"subnets":[],"services":{"serviceRange":[%s]}}}`,
						deleteTestVrackServicesId, tt.serviceRange)
				// The service endpoints are removed by sending the target specification without them
				case req.Method == http.MethodPut && req.URL.Path == vrackServicesPath:
					removals++
					w.WriteHeader(tt.removalStatus)
					fmt.Fprint(w, tt.removalBody)
				case req.Method == http.MethodGet && req.URL.Path == "/services" && req.URL.Query().Get("resourceName") == deleteTestVrackServicesId:
					fmt.Fprint(w, `[42]`)
				case req.Method == http.MethodGet && req.URL.Path == "/me/notification/email/history":
					fmt.Fprint(w, `[]`)
				case req.Method == http.MethodPost && req.URL.Path == "/services/42/terminate":
					// A 460 (already suspended) ends the termination without waiting for the confirmation email
					terminates++
					w.WriteHeader(460)
					fmt.Fprint(w, `{"message":"This service is expired"}`)
				default:
					t.Errorf("unexpected request: %s %s", req.Method, req.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()

			client, err := ovh.NewClient(server.URL, "key", "secret", "consumer")
			if err != nil {
				t.Fatal(err)
			}
			r := &vrackServicesResource{config: &Config{OVHClient: ovhwrap.NewClient(client, ratelimit.NewUnlimited())}}

			var schemaResp resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
			objectType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
			values := map[string]tftypes.Value{}
			for attribute, attributeType := range objectType.AttributeTypes {
				values[attribute] = tftypes.NewValue(attributeType, nil)
			}
			values["id"] = tftypes.NewValue(tftypes.String, deleteTestVrackServicesId)
			prior := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objectType, values)}

			resp := resource.DeleteResponse{State: prior}
			r.Delete(ctx, resource.DeleteRequest{State: prior}, &resp)

			if resp.Diagnostics.HasError() {
				t.Fatalf("unexpected error: %v", resp.Diagnostics)
			}
			if removed := removals > 0; removed != tt.wantRemoval {
				t.Errorf("service endpoints removal sent: %v, want %v", removed, tt.wantRemoval)
			}
			if terminates != 1 {
				t.Errorf("got %d termination calls, want 1", terminates)
			}

			warnings := resp.Diagnostics.Warnings()
			if tt.wantWarning == "" {
				if len(warnings) != 0 {
					t.Errorf("unexpected warnings: %v", warnings)
				}
				return
			}
			if len(warnings) != 1 {
				t.Fatalf("got %d warnings, want 1: %v", len(warnings), resp.Diagnostics)
			}
			if detail := warnings[0].Detail(); !strings.Contains(detail, tt.wantWarning) {
				t.Errorf("warning detail %q lacks %q", detail, tt.wantWarning)
			}
		})
	}
}
