package ovh

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ovhtypes "github.com/ovh/terraform-provider-ovh/v2/ovh/types"
)

func loadbalancerNetworkObject(id, subnetId string, ip attr.Value) types.Object {
	return types.ObjectValueMust(
		LoadbalancerNetworkAttrTypes(),
		map[string]attr.Value{
			"id":        ovhtypes.NewTfStringValue(id),
			"subnet_id": ovhtypes.NewTfStringValue(subnetId),
			"ip":        ip,
		},
	)
}

func TestCloudLoadbalancerToCreate_Network(t *testing.T) {
	model := CloudLoadbalancerModel{
		Name:       ovhtypes.NewTfStringValue("test-lb"),
		Region:     ovhtypes.NewTfStringValue("GRA11"),
		FlavorName: ovhtypes.NewTfStringValue("SMALL"),
		Network:    loadbalancerNetworkObject("net-id", "subnet-id", ovhtypes.NewTfStringValue("10.0.0.37")),
	}

	payload := model.ToCreate()
	if payload.TargetSpec == nil {
		t.Fatal("expected targetSpec to be non-nil")
	}

	if payload.TargetSpec.Network == nil {
		t.Fatal("expected targetSpec.network to be non-nil")
	}

	if payload.TargetSpec.Network.ID != "net-id" {
		t.Fatalf("unexpected targetSpec.network.id: got %q", payload.TargetSpec.Network.ID)
	}

	if payload.TargetSpec.Network.SubnetID != "subnet-id" {
		t.Fatalf("unexpected targetSpec.network.subnetId: got %q", payload.TargetSpec.Network.SubnetID)
	}

	if payload.TargetSpec.Network.IP != "10.0.0.37" {
		t.Fatalf("unexpected targetSpec.network.ip: got %q", payload.TargetSpec.Network.IP)
	}
}

func TestCloudLoadbalancerToCreate_NetworkWithoutIP(t *testing.T) {
	model := CloudLoadbalancerModel{
		Name:       ovhtypes.NewTfStringValue("test-lb"),
		Region:     ovhtypes.NewTfStringValue("GRA11"),
		FlavorName: ovhtypes.NewTfStringValue("SMALL"),
		Network:    loadbalancerNetworkObject("net-id", "subnet-id", ovhtypes.TfStringValue{StringValue: types.StringNull()}),
	}

	payload := model.ToCreate()
	if payload.TargetSpec.Network.IP != "" {
		t.Fatalf("expected targetSpec.network.ip to be empty, got %q", payload.TargetSpec.Network.IP)
	}
}

func TestCloudLoadbalancerToCreate_NetworkWithoutID(t *testing.T) {
	model := CloudLoadbalancerModel{
		Name:       ovhtypes.NewTfStringValue("test-lb"),
		Region:     ovhtypes.NewTfStringValue("GRA11"),
		FlavorName: ovhtypes.NewTfStringValue("SMALL"),
		Network: types.ObjectValueMust(
			LoadbalancerNetworkAttrTypes(),
			map[string]attr.Value{
				"id":        ovhtypes.TfStringValue{StringValue: types.StringUnknown()},
				"subnet_id": ovhtypes.NewTfStringValue("subnet-id"),
				"ip":        ovhtypes.TfStringValue{StringValue: types.StringNull()},
			},
		),
	}

	payloadJSON, err := json.Marshal(model.ToCreate())
	if err != nil {
		t.Fatalf("marshal create payload: %s", err)
	}

	expectedNetworkJSON := `"network":{"subnetId":"subnet-id"}`
	if !strings.Contains(string(payloadJSON), expectedNetworkJSON) {
		t.Fatalf("expected %s in the create payload, got %s", expectedNetworkJSON, payloadJSON)
	}
}

