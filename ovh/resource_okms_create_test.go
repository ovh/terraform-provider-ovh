package ovh

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/ovh/go-ovh/ovh"
	"github.com/ovh/terraform-provider-ovh/v2/ovh/ovhwrap"
	"go.uber.org/ratelimit"
)

// TestOkmsCreateOrderNotDelivered orders a KMS from a fake API whose order 42
// is paid but never delivered (its status is "unknown"). Create stops there: the
// error names order 42 and how to adopt the KMS once delivered, no state is
// saved, and nothing is looked up for an order that has no KMS yet.
func TestOkmsCreateOrderNotDelivered(t *testing.T) {
	testOkmsCreateOrderFails(t, "unknown", "/details")
}

// TestOkmsCreateOrderDeliveredKmsNotFound: order 42 is delivered, but the
// KMS's name can't be read from it (its details fail). Create stops there, with
// the same error, and looks no KMS up by an empty name.
func TestOkmsCreateOrderDeliveredKmsNotFound(t *testing.T) {
	testOkmsCreateOrderFails(t, "delivered", "/v2/okms/")
}

func testOkmsCreateOrderFails(t *testing.T, status, notRequested string) {
	var mu sync.Mutex
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/1.0/auth/time" {
			fmt.Fprint(w, time.Now().Unix())
			return
		}
		mu.Lock()
		requests = append(requests, r.Method+" "+r.URL.Path)
		mu.Unlock()
		switch r.Method + " " + r.URL.Path {
		case "POST /1.0/order/cart":
			json.NewEncoder(w).Encode(map[string]interface{}{"cartId": "c1"})
		case "POST /1.0/order/cart/c1/assign", "POST /1.0/me/order/42/pay":
			fmt.Fprint(w, "null")
		case "POST /1.0/order/cart/c1/okms":
			json.NewEncoder(w).Encode(map[string]interface{}{"cartId": "c1", "itemId": 7})
		case "POST /1.0/order/cart/c1/item/7/configuration":
			json.NewEncoder(w).Encode(map[string]interface{}{"id": 1})
		case "GET /1.0/me/payment/method":
			fmt.Fprint(w, "[3]")
		case "POST /1.0/order/cart/c1/checkout":
			json.NewEncoder(w).Encode(map[string]interface{}{"orderId": 42})
		case "GET /1.0/me/order/42/status": // never delivered
			fmt.Fprintf(w, "%q", status)
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"class": "Client::NotFound", "message": "not found"}`)
		}
	}))
	t.Cleanup(server.Close)
	for _, name := range []string{"OVH_CLIENT_ID", "OVH_CLIENT_SECRET", "OVH_ACCESS_TOKEN"} {
		t.Setenv(name, "")
	}
	client, err := ovh.NewClient(server.URL+"/1.0", "key", "secret", "consumer")
	if err != nil {
		t.Fatal(err)
	}
	config := &Config{OVHClient: ovhwrap.NewClient(client, ratelimit.NewUnlimited())}

	ctx := context.Background()
	r := NewOkmsResource()
	r.(resource.ResourceWithConfigure).Configure(ctx, resource.ConfigureRequest{ProviderData: config}, &resource.ConfigureResponse{})
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	objectType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	values := map[string]tftypes.Value{}
	for name, attributeType := range objectType.AttributeTypes {
		values[name] = tftypes.NewValue(attributeType, nil)
	}
	values["region"] = tftypes.NewValue(tftypes.String, "eu-west-par")
	values["ovh_subsidiary"] = tftypes.NewValue(tftypes.String, "FR")
	values["display_name"] = tftypes.NewValue(tftypes.String, "kms")
	plan := tftypes.NewValue(objectType, values)

	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objectType, nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: plan}}, &resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("Create succeeded on an undelivered order")
	}
	var details []string
	for _, d := range resp.Diagnostics.Errors() {
		details = append(details, d.Summary()+": "+d.Detail())
	}
	all := strings.Join(details, "\n")
	if len(details) != 1 || !strings.Contains(all, "order 42") || !strings.Contains(all, "import") {
		t.Errorf("want one error naming order 42 and the import, got:\n%s", all)
	}
	if !resp.State.Raw.IsNull() {
		t.Errorf("state saved for an undelivered order: %v", resp.State.Raw)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, req := range requests {
		if strings.Contains(req, notRequested) || strings.Contains(req, "/serviceInfos") {
			t.Errorf("looked up a KMS that can't be found: %s", req)
		}
	}
}
