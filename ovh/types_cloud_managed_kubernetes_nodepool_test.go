package ovh

import (
	"context"
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	ovhtypes "github.com/ovh/terraform-provider-ovh/v2/ovh/types"
)

const testMKSNodepoolResponse = `{
  "id": "np1", "checksum": "abc", "createdAt": "2026-01-01T00:00:00Z", "updatedAt": "2026-01-01T00:00:00Z",
  "resourceStatus": "READY",
  "targetSpec": {
    "name": "pool", "availabilityZone": "eu-west-par-a", "billingType": "HOURLY", "desiredNodes": 3,
    "nodeConfig": {"flavor": "b3-8", "attachFloatingIp": {"enabled": false}},
    "antiAffinity": {"enabled": true, "policy": "HARD"},
    "autoscaler": {"enabled": true, "minNodes": 1, "maxNodes": 5, "scaleDown": {"utilizationThreshold": 0.6000000238418579}},
    "template": {
      "metadata": {"labels": {"team": "a"}, "finalizers": ["f1"]},
      "spec": {"taints": [{"effect": "NoSchedule", "key": "k", "value": "v"}], "unschedulable": false}
    }
  },
  "currentState": {
    "name": "pool", "desiredNodes": 3, "nodeConfig": {"flavor": "b3-8"},
    "rollout": {"strategy": "ROLLING_UPDATE"}, "status": {"currentNodes": 3, "readyNodes": 2, "upToDateNodes": 3}
  }
}`

func TestCloudManagedKubernetesNodepool_mergeAndUpdate(t *testing.T) {
	ctx := context.Background()

	var rs resource.SchemaResponse
	NewCloudManagedKubernetesNodepoolResource().Schema(ctx, resource.SchemaRequest{}, &rs)
	if d := rs.Schema.ValidateImplementation(ctx); d.HasError() {
		t.Fatalf("invalid resource schema: %v", d)
	}
	var ds datasource.SchemaResponse
	NewCloudManagedKubernetesNodepoolDataSource().(*cloudManagedKubernetesNodepoolDataSource).Schema(ctx, datasource.SchemaRequest{}, &ds)
	if d := ds.Schema.ValidateImplementation(ctx); d.HasError() {
		t.Fatalf("invalid data source schema: %v", d)
	}

	var response CloudManagedKubernetesNodepoolAPIResponse
	if err := json.Unmarshal([]byte(testMKSNodepoolResponse), &response); err != nil {
		t.Fatal(err)
	}

	var diags diag.Diagnostics
	data := CloudManagedKubernetesNodepoolModel{ServiceName: tfStr("p1"), ManagedKubernetesId: tfStr("c1")}
	data.MergeWith(ctx, &response, &diags)
	if diags.HasError() {
		t.Fatalf("merge: %v", diags)
	}

	// The API omits empty annotations; state must keep {} to match a configured empty map.
	if ann := data.Template.Attributes()["metadata"].(types.Object).Attributes()["annotations"]; ann.IsNull() {
		t.Errorf("omitted annotations must merge as an empty map, got null")
	}

	// Setting the model in both states checks it matches each schema's types.
	state := tfsdk.State{Schema: rs.Schema, Raw: tftypes.NewValue(rs.Schema.Type().TerraformType(ctx), nil)}
	if d := state.Set(ctx, &data); d.HasError() {
		t.Fatalf("resource state set: %v", d)
	}
	dsState := tfsdk.State{Schema: ds.Schema, Raw: tftypes.NewValue(ds.Schema.Type().TerraformType(ctx), nil)}
	if d := dsState.Set(ctx, &data); d.HasError() {
		t.Fatalf("data source state set: %v", d)
	}

	// Read back from state, as Update does with the plan.
	var planned CloudManagedKubernetesNodepoolModel
	if d := state.Get(ctx, &planned); d.HasError() {
		t.Fatalf("state get: %v", d)
	}
	payload, err := json.Marshal(planned.ToUpdate(ctx, "abc", &diags))
	if err != nil || diags.HasError() {
		t.Fatalf("update payload: %v %v", err, diags)
	}
	body := string(payload)
	for _, forbidden := range []string{`"flavor"`, `"billingType"`, `"availabilityZone"`, `"antiAffinity"`, `"name"`} {
		if strings.Contains(body, forbidden) {
			t.Errorf("update payload must not carry %s: %s", forbidden, body)
		}
	}
	for _, expected := range []string{`"checksum":"abc"`, `"desiredNodes":3`, `"utilizationThreshold":0.6000000238418579`, `"labels":{"team":"a"}`, `"taints":[{"effect":"NoSchedule","key":"k","value":"v"}]`} {
		if !strings.Contains(body, expected) {
			t.Errorf("update payload must carry %s: %s", expected, body)
		}
	}

	createBody, err := json.Marshal(planned.ToCreate(ctx, &diags))
	if err != nil || diags.HasError() {
		t.Fatalf("create payload: %v %v", err, diags)
	}
	if !strings.Contains(string(createBody), `"nodeConfig":{"flavor":"b3-8"`) {
		t.Errorf("create payload must carry the node config: %s", createBody)
	}

	// An omitted desired_nodes is unknown at plan time and must not be sent.
	planned.DesiredNodes = ovhtypes.TfInt64Value{Int64Value: types.Int64Unknown()}
	if body, _ := json.Marshal(planned.ToCreate(ctx, &diags)); strings.Contains(string(body), "desiredNodes") {
		t.Errorf("create payload must omit an unset desiredNodes: %s", body)
	}
}