func TestCloudLoadbalancerMergeWith_NetworkWithoutIDIsNull(t *testing.T) {
	model := CloudLoadbalancerModel{
		Network: types.ObjectValueMust(
			LoadbalancerNetworkAttrTypes(),
			map[string]attr.Value{
				"id":        ovhtypes.TfStringValue{StringValue: types.StringUnknown()},
				"subnet_id": ovhtypes.NewTfStringValue("subnet-id"),
				"ip":        ovhtypes.TfStringValue{StringValue: types.StringNull()},
			},
		),
	}

	model.MergeWith(context.Background(), &CloudLoadbalancerAPIResponse{
		Id: "lb-id",
		TargetSpec: &CloudLoadbalancerAPITargetSpec{
			Name:    "test-lb",
			Network: &CloudLoadbalancerAPINetworkRef{SubnetID: "subnet-id"},
		},
	})

	networkID := model.Network.Attributes()["id"]
	if !networkID.IsNull() {
		t.Fatalf("expected network.id to be null when the targetSpec carries none, got %s", networkID)
	}
}

func TestCloudLoadbalancerToUpdate_OmitsNetworkWhenIPUnchanged(t *testing.T) {
	model := CloudLoadbalancerModel{
		Name:        ovhtypes.NewTfStringValue("test-lb"),
		Description: ovhtypes.NewTfStringValue("desc"),
		Network:     loadbalancerNetworkObject("net-id", "subnet-id", ovhtypes.NewTfStringValue("10.0.0.37")),
	}

	state := model

	payload := model.ToUpdate("checksum-123", &state)
	if payload.Checksum != "checksum-123" {
		t.Fatalf("unexpected checksum: got %q", payload.Checksum)
	}

	if payload.TargetSpec.Name != "test-lb" {
		t.Fatalf("unexpected targetSpec.name: got %q", payload.TargetSpec.Name)
	}

	if payload.TargetSpec.Description != "desc" {
		t.Fatalf("unexpected targetSpec.description: got %q", payload.TargetSpec.Description)
	}

	if payload.TargetSpec.Network != nil {
		t.Fatalf("expected no targetSpec.network when network.ip is unchanged, got %+v", payload.TargetSpec.Network)
	}
}