func TestCloudManagedKubernetesNodepool_autoscaler(t *testing.T) {
	ctx := context.Background()
	var response CloudManagedKubernetesNodepoolAPIResponse
	if err := json.Unmarshal([]byte(testMKSNodepoolResponse), &response); err != nil {
		t.Fatal(err)
	}

	var diags diag.Diagnostics
	data := CloudManagedKubernetesNodepoolModel{}
	data.MergeWith(ctx, &response, &diags)
	if diags.HasError() {
		t.Fatal(diags)
	}

	autoscalerTypes := data.Autoscaler.AttributeTypes(ctx)
	scaleDown := data.Autoscaler.Attributes()["scale_down"].(types.Object)

	for _, tc := range []struct {
		name    string
		enabled ovhtypes.TfBoolValue
		scale   types.Object
		wantErr bool
	}{
		{"enabled", ovhtypes.NewTfBoolValue(true), scaleDown, false},
		{"disabled", ovhtypes.NewTfBoolValue(false), scaleDown, true},
		{"omitted enabled", ovhtypes.TfBoolValue{BoolValue: types.BoolNull()}, scaleDown, true},
		{"unknown enabled", ovhtypes.TfBoolValue{BoolValue: types.BoolUnknown()}, scaleDown, false},
		{"omitted scale down", ovhtypes.NewTfBoolValue(false), types.ObjectNull(scaleDown.AttributeTypes(ctx)), false},
		{"unknown scale down", ovhtypes.NewTfBoolValue(false), types.ObjectUnknown(scaleDown.AttributeTypes(ctx)), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attrs := data.Autoscaler.Attributes()
			attrs["enabled"] = tc.enabled
			attrs["scale_down"] = tc.scale
			value := types.ObjectValueMust(autoscalerTypes, attrs)

			var validation validator.ObjectResponse
			autoscalerScaleDownValidator{}.ValidateObject(ctx, validator.ObjectRequest{Path: path.Root("autoscaler"), ConfigValue: value}, &validation)
			if validation.Diagnostics.HasError() != tc.wantErr {
				t.Errorf("validation errors: %v", validation.Diagnostics)
			}

			if tc.enabled.IsUnknown() || tc.scale.IsUnknown() {
				return
			}
			model := data
			model.Autoscaler = value
			for _, payload := range []any{model.ToCreate(ctx, &diags), model.ToUpdate(ctx, "abc", &diags)} {
				body, err := json.Marshal(payload)
				if err != nil || diags.HasError() {
					t.Fatalf("payload: %v %v", err, diags)
				}
				wantScale := !tc.enabled.IsNull() && tc.enabled.ValueBool() && !tc.scale.IsNull()
				if strings.Contains(string(body), `"scaleDown"`) != wantScale {
					t.Errorf("payload scaleDown presence: %s", body)
				}
			}
		})
	}

	var schemaResp resource.SchemaResponse
	NewCloudManagedKubernetesNodepoolResource().Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	if d := state.Set(ctx, &data); d.HasError() {
		t.Fatal(d)
	}

	planned := state
	if d := planned.SetAttribute(ctx, path.Root("autoscaler").AtName("enabled"), ovhtypes.NewTfBoolValue(false)); d.HasError() {
		t.Fatal(d)
	}
	config := planned
	if d := config.SetAttribute(ctx, path.Root("autoscaler").AtName("scale_down"), types.ObjectNull(scaleDown.AttributeTypes(ctx))); d.HasError() {
		t.Fatal(d)
	}

	req := resource.ModifyPlanRequest{
		State:  state,
		Plan:   tfsdk.Plan{Schema: schemaResp.Schema, Raw: planned.Raw},
		Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: config.Raw},
	}
	resp := resource.ModifyPlanResponse{Plan: req.Plan}
	NewCloudManagedKubernetesNodepoolResource().(*cloudManagedKubernetesNodepoolResource).ModifyPlan(ctx, req, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}

	var plannedScaleDown types.Object
	if d := resp.Plan.GetAttribute(ctx, path.Root("autoscaler").AtName("scale_down"), &plannedScaleDown); d.HasError() {
		t.Fatal(d)
	}
	if !plannedScaleDown.IsUnknown() {
		t.Errorf("scale_down after disabling autoscaler = %v, want unknown", plannedScaleDown)
	}
}