func TestCloudLoadbalancerToUpdate_NetworkIP(t *testing.T) {
	null := ovhtypes.TfStringValue{StringValue: types.StringNull()}

	tests := []struct {
		name         string
		stateIP      attr.Value
		plannedIP    attr.Value
		expectedJSON string
	}{
		{
			name:         "attach",
			stateIP:      null,
			plannedIP:    ovhtypes.NewTfStringValue("203.0.113.42"),
			expectedJSON: `"network":{"subnetId":"state-subnet-id","ip":"203.0.113.42"}`,
		},
		{
			name:         "swap",
			stateIP:      ovhtypes.NewTfStringValue("203.0.113.42"),
			plannedIP:    ovhtypes.NewTfStringValue("203.0.113.43"),
			expectedJSON: `"network":{"subnetId":"state-subnet-id","ip":"203.0.113.43"}`,
		},
		{
			name:         "detach",
			stateIP:      ovhtypes.NewTfStringValue("203.0.113.42"),
			plannedIP:    null,
			expectedJSON: `"network":{"subnetId":"state-subnet-id"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state := CloudLoadbalancerModel{
				Name:    ovhtypes.NewTfStringValue("test-lb"),
				Network: loadbalancerNetworkObject("net-id", "state-subnet-id", tt.stateIP),
			}
			plan := CloudLoadbalancerModel{
				Name:    ovhtypes.NewTfStringValue("test-lb"),
				Network: loadbalancerNetworkObject("net-id", "plan-subnet-id", tt.plannedIP),
			}

			payloadJSON, err := json.Marshal(plan.ToUpdate("checksum-123", &state))
			if err != nil {
				t.Fatalf("marshal update payload: %s", err)
			}

			if !strings.Contains(string(payloadJSON), tt.expectedJSON) {
				t.Fatalf("expected %s in the update payload, got %s", tt.expectedJSON, payloadJSON)
			}
		})
	}
}

func TestCloudLoadbalancerMutableAttrs_Network(t *testing.T) {
	if !slices.Contains(loadbalancerMutableAttrs.Objects, "network") {
		t.Fatalf("expected network in loadbalancerMutableAttrs.Objects, got %v", loadbalancerMutableAttrs.Objects)
	}
}

func TestCloudLoadbalancerMergeWith_CurrentStateAddresses(t *testing.T) {
	model := CloudLoadbalancerModel{
		Network: types.ObjectNull(LoadbalancerNetworkAttrTypes()),
	}

	model.MergeWith(context.Background(), &CloudLoadbalancerAPIResponse{
		Id:             "lb-id",
		ResourceStatus: "READY",
		TargetSpec: &CloudLoadbalancerAPITargetSpec{
			Name:     "test-lb",
			Location: &CloudLoadbalancerAPILocation{Region: "GRA11"},
			Network: &CloudLoadbalancerAPINetworkRef{
				ID:       "net-id",
				SubnetID: "subnet-id",
			},
			Flavor: &CloudLoadbalancerAPIFlavorRef{Name: "SMALL"},
		},
		CurrentState: &CloudLoadbalancerAPICurrentState{
			Name:     "test-lb",
			Location: &CloudLoadbalancerAPILocation{Region: "GRA11"},
			Network: &CloudLoadbalancerAPINetwork{
				ID:       "net-id",
				SubnetID: "subnet-id",
				Addresses: []CloudLoadbalancerAPIAddress{
					{IP: "10.0.0.37", Type: "FIXED"},
					{IP: "51.1.2.3", Type: "FLOATING"},
				},
			},
		},
	})

	networkAttrs := model.Network.Attributes()
	if got := loadbalancerObjectString(networkAttrs, "subnet_id"); got != "subnet-id" {
		t.Fatalf("unexpected network.subnet_id: got %q", got)
	}

	if !networkAttrs["ip"].IsNull() {
		t.Fatalf("expected network.ip to stay null, got %v", networkAttrs["ip"])
	}

	currentNetwork, ok := model.CurrentState.Attributes()["network"].(types.Object)
	if !ok {
		t.Fatalf("expected current_state.network to be an object, got %T", model.CurrentState.Attributes()["network"])
	}

	addresses, ok := currentNetwork.Attributes()["addresses"].(types.List)
	if !ok {
		t.Fatalf("expected current_state.network.addresses to be a list, got %T", currentNetwork.Attributes()["addresses"])
	}

	elems := addresses.Elements()
	if len(elems) != 2 {
		t.Fatalf("expected 2 addresses, got %d", len(elems))
	}

	first := elems[0].(types.Object).Attributes()
	if got := loadbalancerObjectString(first, "ip"); got != "10.0.0.37" {
		t.Fatalf("unexpected addresses[0].ip: got %q", got)
	}
	if got := loadbalancerObjectString(first, "type"); got != "FIXED" {
		t.Fatalf("unexpected addresses[0].type: got %q", got)
	}

	second := elems[1].(types.Object).Attributes()
	if got := loadbalancerObjectString(second, "type"); got != "FLOATING" {
		t.Fatalf("unexpected addresses[1].type: got %q", got)
	}
}

func TestCloudLoadbalancerMergeWith_NetworkIP(t *testing.T) {
	null := ovhtypes.TfStringValue{StringValue: types.StringNull()}
	addresses := []CloudLoadbalancerAPIAddress{
		{IP: "10.0.0.37", Type: "FIXED"},
		{IP: "203.0.113.42", Type: "FLOATING"},
	}

	tests := []struct {
		name       string
		network    types.Object
		apiIP      string
		expectedIP string
	}{
		{
			name:    "floating IP detached out of band",
			network: loadbalancerNetworkObject("net-id", "subnet-id", ovhtypes.NewTfStringValue("203.0.113.42")),
			apiIP:   "",
		},
		{
			name:    "pinned private address removed from config",
			network: loadbalancerNetworkObject("net-id", "subnet-id", null),
			apiIP:   "10.0.0.37",
		},
		{
			name:       "floating IP attached out of band",
			network:    loadbalancerNetworkObject("net-id", "subnet-id", null),
			apiIP:      "203.0.113.42",
			expectedIP: "203.0.113.42",
		},
		{
			name:       "configured private pin",
			network:    loadbalancerNetworkObject("net-id", "subnet-id", ovhtypes.NewTfStringValue("10.0.0.37")),
			apiIP:      "10.0.0.37",
			expectedIP: "10.0.0.37",
		},
		{
			name:       "import of a pinned private address",
			network:    types.ObjectNull(LoadbalancerNetworkAttrTypes()),
			apiIP:      "10.0.0.37",
			expectedIP: "10.0.0.37",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := CloudLoadbalancerModel{Network: tt.network}

			model.MergeWith(context.Background(), &CloudLoadbalancerAPIResponse{
				Id: "lb-id",
				CurrentState: &CloudLoadbalancerAPICurrentState{
					Network: &CloudLoadbalancerAPINetwork{ID: "net-id", SubnetID: "subnet-id", Addresses: addresses},
				},
				TargetSpec: &CloudLoadbalancerAPITargetSpec{
					Name:    "test-lb",
					Network: &CloudLoadbalancerAPINetworkRef{ID: "net-id", SubnetID: "subnet-id", IP: tt.apiIP},
				},
			})

			ip := model.Network.Attributes()["ip"]
			if tt.expectedIP == "" {
				if !ip.IsNull() {
					t.Fatalf("expected network.ip to be null, got %s", ip)
				}
				return
			}
			if got := loadbalancerObjectString(model.Network.Attributes(), "ip"); got != tt.expectedIP {
				t.Fatalf("expected network.ip %q, got %q", tt.expectedIP, got)
			}
		})
	}
}

func TestCloudLoadbalancerRefresh_FloatingIPDetachedOutOfBand(t *testing.T) {
	const fip = "203.0.113.42"

	state := CloudLoadbalancerModel{
		Name:    ovhtypes.NewTfStringValue("test-lb"),
		Network: loadbalancerNetworkObject("net-id", "subnet-id", ovhtypes.NewTfStringValue(fip)),
	}

	state.MergeWith(context.Background(), &CloudLoadbalancerAPIResponse{
		Id: "lb-id",
		CurrentState: &CloudLoadbalancerAPICurrentState{
			Network: &CloudLoadbalancerAPINetwork{
				ID:        "net-id",
				SubnetID:  "subnet-id",
				Addresses: []CloudLoadbalancerAPIAddress{{IP: "10.0.0.37", Type: "FIXED"}},
			},
		},
		TargetSpec: &CloudLoadbalancerAPITargetSpec{
			Name:    "test-lb",
			Network: &CloudLoadbalancerAPINetworkRef{ID: "net-id", SubnetID: "subnet-id"},
		},
	})

	if ip := state.Network.Attributes()["ip"]; !ip.IsNull() {
		t.Fatalf("expected the refreshed network.ip to be null, got %s", ip)
	}

	plan := CloudLoadbalancerModel{
		Name:    ovhtypes.NewTfStringValue("test-lb"),
		Network: loadbalancerNetworkObject("net-id", "subnet-id", ovhtypes.NewTfStringValue(fip)),
	}

	network := plan.ToUpdate("checksum-123", &state).TargetSpec.Network
	if network == nil || network.IP != fip {
		t.Fatalf("expected the next apply to attach %s again, got %+v", fip, network)
	}
}

func TestCloudLoadbalancerSchema_NetworkReplacesExceptIP(t *testing.T) {
	r := &cloudLoadbalancerResource{}
	var resp resource.SchemaResponse

	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)

	if _, ok := resp.Schema.Attributes["vip_subnet_id"]; ok {
		t.Fatal("expected vip_subnet_id attribute to be removed")
	}

	if _, ok := resp.Schema.Attributes["network_id"]; ok {
		t.Fatal("expected network_id attribute to be removed")
	}

	networkAttr, ok := resp.Schema.Attributes["network"].(schema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("expected network attribute to be SingleNestedAttribute, got %T", resp.Schema.Attributes["network"])
	}

	if !networkAttr.Required {
		t.Fatal("expected network to be required")
	}

	if len(networkAttr.PlanModifiers) != 0 {
		t.Fatal("expected no object-level plan modifier on network: it would replace when network.id is removed")
	}

	id, ok := networkAttr.Attributes["id"].(schema.StringAttribute)
	if !ok || !id.Optional || !id.Computed {
		t.Fatal("expected network.id to be an optional, computed string attribute")
	}
	if len(id.PlanModifiers) != 2 {
		t.Fatalf("expected network.id to carry UseStateForUnknown and RequiresReplace, got %d plan modifiers", len(id.PlanModifiers))
	}

	subnetId, ok := networkAttr.Attributes["subnet_id"].(schema.StringAttribute)
	if !ok || !subnetId.Required {
		t.Fatal("expected network.subnet_id to be a required string attribute")
	}
	if len(subnetId.PlanModifiers) != 1 {
		t.Fatalf("expected network.subnet_id to carry RequiresReplace, got %d plan modifiers", len(subnetId.PlanModifiers))
	}

	ip, ok := networkAttr.Attributes["ip"].(schema.StringAttribute)
	if !ok || !ip.Optional || ip.Computed {
		t.Fatal("expected network.ip to be an optional, non-computed string attribute")
	}
	if len(ip.PlanModifiers) != 0 {
		t.Fatalf("expected network.ip to update in place, got %d plan modifiers", len(ip.PlanModifiers))
	}
	if len(ip.Validators) != 1 {
		t.Fatalf("expected network.ip to carry a length validator, got %d validators", len(ip.Validators))
	}

	currentState, ok := resp.Schema.Attributes["current_state"].(schema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("expected current_state to be SingleNestedAttribute, got %T", resp.Schema.Attributes["current_state"])
	}

	if _, ok := currentState.Attributes["vip_address"]; ok {
		t.Fatal("expected current_state.vip_address to be removed")
	}

	if _, ok := currentState.Attributes["vip_subnet"]; ok {
		t.Fatal("expected current_state.vip_subnet to be removed")
	}

	currentNetwork, ok := currentState.Attributes["network"].(schema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("expected current_state.network to be SingleNestedAttribute, got %T", currentState.Attributes["network"])
	}

	if _, ok := currentNetwork.Attributes["subnet_id"]; !ok {
		t.Fatal("expected current_state.network.subnet_id")
	}

	if _, ok := currentNetwork.Attributes["addresses"].(schema.ListNestedAttribute); !ok {
		t.Fatalf("expected current_state.network.addresses to be ListNestedAttribute, got %T", currentNetwork.Attributes["addresses"])
	}
}

func TestCloudLoadbalancerSchema_NetworkIPRejectsEmpty(t *testing.T) {
	r := &cloudLoadbalancerResource{}
	var resp resource.SchemaResponse

	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)

	ip := resp.Schema.Attributes["network"].(schema.SingleNestedAttribute).Attributes["ip"].(schema.StringAttribute)

	tests := map[string]struct {
		value     types.String
		wantError bool
	}{
		"empty":   {value: types.StringValue(""), wantError: true},
		"address": {value: types.StringValue("203.0.113.42")},
		"null":    {value: types.StringNull()},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var diags diag.Diagnostics
			for _, v := range ip.Validators {
				var validateResp validator.StringResponse
				v.ValidateString(context.Background(), validator.StringRequest{
					Path:        path.Root("network").AtName("ip"),
					ConfigValue: tt.value,
				}, &validateResp)
				diags.Append(validateResp.Diagnostics...)
			}

			if diags.HasError() != tt.wantError {
				t.Fatalf("expected error=%t, got %v", tt.wantError, diags)
			}
		})
	}
}