func TestCloudManagedKubernetesNodepool_utilizationThreshold(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		input string
		valid bool
	}{
		{"0", true}, {"1", true}, {"0.6", true}, {"0.60", true}, {"0.01", true}, {"0.99", true},
		{"0.635", false}, {"0.60000000000000000001", false}, {"-0.01", false}, {"1.01", false},
	} {
		t.Run(tc.input, func(t *testing.T) {
			n, _, err := big.ParseFloat(tc.input, 10, 512, big.ToNearestEven)
			if err != nil {
				t.Fatal(err)
			}
			var resp validator.NumberResponse
			utilizationThresholdValidator{}.ValidateNumber(ctx, validator.NumberRequest{ConfigValue: types.NumberValue(n)}, &resp)
			if got := !resp.Diagnostics.HasError(); got != tc.valid {
				t.Errorf("valid = %t, want %t: %v", got, tc.valid, resp.Diagnostics)
			}
		})
	}
	for _, v := range []types.Number{types.NumberNull(), types.NumberUnknown()} {
		var resp validator.NumberResponse
		utilizationThresholdValidator{}.ValidateNumber(ctx, validator.NumberRequest{ConfigValue: v}, &resp)
		if resp.Diagnostics.HasError() {
			t.Errorf("null or unknown must be accepted: %v", resp.Diagnostics)
		}
	}

	var response CloudManagedKubernetesNodepoolAPIResponse
	if err := json.Unmarshal([]byte(testMKSNodepoolResponse), &response); err != nil {
		t.Fatal(err)
	}
	var diags diag.Diagnostics
	data := CloudManagedKubernetesNodepoolModel{}
	data.MergeWith(ctx, &response, &diags)
	if diags.HasError() {
		t.Fatal(diags)
	}
	actual := at(data.Autoscaler, "scale_down", "utilization_threshold").(ovhtypes.TfTwoDecimalNumberValue)
	for _, tc := range []struct {
		input string
		equal bool
	}{
		{"0.6", true}, {"0.604", true}, {"0.605", false}, {"0.61", false},
	} {
		n, _, err := big.ParseFloat(tc.input, 10, 512, big.ToNearestEven)
		if err != nil {
			t.Fatal(err)
		}
		planned, err := (ovhtypes.TfTwoDecimalNumberType{}).ValueFromTerraform(ctx, tftypes.NewValue(tftypes.Number, n))
		if err != nil {
			t.Fatal(err)
		}
		equal, d := actual.NumberSemanticEquals(ctx, planned.(ovhtypes.TfTwoDecimalNumberValue))
		if d.HasError() || equal != tc.equal {
			t.Errorf("API threshold ~ %s = %t, want %t: %v", tc.input, equal, tc.equal, d)
		}
		if tc.input == "0.6" && actual.Equal(planned) {
			t.Error("strict equality must retain the difference in precision")
		}
	}
}

// A merge keeps every API value, including what the config omitted.
func TestCloudManagedKubernetesNodepool_mergeKeepsApiValues(t *testing.T) {
	ctx := context.Background()
	var response CloudManagedKubernetesNodepoolAPIResponse
	if err := json.Unmarshal([]byte(testMKSNodepoolResponse), &response); err != nil {
		t.Fatal(err)
	}

	var diags diag.Diagnostics
	attrTypes := managedKubernetesNodepoolAttrTypes()
	data := CloudManagedKubernetesNodepoolModel{
		ServiceName:         tfStr("p1"),
		ManagedKubernetesId: tfStr("c1"),
		AvailabilityZone:    ovhtypes.TfStringValue{StringValue: types.StringUnknown()},
		NodeConfig:          objectFrom(ctx, attrTypes["node_config"], &MKSNodeConfig{Flavor: tfStr("b3-8")}, &diags),
		AntiAffinity:        types.ObjectUnknown(attrTypes["anti_affinity"]),
		Autoscaler:          types.ObjectUnknown(attrTypes["autoscaler"]),
		Template: objectFrom(ctx, attrTypes["template"], &MKSNodeTemplate{Metadata: &MKSNodeTemplateMetadata{
			Labels: map[string]ovhtypes.TfStringValue{"team": tfStr("a")},
		}}, &diags),
	}
	data.MergeWith(ctx, &response, &diags)
	if diags.HasError() {
		t.Fatalf("merge: %v", diags)
	}

	for name, v := range map[string]attr.Value{
		"availability_zone":              data.AvailabilityZone,
		"anti_affinity":                  data.AntiAffinity,
		"autoscaler":                     data.Autoscaler,
		"node_config.attach_floating_ip": data.NodeConfig.Attributes()["attach_floating_ip"],
		"template.spec":                  data.Template.Attributes()["spec"],
		"template.metadata.labels":       data.Template.Attributes()["metadata"].(types.Object).Attributes()["labels"],
	} {
		if v.IsNull() || v.IsUnknown() {
			t.Errorf("%s must come from the API, got %s", name, v)
		}
	}
	if data.CurrentState.IsNull() || data.DesiredNodes.ValueInt64() != 3 {
		t.Error("current_state and computed attributes must come from the API")
	}
}
